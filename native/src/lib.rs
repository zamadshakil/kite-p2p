//! Native Kite publisher and subscriber. One session carries one complete
//! snapshot at a time. A receipt means applied in volatile memory.
//! After cancelling a publish or receive future, drop that session.
mod adapter;
pub mod discovery;
mod identity;
mod net;
#[cfg(test)]
mod tests;
mod tickets;
mod timer;

/// A dispatched commit may have been applied even though confirmation failed.
#[derive(Debug)]
pub struct UnknownOutcome {
    pub revision: u64,
}
impl std::fmt::Display for UnknownOutcome {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "outcome of revision {} unknown", self.revision)
    }
}
impl std::error::Error for UnknownOutcome {}
#[derive(Debug)]
pub struct Rejected;
impl std::fmt::Display for Rejected {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("application rejected snapshot")
    }
}
impl std::error::Error for Rejected {}
use anyhow::{bail, ensure, Context, Result};
pub use identity::{generate, Credentials};
pub use kite_state::{Change, Kind};
use kite_state::{Frame, Receiver, MAX_RECORD};
use net::Wire;
pub use net::{connect, Listener, Transport};
use std::time::Duration;
use timer::Timer;
use tokio::time::{timeout_at, Instant};

fn encode(kind: Kind, revision: u64, payload: &[u8]) -> Result<Vec<u8>> {
    let mut out = [0; MAX_RECORD];
    let n = Frame {
        kind,
        revision,
        payload,
    }
    .encode(&mut out)
    .map_err(|e| anyhow::anyhow!("invalid frame: {e:?}"))?;
    Ok(out[..n].to_vec())
}
fn parse(bytes: &[u8]) -> Result<Frame<'_>> {
    Frame::parse(bytes).map_err(|e| anyhow::anyhow!("invalid frame: {e:?}"))
}
#[derive(Debug)]
pub struct Receipt {
    pub revision: u64,
    pub kind: Kind,
    pub elapsed: Duration,
    pub copies: usize,
}
pub struct Publisher {
    wire: Wire,
    revision: u64,
    timer: Timer,
    ready: bool,
}
impl Publisher {
    fn new(wire: Wire) -> Self {
        Self {
            wire,
            revision: 0,
            timer: Timer::default(),
            ready: true,
        }
    }
    /// None indicates an unconfirmed preview. It can be superseded.
    pub async fn preview(&mut self, bytes: &[u8]) -> Result<Option<Receipt>> {
        self.publish(Kind::Preview, bytes, Duration::from_millis(200))
            .await
    }
    /// Queue a replaceable QUIC preview without waiting for a receipt.
    /// Quinn evicts old datagrams when the bounded send buffer fills.
    /// Use preview() for TCP or for explicit confirmation.
    pub fn try_preview(&mut self, bytes: &[u8]) -> Result<Option<u64>> {
        ensure!(
            self.ready && !self.wire.is_tcp(),
            "requires a healthy QUIC publisher"
        );
        let rev = self.revision.checked_add(1).context("revision overflow")?;
        let b = encode(Kind::Preview, rev, bytes)?;
        if !self.wire.datagram(b)? {
            return Ok(None);
        }
        self.revision = rev;
        Ok(Some(rev))
    }
    pub async fn commit_with_timeout(&mut self, bytes: &[u8], limit: Duration) -> Result<Receipt> {
        ensure!(
            !limit.is_zero() && limit <= Duration::from_secs(3),
            "invalid budget"
        );
        self.publish(Kind::Commit, bytes, limit)
            .await?
            .context("commit unconfirmed")
    }
    /// Failure leaves the outcome unknown. Reconnect before publishing again.
    pub async fn commit(&mut self, bytes: &[u8]) -> Result<Receipt> {
        self.publish(Kind::Commit, bytes, Duration::from_secs(3))
            .await?
            .context("commit unconfirmed")
    }
    pub async fn close(mut self) -> Result<()> {
        self.wire.close().await
    }
    async fn publish(
        &mut self,
        kind: Kind,
        body: &[u8],
        limit: Duration,
    ) -> Result<Option<Receipt>> {
        ensure!(self.ready, "previous send failed or was cancelled");
        let revision = self.revision.checked_add(1).context("revision overflow")?;
        let b = encode(kind, revision, body)?;
        self.ready = false;
        self.revision = revision;
        let tcp = self.wire.is_tcp();
        let start = Instant::now();
        let end = start + limit;
        let mut op = self.wire.operation();
        let result: Result<Option<Receipt>> = async {
            timeout_at(end, op.wire.send(b, kind == Kind::Preview && !tcp)).await??;
            let plan = self.timer.plan();
            let mut copies = 0;
            let mut next = start + plan[0];
            loop {
                let can_copy = kind == Kind::Commit
                    && !tcp
                    && copies < plan.len()
                    && next + self.timer.rtt() < end;
                let at = if can_copy { next } else { end };
                let (b, fast) = match timeout_at(at, op.wire.next()).await {
                    Ok(v) => v?.context("closed before receipt")?,
                    Err(_) if can_copy && Instant::now() + self.timer.rtt() < end => {
                        if !op.wire.datagram(encode(Kind::Mirror, revision, body)?)? {
                            next = end;
                            continue;
                        }
                        copies += 1;
                        if copies < plan.len() {
                            next = Instant::now() + plan[copies];
                        }
                        continue;
                    }
                    Err(_) if can_copy => {
                        next = end;
                        continue;
                    }
                    Err(_) if kind == Kind::Preview => {
                        return Ok(None);
                    }
                    Err(_) => bail!("commit deadline elapsed"),
                };
                let f = parse(&b)?;
                ensure!(
                    matches!(f.kind, Kind::Seen | Kind::Applied | Kind::Mirrored)
                        && (!tcp || f.kind != Kind::Mirrored)
                        && fast == (!tcp && f.kind != Kind::Applied),
                    "receipt lane"
                );
                if f.revision < revision {
                    continue;
                }
                ensure!(
                    f.revision == revision
                        && match kind {
                            Kind::Preview => f.kind == Kind::Seen,
                            _ =>
                                f.kind == Kind::Applied || (copies > 0 && f.kind == Kind::Mirrored),
                        },
                    "receipt mismatch"
                );
                let elapsed = start.elapsed();
                if copies == 0 {
                    self.timer.observe(elapsed)
                }

                return Ok(Some(Receipt {
                    revision,
                    kind: f.kind,
                    elapsed,
                    copies,
                }));
            }
        }
        .await;
        op.complete = result.is_ok();
        self.ready = op.complete;
        if kind == Kind::Commit {
            result.context(UnknownOutcome { revision })
        } else {
            result
        }
    }
}

#[derive(Default, Debug, Clone)]
pub struct Snapshot {
    pub shown: u64,
    pub displayed: Vec<u8>,
    pub confirmed: u64,
    pub saved: Vec<u8>,
}
#[derive(Default, Clone)]
struct Merge {
    state: Receiver,
    view: Snapshot,
    last_mirror: u64,
    stream: u64,
}
impl Merge {
    #[cfg(test)]
    fn apply(&mut self, b: &[u8], fast: bool, tcp: bool) -> Result<(Change, Option<Vec<u8>>)> {
        let mut candidate = self.clone();
        let result = candidate.transition(b, fast, tcp)?;
        *self = candidate;
        Ok(result)
    }
    fn transition(&mut self, b: &[u8], fast: bool, tcp: bool) -> Result<(Change, Option<Vec<u8>>)> {
        let f = parse(b)?;
        let answer = match f.kind {
            Kind::Preview => Kind::Seen,
            Kind::Commit => Kind::Applied,
            Kind::Mirror => Kind::Mirrored,
            _ => bail!("unexpected receipt"),
        };
        ensure!(
            fast == (!tcp && f.kind != Kind::Commit) && (!tcp || f.kind != Kind::Mirror),
            "wrong lane"
        );
        let n = f.revision;
        if !tcp && f.kind != Kind::Preview {
            if f.kind == Kind::Commit {
                ensure!(n > self.stream, "out-of-order stream");
                self.stream = n;
            }
            if n <= self.view.confirmed {
                ensure!(
                    f.kind != Kind::Commit || n <= self.last_mirror,
                    "conflicting original"
                );
                if n < self.view.confirmed {
                    return Ok((Change::Ignore, None));
                }
                ensure!(self.view.saved == f.payload, "conflicting copy");
                return Ok((Change::Ignore, Some(encode(answer, n, &[])?)));
            }
        }
        let change = self
            .state
            .accept(b, fast, tcp)
            .map_err(|e| anyhow::anyhow!("transition: {e:?}"))?;
        if change == Change::Ignore {
            return Ok((change, None));
        }
        if f.kind == Kind::Mirror {
            self.last_mirror = n
        }
        if matches!(change, Change::Show | Change::ShowAndSave) {
            self.view.displayed = f.payload.to_vec()
        }
        if matches!(change, Change::SaveOnly | Change::ShowAndSave) {
            self.view.saved = f.payload.to_vec()
        }
        (self.view.shown, self.view.confirmed) = self.state.revisions();
        Ok((change, Some(encode(answer, n, &[])?)))
    }
}
pub struct Subscriber {
    wire: Wire,
    merge: Merge,
    ready: bool,
}
impl Subscriber {
    fn new(wire: Wire) -> Self {
        Self {
            wire,
            merge: Merge::default(),
            ready: true,
        }
    }
    pub fn snapshot(&self) -> &Snapshot {
        &self.merge.view
    }
    /// Consume duplicates internally. None means the peer closed the session.
    pub async fn receive(&mut self) -> Result<Option<Change>> {
        self.receive_validated(|_| Ok(())).await
    }
    /// Validate each candidate before installation and receipt. A rejection
    /// terminates the session. The callback must be synchronous and bounded.
    pub async fn receive_validated<F>(&mut self, mut validate: F) -> Result<Option<Change>>
    where
        F: FnMut(&Snapshot) -> Result<()>,
    {
        ensure!(self.ready, "closed subscriber");
        self.ready = false;
        let mut op = self.wire.operation();
        while let Some((b, fast)) = op.wire.next().await? {
            let mut candidate = self.merge.clone();
            let (change, ack) = candidate.transition(&b, fast, op.wire.is_tcp())?;
            if change != Change::Ignore {
                validate(&candidate.view).context(Rejected)?;
            }
            self.merge = candidate;
            if let Some(a) = ack {
                op.wire.send(a, fast).await?;
            }
            if change != Change::Ignore {
                op.complete = true;
                self.ready = true;
                return Ok(Some(change));
            }
        }
        op.complete = true;
        Ok(None)
    }
}
#[test]
fn reordered_mirror_is_idempotent() -> Result<()> {
    let mut m = Merge::default();
    let mirror = encode(Kind::Mirror, 2, b"two")?;
    m.apply(&encode(Kind::Preview, 3, b"three")?, true, false)?;
    assert_eq!(m.apply(&mirror, true, false)?.0, Change::SaveOnly);
    assert!(m
        .apply(&encode(Kind::Mirror, 2, b"conflict")?, true, false)
        .is_err());
    let res = m.apply(&encode(Kind::Commit, 2, b"two")?, false, false)?;
    assert_eq!(res.0, Change::Ignore);
    assert_eq!(parse(&res.1.unwrap())?.kind, Kind::Applied);
    assert_eq!((m.view.shown, m.view.confirmed), (3, 2));
    assert_eq!(m.view.displayed, b"three");
    assert!(m.apply(&mirror, false, false).is_err());
    assert!(m.apply(&mirror, false, true).is_err());
    Ok(())
}
