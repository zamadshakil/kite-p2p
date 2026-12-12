//! One-slot publication for replaceable QUIC previews.
use crate::{Publisher, Receipt};
use anyhow::{ensure, Context, Result};
use kite_state::{HEADER, MAX_RECORD};
use std::sync::Arc;
use tokio::{
    sync::{watch, Mutex},
    task::JoinHandle,
};

/// A publisher with one unsent preview slot. Commit clears that slot and
/// serializes with any datagram already handed to the QUIC implementation.
pub struct LivePublisher {
    inner: Arc<Mutex<Option<Publisher>>>,
    slot: watch::Sender<Option<Vec<u8>>>,
    worker: JoinHandle<()>,
}
impl Publisher {
    /// Move a QUIC publisher to a bounded latest-value queue on this runtime.
    pub fn into_live(self) -> Result<LivePublisher> {
        ensure!(
            self.ready && !self.wire.is_tcp(),
            "healthy QUIC publisher required"
        );
        let inner = Arc::new(Mutex::new(Some(self)));
        let shared = inner.clone();
        let (slot, mut pending) = watch::channel::<Option<Vec<u8>>>(None);
        let worker = tokio::spawn(async move {
            while pending.changed().await.is_ok() {
                let mut guard = shared.lock().await;
                let Some(p) = guard.as_mut() else { break };
                let bytes = pending.borrow_and_update().clone();
                if let Some(body) = bytes {
                    if p.try_preview(&body).is_err() {
                        guard.take();
                        break;
                    }
                }
            }
        });
        Ok(LivePublisher {
            inner,
            slot,
            worker,
        })
    }
}
impl LivePublisher {
    /// Replace the pending preview. Success means queued, with no receipt guarantee.
    pub fn publish_preview(&self, body: &[u8]) -> Result<()> {
        ensure!(
            (1..=MAX_RECORD - HEADER).contains(&body.len()),
            "invalid preview length"
        );
        self.slot
            .send(Some(body.to_vec()))
            .map_err(|_| anyhow::anyhow!("closed publisher"))
    }
    /// Discard any unsent preview before publishing a full commit.
    pub async fn commit(&mut self, body: &[u8]) -> Result<Receipt> {
        ensure!(
            (1..=MAX_RECORD - HEADER).contains(&body.len()),
            "invalid commit length"
        );
        self.slot.send_replace(None);
        let mut guard = self.inner.lock().await;
        let result = guard
            .as_mut()
            .context("closed publisher")?
            .commit(body)
            .await;
        if result.is_err() {
            guard.take();
            self.worker.abort();
        }
        result
    }
    pub async fn close(self) -> Result<()> {
        self.worker.abort();
        let publisher = self.inner.lock().await.take();
        if let Some(p) = publisher {
            p.close().await?;
        }
        Ok(())
    }
}
impl Drop for LivePublisher {
    fn drop(&mut self) {
        self.worker.abort();
    }
}
