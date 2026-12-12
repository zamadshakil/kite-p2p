//! A single-use, in-memory TLS 1.3 session store per approved pair.
//! A handshake receives its own view so concurrent handshakes cannot
//! accidentally refresh an earlier lineage's deadline.
use rustls::server::StoresServerSessions;
use std::{
    sync::{Arc, Mutex},
    time::{Duration, Instant},
};
use zeroize::Zeroizing;

struct Entry {
    key: Vec<u8>,
    state: Zeroizing<Vec<u8>>,
    until: Instant,
}
#[derive(Default, Clone)]
pub(crate) struct Cache(Arc<Mutex<Option<Entry>>>);

pub(crate) struct Handshake {
    shared: Cache,
    inherited: Mutex<Option<Instant>>,
}
impl Cache {
    pub fn handshake(&self) -> Arc<Handshake> {
        Arc::new(Handshake {
            shared: self.clone(),
            inherited: Mutex::default(),
        })
    }
}
impl std::fmt::Debug for Handshake {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Kite ticket store")
    }
}
impl StoresServerSessions for Handshake {
    fn can_cache(&self) -> bool {
        true
    }
    fn get(&self, _: &[u8]) -> Option<Vec<u8>> {
        None
    }
    fn take(&self, key: &[u8]) -> Option<Vec<u8>> {
        let mut slot = self.shared.0.lock().ok()?;
        if slot.as_ref()?.key != key {
            return None;
        }
        let mut entry = slot.take()?;
        if entry.until <= Instant::now() {
            return None;
        }
        *self.inherited.lock().ok()? = Some(entry.until);
        Some(std::mem::take(&mut entry.state))
    }
    fn put(&self, key: Vec<u8>, value: Vec<u8>) -> bool {
        let state = Zeroizing::new(value);
        let Ok(mut slot) = self.shared.0.lock() else {
            return false;
        };
        let Ok(deadline) = self.inherited.lock() else {
            return false;
        };
        let now = Instant::now();
        let until = deadline.unwrap_or(now + Duration::from_secs(120));
        if until <= now {
            return false;
        }
        *slot = Some(Entry { key, state, until });
        true
    }
}
#[test]
fn bounded_lineage_and_single_use() {
    let cache = Cache::default();
    assert!(cache.handshake().put(vec![1], vec![2]));
    let until = cache.0.lock().unwrap().as_ref().unwrap().until;
    let second = cache.handshake();
    assert_eq!(second.take(&[1]), Some(vec![2]));
    assert_eq!(second.take(&[1]), None);
    assert!(cache.handshake().put(vec![3], vec![4]));
    assert!(second.put(vec![5], vec![6]));
    assert_eq!(cache.0.lock().unwrap().as_ref().unwrap().until, until);
    cache.0.lock().unwrap().as_mut().unwrap().until = Instant::now();
    assert_eq!(cache.handshake().take(&[5]), None);
}
