//! One authorized ICE pair presented to Quinn as a bounded UDP socket.
use crate::discovery::Lease;
use quinn::{
    udp::{RecvMeta, Transmit},
    AsyncUdpSocket, UdpPoller,
};
use std::{
    io::{self, IoSliceMut},
    net::SocketAddr,
    pin::Pin,
    sync::{Arc, Mutex},
    task::{Context, Poll},
};
use tokio::{sync::mpsc, task::JoinHandle};
use webrtc_util::Conn;

pub(crate) struct Pair {
    local: SocketAddr,
    remote: SocketAddr,
    _lease: Lease,
    rx: Mutex<mpsc::Receiver<Vec<u8>>>,
    tx: mpsc::Sender<Vec<u8>>,
    tasks: [JoinHandle<()>; 2],
}
impl std::fmt::Debug for Pair {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("selected ICE pair")
    }
}
impl Drop for Pair {
    fn drop(&mut self) {
        for t in &self.tasks {
            t.abort()
        }
    }
}
impl Pair {
    pub fn start(
        lease: Lease,
        c: Arc<dyn Conn + Send + Sync>,
        remote: SocketAddr,
    ) -> anyhow::Result<Arc<Self>> {
        anyhow::ensure!(
            c.remote_addr() == Some(remote),
            "unexpected selected ICE peer"
        );
        let local = c.local_addr()?;
        let (tx, mut outgoing) = mpsc::channel::<Vec<u8>>(64);
        let (incoming, rx) = mpsc::channel(64);
        let socket = c.clone();
        let send = tokio::spawn(async move {
            while let Some(packet) = outgoing.recv().await {
                if socket.remote_addr() != Some(remote) || socket.send(&packet).await.is_err() {
                    break;
                }
            }
        });
        let read = tokio::spawn(async move {
            let mut buf = [0u8; 2048];
            while let Ok(n) = c.recv(&mut buf).await {
                if n == 0 || c.remote_addr() != Some(remote) {
                    break;
                }
                if incoming.send(buf[..n].to_vec()).await.is_err() {
                    break;
                }
            }
        });
        Ok(Arc::new(Pair {
            local,
            remote,
            _lease: lease,
            rx: Mutex::new(rx),
            tx,
            tasks: [send, read],
        }))
    }
}
#[derive(Debug)]
struct Writable;
impl UdpPoller for Writable {
    fn poll_writable(self: Pin<&mut Self>, _: &mut Context<'_>) -> Poll<io::Result<()>> {
        Poll::Ready(Ok(()))
    }
}
impl AsyncUdpSocket for Pair {
    fn create_io_poller(self: Arc<Self>) -> Pin<Box<dyn UdpPoller>> {
        Box::pin(Writable)
    }
    fn local_addr(&self) -> io::Result<SocketAddr> {
        Ok(self.local)
    }
    fn try_send(&self, t: &Transmit) -> io::Result<()> {
        if t.destination != self.remote || t.segment_size.is_some() {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        match self.tx.try_send(t.contents.to_vec()) {
            // Loss under pressure has UDP semantics. Never grow an unbounded backlog.
            Ok(()) | Err(mpsc::error::TrySendError::Full(_)) => Ok(()),
            Err(_) => Err(io::ErrorKind::BrokenPipe.into()),
        }
    }
    fn poll_recv(
        &self,
        cx: &mut Context<'_>,
        bufs: &mut [IoSliceMut<'_>],
        meta: &mut [RecvMeta],
    ) -> Poll<io::Result<usize>> {
        let mut rx = self.rx.lock().map_err(|_| io::ErrorKind::BrokenPipe)?;
        loop {
            let Some(b) = std::task::ready!(rx.poll_recv(cx)) else {
                return Poll::Ready(Err(io::ErrorKind::BrokenPipe.into()));
            };
            if b.len() > bufs[0].len() {
                continue;
            }
            bufs[0][..b.len()].copy_from_slice(&b);
            meta[0] = RecvMeta {
                addr: self.remote,
                len: b.len(),
                stride: b.len(),
                ecn: None,
                dst_ip: None,
            };
            return Poll::Ready(Ok(1));
        }
    }
}
