use anyhow::{Context, Result};
use kite_net::{connect, Credentials, Transport};

#[tokio::main]
async fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let pin = args
        .next()
        .context("expected Bob's trusted certificate pin")?;
    let addr = args
        .next()
        .context("expected Bob's private IP:port")?
        .parse()?;
    let id = Credentials::load("alice", "bob.crt", &pin)?;
    let mut peer = connect(&id, addr, Transport::Quic).await?;
    let _ = peer.preview(b"drag").await?;
    let receipt = peer.commit(b"drop").await?;
    println!(
        "revision {} applied in {:?}",
        receipt.revision, receipt.elapsed
    );
    peer.close().await
}
