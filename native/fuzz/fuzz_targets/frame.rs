#![no_main]
use kite_state::{Frame, Receiver, MAX_RECORD};
use libfuzzer_sys::fuzz_target;

fuzz_target!(|data: &[u8]| {
    if let Ok(frame) = Frame::parse(data) {
        let mut buf = [0; MAX_RECORD];
        let len = frame.encode(&mut buf).unwrap();
        assert_eq!(&buf[..len], data);
        for (fast, tcp) in [(true, false), (false, false), (false, true)] {
            let mut state = Receiver::default();
            let _ = state.accept(data, fast, tcp);
            if let Ok((s, _, _)) = kite_state::session::Session::default().stage(data, fast, tcp) {
                let _ = s.stage(data, fast, tcp);
            }
            let (shown, saved) = state.revisions();
            assert!(saved <= shown);
        }
    }
});
