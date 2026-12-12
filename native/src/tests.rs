use super::*;
use serde_json::Value;
use tokio::io::{duplex, AsyncReadExt, AsyncWriteExt};

#[test]
fn shared_vectors() -> Result<()> {
    let vectors: Value = serde_json::from_str(include_str!("../../docs/vectors.json"))?;
    assert_eq!(vectors["alpn"], "kite-lab/2");
    let valid = vectors["valid"].as_array().unwrap();
    assert!(valid.len() >= 6);
    for v in valid {
        let b = hex::decode(v["wire"].as_str().unwrap())?;
        let f = parse(&b)?;
        assert_eq!(v["kind"], format!("{:02x}", f.kind as u8));
        assert_eq!(v["revision"], f.revision.to_string());
        assert_eq!(v["payload"], hex::encode(f.payload));
        assert_eq!(b, encode(f.kind, f.revision, f.payload)?);
    }
    for v in vectors["invalid"].as_array().unwrap() {
        assert!(parse(&hex::decode(v.as_str().unwrap())?).is_err());
    }
    let check = |tcp: bool, rows: &Value| -> Result<()> {
        let mut m = Merge::default();
        for row in rows.as_array().unwrap() {
            let kind = match row[0].as_str().unwrap() {
                "01" => Kind::Preview,
                "02" => Kind::Commit,
                "42" => Kind::Mirror,
                _ => panic!("unknown vector"),
            };
            let fast = row
                .get(6)
                .map_or(kind != Kind::Commit, |lane| lane == "datagram");
            let f = encode(
                kind,
                row[1].as_str().unwrap().parse()?,
                &hex::decode(row[2].as_str().unwrap())?,
            )?;
            let before = m.clone();
            let result = m.apply(&f, fast, tcp);
            if row[5] == "error" {
                assert!(result.is_err(), "{row}");
                assert_eq!(before.state, m.state);
                assert_eq!(before.view.saved, m.view.saved);
            } else {
                let (_, ack) = result?;
                assert_eq!(row[5], ack.map_or("-".into(), |a| format!("{:02x}", a[0])));
            }
            assert_eq!(row[3], m.view.shown);
            assert_eq!(row[4], m.view.confirmed);
        }
        Ok(())
    };
    check(false, &vectors["trace"])?;
    for case in vectors["cases"].as_array().unwrap() {
        check(case["transport"] == "tcp", &case["rows"])?;
    }
    Ok(())
}

#[tokio::test]
async fn rejecting_prevents_receipt_and_reuse() -> Result<()> {
    let (local, mut peer) = duplex(1024);
    let mut s = Subscriber::new(Wire::tcp(local));
    peer.write_all(&encode(Kind::Commit, 1, b"candidate")?)
        .await?;
    let err = s.receive_validated(|_| bail!("schema")).await.unwrap_err();
    assert!(err.is::<Rejected>());
    assert_eq!(s.snapshot().confirmed, 0);
    assert!(s.receive().await.is_err());
    let mut b = [0; 11];
    assert_eq!(peer.read(&mut b).await?, 0);
    Ok(())
}
#[tokio::test]
async fn operation_deadline_includes_write_and_cancellation_is_terminal() -> Result<()> {
    let (local, _peer) = duplex(1);
    let mut p = Publisher::new(Wire::tcp(local));
    assert!(!p.commit(&[]).await.unwrap_err().is::<UnknownOutcome>());
    let e = p
        .commit_with_timeout(b"commit", Duration::from_millis(20))
        .await
        .unwrap_err();
    assert_eq!(e.downcast_ref::<UnknownOutcome>().unwrap().revision, 1);
    assert!(p.commit(b"later").await.is_err());
    let (local, _peer) = duplex(1);
    let mut s = Subscriber::new(Wire::tcp(local));
    assert!(tokio::time::timeout(Duration::from_millis(10), s.receive())
        .await
        .is_err());
    assert!(s.receive().await.is_err());
    Ok(())
}

#[test]
fn bounded_transition_invariants() -> Result<()> {
    fn walk(m: Merge, depth: u8) -> Result<()> {
        if depth == 0 {
            return Ok(());
        }
        for kind in [Kind::Commit, Kind::Preview, Kind::Mirror] {
            for n in 1..=3 {
                let mut next = m.clone();
                let f = encode(kind, n, &[n as u8])?;
                if let Ok((change, ack)) = next.apply(&f, kind != Kind::Commit, false) {
                    assert!(next.view.confirmed <= next.view.shown);
                    assert!(
                        next.view.shown >= m.view.shown && next.view.confirmed >= m.view.confirmed
                    );
                    assert!(next.state.stream_revision() >= m.state.stream_revision());
                    if change != Change::Ignore {
                        assert!(ack.is_some());
                    }
                    if next.view.confirmed > 0 {
                        assert_eq!(next.view.saved, [next.view.confirmed as u8]);
                    }
                    if next.view.shown > 0 {
                        assert_eq!(next.view.displayed, [next.view.shown as u8]);
                    }
                    walk(next, depth - 1)?;
                }
            }
        }
        Ok(())
    }
    walk(Merge::default(), 5)
}

#[tokio::test]
async fn invalid_lane_is_terminal() -> Result<()> {
    let (local, mut peer) = duplex(1024);
    let mut sub = Subscriber::new(Wire::tcp(local));
    peer.write_all(&encode(Kind::Mirror, 1, b"invalid")?)
        .await?;
    peer.write_all(&encode(Kind::Commit, 2, b"late")?).await?;
    assert!(sub.receive().await.is_err());
    assert!(sub.receive().await.is_err());
    assert_eq!(sub.snapshot().confirmed, 0);
    Ok(())
}

#[tokio::test]
async fn coalesce_live_quic_and_reject_next_commit() -> Result<()> {
    let mut nonce = [0; 16];
    aws_lc_rs::rand::fill(&mut nonce).unwrap();
    let base = std::env::temp_dir().join(format!("kite-test-{}", hex::encode(nonce)));
    std::fs::create_dir(&base)?;
    struct Cleanup(std::path::PathBuf);
    impl Drop for Cleanup {
        fn drop(&mut self) {
            for f in ["a.key", "a.crt", "b.key", "b.crt"] {
                let _ = std::fs::remove_file(self.0.join(f));
            }
            let _ = std::fs::remove_dir(&self.0);
        }
    }
    let _cleanup = Cleanup(base.clone());
    let a = base.join("a").to_string_lossy().into_owned();
    let b = base.join("b").to_string_lossy().into_owned();
    let pin_a = generate(&a)?;
    let pin_b = generate(&b)?;
    let sender = Credentials::load(&a, base.join("b.crt"), &pin_b)?;
    let reader = Credentials::load(&b, base.join("a.crt"), &pin_a)?;
    let listener = Listener::bind(reader, "127.0.0.1:0".parse()?, Transport::Quic).await?;
    let (publisher, mut subscriber) = tokio::try_join!(
        connect(&sender, listener.local_addr()?, Transport::Quic),
        listener.accept()
    )?;
    let mut live = publisher.into_live()?;
    // The current-thread runtime cannot run the worker during this burst.
    for i in 0..100 {
        live.publish_preview(&[i])?;
    }
    let event = tokio::time::timeout(Duration::from_secs(2), subscriber.receive()).await??;
    assert_eq!(event, Some(Change::Show));
    assert_eq!(subscriber.snapshot().displayed, [99]);
    let (receipt, rejected) = tokio::join!(
        live.commit(b"invalid"),
        subscriber.receive_validated(|_| bail!("schema"))
    );
    assert!(receipt.unwrap_err().is::<UnknownOutcome>());
    assert!(rejected.unwrap_err().is::<Rejected>());
    assert_eq!(subscriber.snapshot().confirmed, 0);
    Ok(())
}
