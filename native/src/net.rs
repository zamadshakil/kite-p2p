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
            c.close(0u32.into(), b"")
        }
    }
}

fn settings() -> Arc<quinn::TransportConfig> {
    let mut t = quinn::TransportConfig::default();
    t.max_concurrent_uni_streams(0u32.into())
        .max_concurrent_bidi_streams(1u32.into())
        .stream_receive_window(65536u32.into())
        .receive_window(131072u32.into())
        .datagram_receive_buffer_size(Some(64 * MAX_RECORD))
        .datagram_send_buffer_size(64 * MAX_RECORD)
        .max_idle_timeout(Some(quinn::IdleTimeout::from(quinn::VarInt::from_u32(
            60000,
        ))));
    Arc::new(t)
}
fn approved(addr: SocketAddr) -> Result<()> {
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
        reader.read_exact(&mut header[1..]).await?;
        let len = u16::from_be_bytes([header[9], header[10]]) as usize;
        ensure!(len <= MAX_RECORD - HEADER, "oversize frame");
        let mut packet = header.to_vec();
        packet.resize(HEADER + len, 0);
        reader.read_exact(&mut packet[HEADER..]).await?;
        if tx.send(Ok(Event::Message(packet))).await.is_err() {
            return Ok(());
        }
    }
}

impl Wire {
    async fn quic(ep: Endpoint, c: Connection, id: &Credentials, writer: bool) -> Result<Self> {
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
        id.check(Some(&chain), data.protocol.as_deref())?;
        ensure!(
            c.max_datagram_size().is_some_and(|n| n >= MAX_RECORD),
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
    fn tcp<T: AsyncRead + AsyncWrite + Send + Unpin + 'static>(stream: T) -> Self {
        let (r, w) = tokio::io::split(stream);
        let (tx, incoming) = mpsc::channel(64);
        let driver = tokio::spawn(async move {
            if let Err(e) = read(r, &tx).await {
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
    pub async fn send(&mut self, b: Vec<u8>, fast: bool) -> Result<()> {
        if fast {
            self.conn
                .as_ref()
                .context("datagram on TCP")?
                .send_datagram(b.into())?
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
                 v=self.incoming.recv()=>v,
                 d=c.read_datagram()=>match d{
                  Ok(d)=>return Ok(Some((d.to_vec(),true))),
                  Err(quinn::ConnectionError::ApplicationClosed(e)) if e.error_code.into_inner()==0=>return Ok(None),
                  Err(e)=>return Err(e.into())
                 }
                }
            } else {
                self.incoming.recv().await
            };
            let event = match item.context("receive task stopped")? {
                Ok(e) => e,
                Err(e) => {
                    if matches!(self.conn.as_ref().and_then(Connection::close_reason),Some(quinn::ConnectionError::ApplicationClosed(a)) if a.error_code.into_inner()==0)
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

/// Connect over one explicit transport. No automatic fallback or early data.
pub async fn connect(id: &Credentials, addr: SocketAddr, mode: Transport) -> Result<Publisher> {
    approved(addr)?;
    let tls = id.client()?;
    timeout(Duration::from_secs(6), async {
        let wire = match mode {
            Transport::Quic => {
                let mut cfg = quinn::ClientConfig::new(Arc::new(QuicClientConfig::try_from(tls)?));
                cfg.transport_config(settings());
                let mut ep = Endpoint::client(
                    if addr.is_ipv4() {
                        "0.0.0.0:0"
                    } else {
                        "[::]:0"
                    }
                    .parse()?,
                )?;
                ep.set_default_client_config(cfg);
                let c = ep.connect(addr, NAME)?.await?;
                Wire::quic(ep, c, id, true).await?
            }
            Transport::Tcp => {
                let socket = TcpStream::connect(addr).await?;
                socket.set_nodelay(true)?;
                let stream = TlsConnector::from(Arc::new(tls))
                    .connect(NAME.try_into()?, socket)
                    .await?;
                let cs = stream.get_ref().1;
                id.check(cs.peer_certificates(), cs.alpn_protocol())?;
                Wire::tcp(stream)
            }
        };
        Ok(Publisher::new(wire))
    })
    .await?
}
enum Listening {
    Quic(Endpoint),
    Tcp(TcpListener, TlsAcceptor),
}
pub struct Listener {
    inner: Listening,
    id: Credentials,
}
impl Listener {
    pub async fn bind(id: Credentials, addr: SocketAddr, mode: Transport) -> Result<Self> {
        approved(addr)?;
        let tls = id.server()?;
        let inner = match mode {
            Transport::Quic => {
                let mut cfg =
                    quinn::ServerConfig::with_crypto(Arc::new(QuicServerConfig::try_from(tls)?));
                cfg.transport_config(settings());
                Listening::Quic(Endpoint::server(cfg, addr)?)
            }
            Transport::Tcp => Listening::Tcp(
                TcpListener::bind(addr).await?,
                TlsAcceptor::from(Arc::new(tls)),
            ),
        };
        Ok(Self { inner, id })
    }
    pub fn local_addr(&self) -> Result<SocketAddr> {
        Ok(match &self.inner {
            Listening::Quic(e) => e.local_addr()?,
            Listening::Tcp(l, _) => l.local_addr()?,
        })
    }
    pub async fn accept(&self) -> Result<Subscriber> {
        let wire = match &self.inner {
            Listening::Quic(ep) => {
                let incoming = ep.accept().await.context("listener closed")?;
                let c = timeout(Duration::from_secs(6), async { incoming.await }).await??;
                Wire::quic(ep.clone(), c, &self.id, false).await?
            }
            Listening::Tcp(l, acceptor) => {
                let (socket, _) = l.accept().await?;
                socket.set_nodelay(true)?;
                let stream = timeout(Duration::from_secs(6), acceptor.accept(socket)).await??;
                let cs = stream.get_ref().1;
                self.id.check(cs.peer_certificates(), cs.alpn_protocol())?;
                Wire::tcp(stream)
            }
        };
        Ok(Subscriber::new(wire))
    }
}
