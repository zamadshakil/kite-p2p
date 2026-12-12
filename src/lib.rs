//! Kite revision 2. One publisher, one snapshot per message, no time synchronization.
//! The caller supplies an authenticated channel and stores the actual object.
//! Use session::Session for duplicates and receipts. Receiver is the low-level frontier only.
pub const HEADER: usize = 11;
pub const MAX_RECORD: usize = HEADER + 900;
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
#[repr(u8)]
pub enum Kind {
    Preview = 1,
    Commit = 2,
    Mirror = 66,
    Mirrored = 194,
    Seen = 129,
    Applied = 130,
}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Error {
    Length,
    Revision,
    Type,
    Lane,
    Conflict,
}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Frame<'a> {
    pub kind: Kind,
    pub revision: u64,
    pub payload: &'a [u8],
}
impl<'a> Frame<'a> {
    pub fn parse(b: &'a [u8]) -> Result<Self, Error> {
        if !(HEADER..=MAX_RECORD).contains(&b.len()) {
            return Err(Error::Length);
        }
        let kind = match b[0] {
            1 => Kind::Preview,
            2 => Kind::Commit,
            66 => Kind::Mirror,
            194 => Kind::Mirrored,
            129 => Kind::Seen,
            130 => Kind::Applied,
            _ => return Err(Error::Type),
        };
        let revision = u64::from_be_bytes(b[1..9].try_into().map_err(|_| Error::Length)?);
        if revision == 0 {
            return Err(Error::Revision);
        }
        let payload = &b[HEADER..];
        if u16::from_be_bytes([b[9], b[10]]) as usize != payload.len()
            || matches!(kind, Kind::Seen | Kind::Applied | Kind::Mirrored) != payload.is_empty()
        {
            return Err(Error::Length);
        }
        Ok(Self {
            kind,
            revision,
            payload,
        })
    }
    pub fn encode(self, out: &mut [u8]) -> Result<usize, Error> {
        let n = HEADER + self.payload.len();
        if n > MAX_RECORD
            || n > out.len()
            || matches!(self.kind, Kind::Seen | Kind::Applied | Kind::Mirrored)
                != self.payload.is_empty()
        {
            return Err(Error::Length);
        }
        if self.revision == 0 {
            return Err(Error::Revision);
        }
        out[0] = self.kind as u8;
        out[1..9].copy_from_slice(&self.revision.to_be_bytes());
        out[9..11].copy_from_slice(&(self.payload.len() as u16).to_be_bytes());
        out[11..n].copy_from_slice(self.payload);
        Ok(n)
    }
}
/// The only three positive decisions. SaveOnly must not move the visible cursor.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
#[repr(u8)]
pub enum Change {
    Ignore = 0,
    Show = 1,
    SaveOnly = 2,
    ShowAndSave = 3,
}
#[derive(Default, Debug, Clone, Copy, PartialEq, Eq)]
pub struct Receiver {
    shown: u64,
    saved: u64,
}
impl Receiver {
    pub fn revisions(&self) -> (u64, u64) {
        (self.shown, self.saved)
    }
    /// Apply in stream order for commits. Previews can arrive in any order.
    pub fn accept(&mut self, b: &[u8], datagram: bool, tcp: bool) -> Result<Change, Error> {
        let f = Frame::parse(b)?;
        if !matches!(f.kind, Kind::Preview | Kind::Commit | Kind::Mirror) {
            return Err(Error::Type);
        }
        if (tcp && f.kind == Kind::Mirror) || ((f.kind != Kind::Commit && !tcp) != datagram) {
            return Err(Error::Lane);
        }
        let save = matches!(f.kind, Kind::Commit | Kind::Mirror);
        if save && (f.revision <= self.saved || f.revision == self.shown) {
            return Err(Error::Conflict);
        }
        let show = f.revision > self.shown;
        if save {
            self.saved = f.revision
        }
        if show {
            self.shown = f.revision
        }
        Ok(match (show, save) {
            (true, true) => Change::ShowAndSave,
            (true, false) => Change::Show,
            (false, true) => Change::SaveOnly,
            _ => Change::Ignore,
        })
    }
}

// Each instance has a private scratch buffer. The host serializes calls.
// No filesystem, clock, IPC, WASI, random or networking imports.
#[cfg(target_arch = "wasm32")]
mod bridge {
    use super::*;
    use std::cell::RefCell;
    thread_local! {static INPUT:RefCell<[u8;MAX_RECORD]>=const{RefCell::new([0;MAX_RECORD])};}
    #[no_mangle]
    pub extern "C" fn input_ptr() -> usize {
        INPUT.with(|b| b.as_ptr() as usize)
    }
    #[no_mangle]
    pub extern "C" fn decide(n: usize, datagram: u32, tcp: u32, shown: u64, saved: u64) -> u32 {
        if n > MAX_RECORD || saved > shown || datagram > 1 || tcp > 1 {
            return 255;
        }
        INPUT.with(|cell| {
            let mut rx = Receiver { shown, saved };
            match rx.accept(&cell.borrow()[..n], datagram == 1, tcp == 1) {
                Ok(x) => x as u32,
                Err(_) => 255,
            }
        })
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    fn make(k: Kind, s: u64) -> Vec<u8> {
        let mut p = [0; MAX_RECORD];
        let n = Frame {
            kind: k,
            revision: s,
            payload: b"A",
        }
        .encode(&mut p)
        .unwrap();
        p[..n].to_vec()
    }
    #[test]
    fn vector() {
        let b = make(Kind::Preview, 1);
        assert_eq!(b, [1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 1, 65]);
        for i in 0..b.len() {
            assert!(Frame::parse(&b[..i]).is_err())
        }
    }
    #[test]
    fn reordered() {
        let mut r = Receiver::default();
        assert_eq!(
            r.accept(&make(Kind::Preview, 8), true, false),
            Ok(Change::Show)
        );
        assert_eq!(
            r.accept(&make(Kind::Commit, 7), false, false),
            Ok(Change::SaveOnly)
        );
        assert_eq!(
            r.accept(&make(Kind::Preview, 5), true, false),
            Ok(Change::Ignore)
        );
        assert_eq!(r.revisions(), (8, 7));
        assert_eq!(
            r.accept(&make(Kind::Commit, 9), false, false),
            Ok(Change::ShowAndSave)
        );
        assert_eq!(r.revisions(), (9, 9));
    }
    #[test]
    fn invalid_never_mutates() {
        let mut r = Receiver::default();
        let a = make(Kind::Commit, 1);
        assert_eq!(r.accept(&a, true, false), Err(Error::Lane));
        assert_eq!(r.revisions(), (0, 0));
        r.accept(&a, false, false).unwrap();
        assert_eq!(r.accept(&a, false, false), Err(Error::Conflict));
        assert_eq!(r.revisions(), (1, 1));
    }
    #[test]
    fn mirror_uses_datagram_only() {
        let mut r = Receiver::default();
        let m = make(Kind::Mirror, 3);
        assert_eq!(r.accept(&m, false, true), Err(Error::Lane));
        assert_eq!(r.accept(&m, false, false), Err(Error::Lane));
        assert_eq!(r.accept(&m, true, false), Ok(Change::ShowAndSave));
        assert_eq!(r.revisions(), (3, 3));
    }
    #[test]
    fn all_delivery_orders() {
        // Enumerate all orders preserving the order of two commits. Previews may disappear.
        fn visit(rx: Receiver, used: u8) {
            let (v, c) = rx.revisions();
            assert!(v >= c);
            if used & 0b10010 == 0b10010 {
                assert_eq!((v, c), (5, 5))
            }
            for seq in 1..=5 {
                let bit = 1 << (seq - 1);
                if used & bit != 0 || (seq == 5 && used & 2 == 0) {
                    continue;
                }
                let k = if seq == 2 || seq == 5 {
                    Kind::Commit
                } else {
                    Kind::Preview
                };
                let mut s = rx;
                s.accept(&make(k, seq), k == Kind::Preview, false).unwrap();
                assert!(s.shown >= v && s.saved >= c);
                visit(s, used | bit)
            }
        }
        visit(Receiver::default(), 0)
    }
}

pub mod session;
