use crate::{
    identity::{Credentials, NAME},
    Publisher, Subscriber,
};
use anyhow::{bail, ensure, Context, Result};
use kite_state::{HEADER, MAX_RECORD};
use quinn::{
    crypto::rustls::{QuicClientConfig, QuicServerConfig},
    Connection, Endpoint,
};
use rustls::pki_types::CertificateDer;
use std::{net::SocketAddr, pin::Pin, sync::Arc, time::Duration};
use tokio::{
    io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt},
    net::{TcpListener, TcpStream},
    sync::mpsc,
    task::JoinHandle,
    time::timeout,
};
use tokio_rustls::{TlsAcceptor, TlsConnector};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Transport {
    Quic,
    /// Opt-in TLS 1.3 single-use tickets. Reuse the same credentials.
    Reconnect,
    Tcp,
}

type Writer = Pin<Box<dyn AsyncWrite + Send>>;
type Receiver = mpsc::Receiver<Result<Event>>;
enum Event {
    Open(Writer),
    Message(Vec<u8>),
    End,
}
pub(crate) struct Wire {
    conn: Option<Connection>,
    _endpoint: Option<Endpoint>,
    write: Option<Writer>,
    incoming: Receiver,
    driver: JoinHandle<()>,
}
impl Drop for Wire {
    fn drop(&mut self) {
        self.driver.abort();
        if let Some(c) = &self.conn {
            c.close(1u32.into(), b"")
        }
    }
}

fn settings(server: bool) -> Arc<quinn::TransportConfig> {
    let mut t = quinn::TransportConfig::default();
    t.max_concurrent_uni_streams(0u32.into())
        .max_concurrent_bidi_streams(u32::from(server).into())
        .stream_receive_window(65536u32.into())
        .receive_window(131072u32.into())
        .datagram_receive_buffer_size(Some(64 * MAX_RECORD))
        .datagram_send_buffer_size(64 * MAX_RECORD)
        .max_idle_timeout(Some(quinn::IdleTimeout::from(quinn::VarInt::from_u32(
            60000,
        ))));
    Arc::new(t)
}
pub(crate) fn approved(addr: SocketAddr) -> Result<()> {
    let ip = addr.ip();
    ensure!(
        ip.is_loopback()
            || match ip {
                std::net::IpAddr::V4(a) => a.is_private(),
                std::net::IpAddr::V6(a) => a.is_unique_local(),
            },
        "use an approved private or loopback address"
    );
    Ok(())
}

// A single persistent reader owns partial stream frames. Cancelling a
// receipt wait can never discard bytes that arrived before its deadline.
async fn read<R: AsyncRead + Unpin>(mut reader: R, tx: &mpsc::Sender<Result<Event>>) -> Result<()> {
    loop {
        let mut header = [0; HEADER];
        if reader.read(&mut header[..1]).await? == 0 {
            let _ = tx.send(Ok(Event::End)).await;
            return Ok(());
        }
        reader
            .read_exact(&mut header[1..])
            .await
            .context(Truncated)?;
        let len = u16::from_be_bytes([header[9], header[10]]) as usize;
        ensure!(len <= MAX_RECORD - HEADER, "oversize frame");
        let mut packet = header.to_vec();
        packet.resize(HEADER + len, 0);
        reader
            .read_exact(&mut packet[HEADER..])
            .await
            .context(Truncated)?;
        if tx.send(Ok(Event::Message(packet))).await.is_err() {
            return Ok(());
        }
    }
}

#[derive(Debug)]
struct Truncated;
impl std::fmt::Display for Truncated {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("truncated Kite frame")
    }
}
pub(crate) struct Operation<'a> {
    pub wire: &'a mut Wire,
    pub complete: bool,
    pub code: u32,
}
impl Drop for Operation<'_> {
    fn drop(&mut self) {
        if !self.complete {
            self.wire.abort(self.code)
        }
    }
}
impl Wire {
    pub fn operation(&mut self) -> Operation<'_> {
        Operation {
            wire: self,
            complete: false,
            code: 1,
        }
    }
    fn abort(&mut self, code: u32) {
        self.driver.abort();
        self.write.take();
        if let Some(conn) = &self.conn {
            conn.close(code.into(), b"session aborted");
        }
    }
    async fn quic(
        ep: Endpoint,
        c: Connection,
        id: &Credentials,
        writer: bool,
        resume: bool,
    ) -> Result<Self> {
        let chain = c
            .peer_identity()
            .context("missing peer")?
            .downcast::<Vec<CertificateDer<'static>>>()
            .map_err(|_| anyhow::anyhow!("invalid identity"))?;
        let data = c
            .handshake_data()
            .context("no TLS data")?
            .downcast::<quinn::crypto::rustls::HandshakeData>()
            .map_err(|_| anyhow::anyhow!("not TLS"))?;
        id.check(Some(&chain), data.protocol.as_deref(), resume)?;
        ensure!(
            c.max_datagram_size().is_some(),
            "DATAGRAM capacity required"
        );
        let pair = if writer {
            Some(c.open_bi().await?)
        } else {
            None
        };
        let conn = c.clone();
        let (tx, incoming) = mpsc::channel(64);
        let driver = tokio::spawn(async move {
            let res: Result<()> = async {
                let (send, recv) = match pair {
                    Some(pair) => pair,
                    None => conn.accept_bi().await?,
                };
                ensure!(send.id().index() == 0, "expected stream zero");
                if tx.send(Ok(Event::Open(Box::pin(send)))).await.is_ok() {
                    read(recv, &tx).await?
                }
                Ok(())
            }
            .await;
            if let Err(e) = res {
                let _ = tx.send(Err(e)).await;
            }
        });
        let mut wire = Self {
            conn: Some(c),
            _endpoint: Some(ep),
            write: None,
            incoming,
            driver,
        };
        if writer {
            match wire.incoming.recv().await.context("stream closed")?? {
                Event::Open(w) => wire.write = Some(w),
                _ => bail!("bad stream"),
            }
        }
        Ok(wire)
    }
    pub(crate) fn tcp<T: AsyncRead + AsyncWrite + Send + Unpin + 'static>(stream: T) -> Self {
        let (r, w) = tokio::io::split(stream);
        let (tx, incoming) = mpsc::channel(64);
        let driver = tokio::spawn(async move {
            if let Err(e) = read(IdleReader::new(r), &tx).await {
                let _ = tx.send(Err(e)).await;
            }
        });
        Self {
            conn: None,
            _endpoint: None,
            write: Some(Box::pin(w)),
            incoming,
            driver,
        }
    }
    pub fn is_tcp(&self) -> bool {
        self.conn.is_none()
    }
    pub fn datagram(&self, b: Vec<u8>) -> Result<bool> {
        use quinn::SendDatagramError::{Disabled, TooLarge, UnsupportedByPeer};
        match self
            .conn
            .as_ref()
            .context("datagram on TCP")?
            .send_datagram(b.into())
        {
            Ok(()) => Ok(true),
            Err(TooLarge | Disabled | UnsupportedByPeer) => Ok(false),
            Err(e) => Err(e.into()),
        }
    }
    pub async fn send(&mut self, b: Vec<u8>, fast: bool) -> Result<()> {
        if fast {
            self.datagram(b)?;
        } else {
            let writer = self.write.as_mut().context("no stream")?;
            timeout(Duration::from_secs(3), async {
                writer.write_all(&b).await?;
                writer.flush().await
            })
            .await??;
        }
        Ok(())
    }
    pub async fn close(&mut self) -> Result<()> {
        if let Some(c) = &self.conn {
            c.close(0u32.into(), b"");
            // Let Quinn transmit CONNECTION_CLOSE before an ephemeral CLI
            // runtime tears down its UDP driver.
            if let Some(ep) = &self._endpoint {
                let _ = timeout(Duration::from_secs(1), ep.wait_idle()).await;
            }
        } else if let Some(w) = self.write.as_mut() {
            timeout(Duration::from_secs(3), w.shutdown()).await??
        }
        Ok(())
    }
    pub async fn next(&mut self) -> Result<Option<(Vec<u8>, bool)>> {
        loop {
            let item = if let Some(c) = &self.conn {
                tokio::select! {
                 biased;
                 v=self.incoming.recv()=>v,
                 d=c.read_datagram()=>match d{
                  Ok(d)=>return Ok(Some((d.to_vec(),true))),
                  Err(quinn::ConnectionError::ApplicationClosed(e)) if e.error_code.into_inner()==0=>self.incoming.recv().await,
                  Err(e)=>return Err(e.into())
                 }
                }
            } else {
                self.incoming.recv().await
            };
            let event = match item.context("receive task stopped")? {
                Ok(e) => e,
                Err(e) => {
                    if !e.is::<Truncated>()
                        && matches!(self.conn.as_ref().and_then(Connection::close_reason),Some(quinn::ConnectionError::ApplicationClosed(a)) if a.error_code.into_inner()==0)
                    {
                        return Ok(None);
                    }
                    return Err(e);
                }
            };
            match event {
                Event::Open(w) => self.write = Some(w),
                Event::Message(b) => return Ok(Some((b, false))),
                Event::End => return Ok(None),
            }
        }
    }
}

struct IdleReader<T> {
    inner: T,
    idle: Pin<Box<tokio::time::Sleep>>,
}
impl<T> IdleReader<T> {
    fn new(inner: T) -> Self {
        Self {
            inner,
            idle: Box::pin(tokio::time::sleep(Duration::from_secs(60))),
        }
    }
}
impl<T: AsyncRead + Unpin> AsyncRead for IdleReader<T> {
    fn poll_read(
        self: Pin<&mut Self>,
        cx: &mut std::task::Context<'_>,
        buf: &mut tokio::io::ReadBuf<'_>,
    ) -> std::task::Poll<std::io::Result<()>> {
        use std::{future::Future, task::Poll};
        let this = self.get_mut();
        let result = Pin::new(&mut this.inner).poll_read(cx, buf);
        if result.is_ready() {
            this.idle
                .as_mut()
                .reset(tokio::time::Instant::now() + Duration::from_secs(60));
        } else if this.idle.as_mut().poll(cx).is_ready() {
            return Poll::Ready(Err(std::io::ErrorKind::TimedOut.into()));
        }
        result
    }
}
fn v1() -> quinn::EndpointConfig {
    let mut cfg = quinn::EndpointConfig::default();
    cfg.supported_versions(vec![1]);
    cfg
}
fn server(id: &Credentials, resume: bool) -> Result<quinn::ServerConfig> {
    let mut c =
        quinn::ServerConfig::with_crypto(Arc::new(QuicServerConfig::try_from(id.server(resume)?)?));
    c.transport_config(settings(true));
    c.migration(false);
    Ok(c)
}
async fn dial(id: &Credentials, addr: SocketAddr, mut ep: Endpoint, resume: bool) -> Result<Wire> {
    let mut cfg =
        quinn::ClientConfig::new(Arc::new(QuicClientConfig::try_from(id.client(resume)?)?));
    cfg.transport_config(settings(false));
    ep.set_default_client_config(cfg);
    let c = ep.connect(addr, NAME)?.await?;
    Wire::quic(ep, c, id, true, resume).await
}
pub(crate) async fn selected(
    id: &Credentials,
    sock: Arc<dyn quinn::AsyncUdpSocket>,
    remote: SocketAddr,
    writer: bool,
) -> Result<Wire> {
    let config = if writer {
        None
    } else {
        Some(server(id, false)?)
    };
    let ep = Endpoint::new_with_abstract_socket(v1(), config, sock, Arc::new(quinn::TokioRuntime))?;
    timeout(Duration::from_secs(6), async {
        if writer {
            dial(id, remote, ep, false).await
        } else {
            let conn = ep.accept().await.context("endpoint closed")?.await?;
            Wire::quic(ep, conn, id, false, false).await
        }
    })
    .await?
}
/// Connect over one explicit transport. No automatic fallback or early data.
pub async fn connect(id: &Credentials, addr: SocketAddr, mode: Transport) -> Result<Publisher> {
    approved(addr)?;
    timeout(Duration::from_secs(6), async {
        let wire = match mode {
            Transport::Quic | Transport::Reconnect => {
                let socket = std::net::UdpSocket::bind(if addr.is_ipv4() {
                    "0.0.0.0:0"
                } else {
                    "[::]:0"
                })?;
                let ep = Endpoint::new(v1(), None, socket, Arc::new(quinn::TokioRuntime))?;
                dial(id, addr, ep, mode == Transport::Reconnect).await?
            }
            Transport::Tcp => {
                let socket = TcpStream::connect(addr).await?;
                socket.set_nodelay(true)?;
                let stream = TlsConnector::from(Arc::new(id.client(false)?))
                    .connect(NAME.try_into()?, socket)
                    .await?;
                let cs = stream.get_ref().1;
                id.check(cs.peer_certificates(), cs.alpn_protocol(), false)?;
                Wire::tcp(stream)
            }
        };
        Ok(Publisher::new(wire))
    })
    .await?
}

enum Listening {
    Quic(Endpoint, bool),
    Tcp(TcpListener, TlsAcceptor),
}
pub struct Listener {
    inner: Listening,
    id: Arc<Credentials>,
}
impl Listener {
    pub async fn bind(id: Credentials, addr: SocketAddr, mode: Transport) -> Result<Self> {
        approved(addr)?;
        let inner = match mode {
            Transport::Quic | Transport::Reconnect => {
                let resume = mode == Transport::Reconnect;
                let ep = Endpoint::new(
                    v1(),
                    Some(server(&id, resume)?),
                    std::net::UdpSocket::bind(addr)?,
                    Arc::new(quinn::TokioRuntime),
                )?;
                Listening::Quic(ep, resume)
            }
            Transport::Tcp => Listening::Tcp(
                TcpListener::bind(addr).await?,
                TlsAcceptor::from(Arc::new(id.server(false)?)),
            ),
        };
        Ok(Self {
            inner,
            id: Arc::new(id),
        })
    }
    pub fn local_addr(&self) -> Result<SocketAddr> {
        Ok(match &self.inner {
            Listening::Quic(e, _) => e.local_addr()?,
            Listening::Tcp(l, _) => l.local_addr()?,
        })
    }
    async fn admit(
        &self,
    ) -> Result<Pin<Box<dyn std::future::Future<Output = Result<Wire>> + Send>>> {
        let id = self.id.clone();
        let limit = Duration::from_secs(6);
        match &self.inner {
            Listening::Quic(ep, resume) => {
                let incoming = ep.accept().await.context("listener closed")?;
                let ep = ep.clone();
                let resume = *resume;
                let config = Arc::new(server(&id, resume)?);
                Ok(Box::pin(async move {
                    timeout(limit, async {
                        let c = incoming.accept_with(config)?.await?;
                        Wire::quic(ep, c, &id, false, resume).await
                    })
                    .await?
                }))
            }
            Listening::Tcp(l, acceptor) => {
                let (socket, _) = l.accept().await?;
                let acceptor = acceptor.clone();
                Ok(Box::pin(async move {
                    socket.set_nodelay(true)?;
                    let stream = timeout(limit, acceptor.accept(socket)).await??;
                    let cs = stream.get_ref().1;
                    id.check(cs.peer_certificates(), cs.alpn_protocol(), false)?;
                    Ok(Wire::tcp(stream))
                }))
            }
        }
    }
    /// Wait for one authenticated subscriber. Up to four pending handshakes
    /// share a single accept call. Failed attempts do not terminate the listener.
    pub async fn accept(&self) -> Result<Subscriber> {
        let mut pending: tokio::task::JoinSet<Result<Wire>> = tokio::task::JoinSet::new();
        loop {
            tokio::select! {
            biased;
            Some(done)=pending.join_next(),if !pending.is_empty()=>{if let Ok(w)=done?{return Ok(Subscriber::new(w))}},
            result=self.admit(),if pending.len()<4=>{pending.spawn(result?);},
            }
        }
    }
}

#[tokio::test]
async fn distinguishes_empty_eof_from_truncation() {
    let (tx, mut rx) = mpsc::channel(2);
    read(&[][..], &tx).await.unwrap();
    assert!(matches!(rx.recv().await, Some(Ok(Event::End))));
    let mut b = [0; HEADER + 1];
    b[10] = 2;
    for i in 1..=b.len() {
        assert!(read(&b[..i], &tx).await.unwrap_err().is::<Truncated>());
    }
}
