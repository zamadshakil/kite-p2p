use anyhow::{bail, Context, Result};
use kite_net::{connect, generate, Credentials, Listener, Transport};
use tokio::io::{AsyncBufReadExt, BufReader};

#[tokio::main(worker_threads = 2)]
async fn main() -> Result<()> {
    let a: Vec<_> = std::env::args().collect();
    let flag = |name: &str| {
        a.windows(2)
            .find(|p| p[0] == name)
            .map(|p| p[1].as_str())
            .with_context(|| format!("missing {name}"))
    };
    let role = a.get(1).context("expected identity, listen or send")?;
    if role == "identity" {
        let prefix = a.get(2).context("expected key prefix")?;
        println!(
            "Public certificate: {prefix}.crt   SHA-256 {}",
            generate(prefix)?
        );
        return Ok(());
    }
    let id = Credentials::load(flag("-id")?, flag("-peer")?, flag("-pin")?)?;
    let mode = if a.iter().any(|v| v == "-tcp") {
        Transport::Tcp
    } else {
        Transport::Quic
    };
    let addr = flag("-addr")?.parse()?;
    match role.as_str() {
        "listen" => {
            let l = Listener::bind(id, addr, mode).await?;
            println!("Listening on {}", l.local_addr()?);
            let mut sub = l.accept().await?;
            println!("Authenticated {mode:?} / kite-lab/2");
            while sub.receive().await?.is_some() {
                let v = sub.snapshot();
                println!(
                    "displayed={} {:?} committed={} {:?}",
                    v.shown,
                    String::from_utf8_lossy(&v.displayed),
                    v.confirmed,
                    String::from_utf8_lossy(&v.saved)
                );
            }
        }
        "send" => {
            let mut writer = connect(&id, addr, mode).await?;
            println!("Authenticated {mode:?} / kite-lab/2");
            let mut lines = BufReader::new(tokio::io::stdin()).lines();
            while let Some(s) = lines.next_line().await? {
                if s == "/quit" {
                    break;
                }
                let result = if let Some(body) = s.strip_prefix('~') {
                    writer.preview(body.as_bytes()).await?
                } else {
                    Some(writer.commit(s.as_bytes()).await?)
                };
                match result {
                    Some(r) => println!("Receipt {} kind 0x{:x}", r.revision, r.kind as u8),
                    None => println!("Preview unconfirmed"),
                }
            }
            writer.close().await?;
        }
        _ => bail!("expected identity, listen or send"),
    }
    Ok(())
}
