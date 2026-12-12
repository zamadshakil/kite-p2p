//! An application can reuse the core without Go, Wasm, the UI or a socket.
//! The host authenticates its transport and merges redundant copies first.
use kite_state::{Change, Frame, Kind, Receiver, MAX_RECORD};
fn main() {
    let mut object = Receiver::default();
    let mut buffer = [0u8; MAX_RECORD];
    for (kind, revision, value) in [(Kind::Preview, 9, "move"), (Kind::Commit, 8, "place")] {
        let size = Frame {
            kind,
            revision,
            payload: value.as_bytes(),
        }
        .encode(&mut buffer)
        .unwrap();
        let action = object
            .accept(&buffer[..size], kind == Kind::Preview, false)
            .unwrap();
        match action {
            Change::Show => println!("Display {value}"),
            Change::ShowAndSave => println!("Display and store {value}"),
            Change::SaveOnly => println!("Store {value}, leave the display alone"),
            Change::Ignore => (),
        }
    }
    assert_eq!(object.revisions(), (9, 8));
}
