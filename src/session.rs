//! Complete revision 2 receive rules. Keep one instance per authenticated
//! connection. Stage the next state, validate the application snapshot,
//! install it, and only then send the indicated receipt.
use crate::{Change, Error, Frame, Kind, Receiver};

#[derive(Clone, Default, Debug, PartialEq, Eq)]
pub struct Session {
    state: Receiver,
    stream: u64,
    last_mirror: u64,
    saved: Vec<u8>,
}

impl Session {
    pub fn revisions(&self) -> (u64, u64) {
        self.state.revisions()
    }
    pub fn saved(&self) -> &[u8] {
        &self.saved
    }
    pub fn stream_revision(&self) -> u64 {
        self.stream
    }

    /// No mutation on any error. A duplicate can require a receipt while
    /// returning Change::Ignore. End the connection on a protocol error.
    pub fn stage(
        &self,
        data: &[u8],
        fast: bool,
        tcp: bool,
    ) -> Result<(Self, Change, Option<Kind>), Error> {
        let frame = Frame::parse(data)?;
        let receipt = match frame.kind {
            Kind::Preview => Kind::Seen,
            Kind::Commit => Kind::Applied,
            Kind::Mirror => Kind::Mirrored,
            _ => return Err(Error::Type),
        };
        if fast != (!tcp && frame.kind != Kind::Commit) || (tcp && frame.kind == Kind::Mirror) {
            return Err(Error::Lane);
        }
        let mut next = self.clone();
        let n = frame.revision;
        if !tcp && frame.kind != Kind::Preview {
            if frame.kind == Kind::Commit {
                if n <= self.stream {
                    return Err(Error::Conflict);
                }
                next.stream = n;
            }
            let confirmed = self.state.revisions().1;
            if n <= confirmed {
                if frame.kind == Kind::Commit && n > self.last_mirror {
                    return Err(Error::Conflict);
                }
                if n < confirmed {
                    return Ok((next, Change::Ignore, None));
                }
                if frame.payload != self.saved {
                    return Err(Error::Conflict);
                }
                return Ok((next, Change::Ignore, Some(receipt)));
            }
        }
        let change = next.state.accept(data, fast, tcp)?;
        if frame.kind == Kind::Mirror {
            next.last_mirror = n;
        }
        if matches!(change, Change::SaveOnly | Change::ShowAndSave) {
            next.saved = frame.payload.to_vec();
        }
        Ok((next, change, (change != Change::Ignore).then_some(receipt)))
    }
}
