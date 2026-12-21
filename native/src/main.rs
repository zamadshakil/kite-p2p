use anyhow::{bail, Context, Result};
use kite_net::{
    connect,
    discovery::{Relay, Route},
    generate, Credentials, Listener, Publisher, Subscriber, Transport,
};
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
    let tcp = a.iter().any(|v| v == "-tcp");
    let resume = a.iter().any(|v| v == "-resume");
    if tcp && resume {
        bail!("resumption requires QUIC");
    }
    if role == "offer" || role == "answer" {
        if tcp || resume {
            bail!("discovery requires the full QUIC profile");
        }
        let relay = if a.iter().any(|v| v == "-turn") {
            Some(Relay {
                server: flag("-turn")?.parse()?,
                username: std::env::var("KITE_TURN_USER")?,
                password: std::env::var("KITE_TURN_PASSWORD")?,
            })
        } else {
            None
        };
        let route = Route {
            local: flag("-local")?.parse()?,
            allowed: flag("-allow")?.parse()?,
            relay,
        };
        let path = flag("-signal")?;
        if path.is_empty() {
            bail!("private signal path required");
        }
        let offer = format!("{path}.kite-offer");
        let answer = format!("{path}.kite-answer");
        if role == "offer" {
            let (mut pending, b) = id.offer(route).await?;
            let _file = Signal::write(&offer, &b)?;
            let w = pending.dial(&wait(&answer).await?).await?;
            return send(w, &mut BufReader::new(tokio::io::stdin()).lines()).await;
        }
        let mut file = None;
        let sub = id
            .answer(route, &wait(&offer).await?, |b| {
                file = Some(Signal::write(&answer, b)?);
                Ok(())
            })
            .await?;
        return listen(sub).await;
    }
    let mode = if tcp {
        Transport::Tcp
    } else if resume {
        Transport::Reconnect
    } else {
        Transport::Quic
    };
    let profile = if resume { "kite-lab/2r" } else { "kite-lab/2" };
    let count = if resume { 2 } else { 1 };
    let addr = flag("-addr")?.parse()?;
    match role.as_str() {
        "listen" => {
            let l = Listener::bind(id, addr, mode).await?;
            println!("Listening on {}", l.local_addr()?);
            for _ in 0..count {
                let sub = l.accept().await?;
                println!("Authenticated {mode:?} / {profile}");
                listen(sub).await?;
            }
        }
        "send" => {
            let mut lines = BufReader::new(tokio::io::stdin()).lines();
            for _ in 0..count {
                let w = connect(&id, addr, mode).await?;
                println!("Authenticated {mode:?} / {profile}");
                send(w, &mut lines).await?;
            }
        }
        _ => bail!("expected identity, listen, send, offer or answer"),
    }
    Ok(())
}
async fn listen(mut sub: Subscriber) -> Result<()> {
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
    Ok(())
}
async fn send(
    mut writer: Publisher,
    lines: &mut tokio::io::Lines<BufReader<tokio::io::Stdin>>,
) -> Result<()> {
    while let Some(s) = lines.next_line().await? {
        if s == "/quit" {
            break;
        }
        if !(1..=900).contains(&s.strip_prefix('~').unwrap_or(&s).len()) {
            continue;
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
    writer.close().await
}
struct Signal(String);
impl Drop for Signal {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}
impl Signal {
    fn write(path: &str, b: &[u8]) -> Result<Self> {
        use std::io::Write;
        let mut opts = std::fs::OpenOptions::new();
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        let mut f = opts.create_new(true).write(true).open(path)?;
        let guard = Self(path.to_owned());
        f.write_all(b)?;
        Ok(guard)
    }
}
fn open_signal(path: &str) -> std::io::Result<std::fs::File> {
    let mut opts = std::fs::OpenOptions::new();
    opts.read(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.custom_flags(libc::O_NONBLOCK | libc::O_NOFOLLOW | libc::O_CLOEXEC);
    }
    #[cfg(windows)]
    {
        use std::os::windows::fs::OpenOptionsExt;
        const FILE_FLAG_OPEN_REPARSE_POINT: u32 = 0x0020_0000;
        opts.custom_flags(FILE_FLAG_OPEN_REPARSE_POINT);
    }
    opts.open(path)
}
fn regular_signal(f: &std::fs::File) -> std::io::Result<bool> {
    let metadata = f.metadata()?;
    #[cfg(windows)]
    {
        use std::os::windows::fs::MetadataExt;
        const FILE_ATTRIBUTE_REPARSE_POINT: u32 = 0x0000_0400;
        if metadata.file_attributes() & FILE_ATTRIBUTE_REPARSE_POINT != 0 {
            return Ok(false);
        }
    }
    Ok(metadata.is_file())
}
async fn wait(path: &str) -> Result<Vec<u8>> {
    use std::io::Read;
    use tokio::time::{sleep, timeout, Duration};
    timeout(Duration::from_secs(120), async {
        loop {
            match open_signal(path) {
                Ok(f) => {
                    if !regular_signal(&f)? {
                        bail!("expected regular file");
                    }
                    let mut b = Vec::new();
                    f.take(8193).read_to_end(&mut b)?;
                    if b.len() > 8192 {
                        bail!("signal too large");
                    }
                    if b.len() > 2420 && b.last() == Some(&b'}') {
                        return Ok(b);
                    }
                }
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
                Err(e) => return Err(e.into()),
            }
            sleep(Duration::from_millis(100)).await;
        }
    })
    .await?
}

#[cfg(all(test, unix))]
mod tests {
    use super::{open_signal, regular_signal, wait};
    use std::{
        ffi::CString,
        os::unix::ffi::OsStrExt,
        path::PathBuf,
        sync::{
            atomic::{AtomicU64, Ordering},
            mpsc,
        },
        time::Duration,
    };

    static NEXT_PATH: AtomicU64 = AtomicU64::new(0);

    struct TempSignal(PathBuf);
    impl TempSignal {
        fn new(name: &str) -> Self {
            let sequence = NEXT_PATH.fetch_add(1, Ordering::Relaxed);
            Self(std::env::temp_dir().join(format!(
                "kite-signal-{name}-{}-{sequence}",
                std::process::id()
            )))
        }
        fn path(&self) -> &str {
            self.0.to_str().expect("UTF-8 temporary path")
        }
    }
    impl Drop for TempSignal {
        fn drop(&mut self) {
            let _ = std::fs::remove_file(&self.0);
        }
    }

    #[test]
    fn signal_open_rejects_fifo_without_blocking() {
        let signal = TempSignal::new("fifo");
        let path = CString::new(signal.0.as_os_str().as_bytes()).unwrap();
        let created = unsafe { libc::mkfifo(path.as_ptr(), 0o600) };
        assert_eq!(created, 0, "{}", std::io::Error::last_os_error());

        let owned_path = signal.path().to_owned();
        let (tx, rx) = mpsc::sync_channel(1);
        std::thread::spawn(move || tx.send(open_signal(&owned_path)).unwrap());
        let file = rx
            .recv_timeout(Duration::from_secs(1))
            .expect("FIFO open blocked")
            .expect("FIFO nonblocking open");
        assert!(!regular_signal(&file).unwrap(), "FIFO accepted");
    }

    #[test]
    fn signal_open_rejects_symlink() {
        let target = TempSignal::new("target");
        let link = TempSignal::new("link");
        std::fs::write(&target.0, b"regular").unwrap();
        std::os::unix::fs::symlink(&target.0, &link.0).unwrap();
        let error = open_signal(link.path()).unwrap_err();
        assert_eq!(error.raw_os_error(), Some(libc::ELOOP));
    }

    #[tokio::test]
    async fn wait_reads_regular_signal() {
        let signal = TempSignal::new("regular");
        let mut expected = vec![b'x'; 2421];
        *expected.last_mut().unwrap() = b'}';
        std::fs::write(&signal.0, &expected).unwrap();
        assert_eq!(wait(signal.path()).await.unwrap(), expected);
    }
}
