//! Private signaling for one approved IPv4 ICE candidate. Transfer the
//! signed envelopes confidentially. A signature does not encrypt ICE secrets.
use crate::{adapter::Pair, net, Credentials, Publisher, Subscriber};
use anyhow::{ensure, Context, Result};
use ml_dsa::{
    pkcs8::{DecodePrivateKey, DecodePublicKey},
    MlDsa44, Signature, SigningKey, VerifyingKey,
};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::{
    net::{Ipv4Addr, SocketAddr, SocketAddrV4},
    sync::{Arc, Mutex},
    time::{Duration, SystemTime, UNIX_EPOCH},
};
use tokio::{sync::mpsc, time::timeout};
use webrtc_ice::{
    agent::{agent_config::AgentConfig, Agent},
    candidate::{candidate_base::unmarshal_candidate, Candidate, CandidateType},
    mdns::MulticastDnsMode,
    network_type::NetworkType,
    url::Url,
};
use webrtc_util::Conn;
use x509_parser::prelude::{FromDer, X509Certificate};

const CONTEXT: &[u8] = b"kite-lab/2 ice invitation v1";
const SIG: usize = 2420;
type Remote = Arc<dyn Candidate + Send + Sync>;
fn now() -> Result<u64> {
    Ok(SystemTime::now().duration_since(UNIX_EPOCH)?.as_secs())
}
fn hash(b: &[u8]) -> String {
    hex::encode(Sha256::digest(b))
}

/// Optional authenticated UDP TURN service. Use the other peer's allocated
/// relay IPv4 address as Route::allowed. The OS routes the TURN socket.
pub struct Relay {
    pub server: SocketAddrV4,
    pub username: String,
    pub password: String,
}
/// Explicit address policy, one UDP component. No multicast or directory.
pub struct Route {
    pub local: Ipv4Addr,
    pub allowed: Ipv4Addr,
    pub relay: Option<Relay>,
}
impl Route {
    fn kind(&self) -> CandidateType {
        if self.relay.is_some() {
            CandidateType::Relay
        } else {
            CandidateType::Host
        }
    }
    fn config(&self) -> Result<AgentConfig> {
        let local = self.local;
        net::approved(SocketAddr::from((local, 0)))?;
        let mut urls = Vec::new();
        if let Some(r) = &self.relay {
            for addr in [*r.server.ip(), self.allowed] {
                ensure!(
                    !addr.is_unspecified()
                        && !addr.is_multicast()
                        && !addr.is_broadcast()
                        && !addr.is_link_local(),
                    "invalid relay address"
                );
            }
            ensure!(
                r.server.port() != 0 && !r.username.is_empty() && !r.password.is_empty(),
                "relay configuration"
            );
            let mut url = Url::parse_url(&format!("turn:{}?transport=udp", r.server))?;
            url.username.clone_from(&r.username);
            url.password.clone_from(&r.password);
            urls.push(url);
        } else {
            net::approved(SocketAddr::from((self.allowed, 0)))?;
        }
        Ok(AgentConfig {
            urls,
            network_types: vec![NetworkType::Udp4],
            candidate_types: vec![self.kind()],
            multicast_dns_mode: MulticastDnsMode::Disabled,
            include_loopback: local.is_loopback(),
            ip_filter: Arc::new(Some(Box::new(move |a| a == local))),
            ..Default::default()
        })
    }
}
#[derive(Serialize, Deserialize)]
#[serde(rename_all = "PascalCase", deny_unknown_fields)]
struct Envelope {
    from: String,
    to: String,
    challenge: String,
    expires: u64,
    user: String,
    password: String,
    candidate: String,
}
fn sign(id: &Credentials, e: &Envelope) -> Result<Vec<u8>> {
    let message = serde_json::to_vec(e)?;
    ensure!(message.len() + SIG <= 8192, "oversize invitation");
    let key = SigningKey::<MlDsa44>::from_pkcs8_der(id.key.secret_der())
        .map_err(|_| anyhow::anyhow!("ML-DSA signing key format"))?;
    let sig = key
        .expanded_key()
        .sign_deterministic(&message, CONTEXT)
        .map_err(|_| anyhow::anyhow!("sign invitation"))?;
    let mut b = sig.encode().to_vec();
    b.extend(message);
    Ok(b)
}
fn verify(id: &Credentials, r: &Route, b: &[u8], challenge: &str) -> Result<(Envelope, Remote)> {
    ensure!(
        (SIG + 1..=8192).contains(&b.len()),
        "invalid invitation size"
    );
    let (_rest, cert) =
        X509Certificate::from_der(&id.peer).map_err(|_| anyhow::anyhow!("invalid certificate"))?;
    let key = VerifyingKey::<MlDsa44>::from_public_key_der(cert.public_key().raw)
        .map_err(|_| anyhow::anyhow!("invalid public key"))?;
    let sig = Signature::<MlDsa44>::try_from(&b[..SIG])
        .map_err(|_| anyhow::anyhow!("invalid invitation"))?;
    ensure!(
        key.verify_with_context(&b[SIG..], CONTEXT, &sig),
        "invalid invitation signature"
    );
    id.valid_now()?;
    // serde also allows positional arrays for structs. Require an object here.
    ensure!(
        b[SIG..].iter().find(|v| !v.is_ascii_whitespace()) == Some(&b'{'),
        "expected object"
    );
    let e: Envelope = serde_json::from_slice(&b[SIG..])
        .map_err(|_| anyhow::anyhow!("invalid invitation fields"))?;
    let t = now()?;
    ensure!(
        e.from == hash(&id.peer)
            && e.to == hash(&id.local)
            && e.challenge == challenge
            && e.expires > t
            && e.expires <= t + 150
            && (4..=256).contains(&e.user.len())
            && (22..=256).contains(&e.password.len())
            && e.candidate.len() <= 512,
        "invitation outside policy"
    );
    let c =
        unmarshal_candidate(&e.candidate).map_err(|_| anyhow::anyhow!("invalid ICE address"))?;
    ensure!(
        c.address() == r.allowed.to_string()
            && c.port() > 0
            && c.component() == 1
            && c.network_type() == NetworkType::Udp4
            && c.candidate_type() == r.kind(),
        "unapproved candidate"
    );
    Ok((e, Arc::new(c)))
}

pub(crate) struct Lease(Arc<Agent>);
impl Drop for Lease {
    fn drop(&mut self) {
        let a = self.0.clone();
        if let Ok(handle) = tokio::runtime::Handle::try_current() {
            handle.spawn(async move {
                let _ = a.close().await;
            });
        }
    }
}
/// One live offer. An invalid answer does not consume it. Drop to release early.
pub struct Pending<'a> {
    id: &'a Credentials,
    route: Route,
    lease: Arc<Mutex<Option<Lease>>>,
    challenge: String,
    expires: u64,
}
impl Drop for Pending<'_> {
    fn drop(&mut self) {
        if let Ok(mut slot) = self.lease.lock() {
            slot.take();
        }
    }
}
impl Credentials {
    async fn gather(&self, route: Route, challenge: String) -> Result<(Pending<'_>, Vec<u8>)> {
        self.valid_now()?;
        let a = Arc::new(Agent::new(route.config()?).await?);
        let lease = Lease(a.clone());
        let (tx, mut rx) = mpsc::channel(1);
        a.on_candidate(Box::new(move |c| {
            if c.is_none() {
                let _ = tx.try_send(());
            }
            Box::pin(async {})
        }));
        a.gather_candidates()?;
        timeout(Duration::from_secs(6), rx.recv())
            .await?
            .context("candidate gathering stopped")?;
        let candidates = a.get_local_candidates().await?;
        ensure!(
            candidates.len() == 1 && candidates[0].candidate_type() == route.kind(),
            "expected one candidate"
        );
        if route.relay.is_none() {
            ensure!(
                candidates[0].address() == route.local.to_string(),
                "wrong interface"
            );
        }
        let (user, password) = a.get_local_user_credentials().await;
        let expires = now()? + 120;
        let b = sign(
            self,
            &Envelope {
                from: hash(&self.local),
                to: hash(&self.peer),
                challenge,
                expires,
                user,
                password,
                candidate: candidates[0].marshal(),
            },
        )?;
        let slot = Arc::new(Mutex::new(Some(lease)));
        let weak = Arc::downgrade(&slot);
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_secs(120)).await;
            if let Some(slot) = weak.upgrade() {
                if let Ok(mut g) = slot.lock() {
                    g.take();
                }
            }
        });
        Ok((
            Pending {
                id: self,
                route,
                lease: slot,
                challenge: hash(&b),
                expires,
            },
            b,
        ))
    }
    /// Create an offer for a privately provisioned peer.
    pub async fn offer(&self, route: Route) -> Result<(Pending<'_>, Vec<u8>)> {
        self.gather(route, String::new()).await
    }
    /// Verify before gathering. The callback must send the answer privately.
    pub async fn answer<F>(&self, route: Route, offer: &[u8], send: F) -> Result<Subscriber>
    where
        F: FnOnce(&[u8]) -> Result<()>,
    {
        let (e, c) = verify(self, &route, offer, "")?;
        let digest = hash(offer);
        {
            let mut seen = self
                .seen
                .lock()
                .map_err(|_| anyhow::anyhow!("cache unavailable"))?;
            let t = now()?;
            seen.retain(|_, exp| *exp > t);
            ensure!(
                seen.len() < 64 && seen.insert(digest.clone(), e.expires).is_none(),
                "duplicate offer or full cache"
            );
        }
        let (mut p, b) = self.gather(route, digest).await?;
        send(&b)?;
        Ok(Subscriber::new(p.connect(e, c, false).await?))
    }
}
impl Pending<'_> {
    /// Verify a signed answer before claiming this offer and starting QUIC.
    pub async fn dial(&mut self, answer: &[u8]) -> Result<Publisher> {
        let (e, c) = verify(self.id, &self.route, answer, &self.challenge)?;
        Ok(Publisher::new(self.connect(e, c, true).await?))
    }
    async fn connect(&mut self, e: Envelope, c: Remote, writer: bool) -> Result<net::Wire> {
        let secs = e.expires.min(self.expires).saturating_sub(now()?).min(12);
        ensure!(secs > 0, "offer expired");
        let lease = self
            .lease
            .lock()
            .ok()
            .and_then(|mut g| g.take())
            .context("expired or used offer")?;
        let remote = SocketAddr::from((self.route.allowed, c.port()));
        let a = lease.0.clone();
        a.add_remote_candidate(&c)?;
        let (_cancel, rx) = mpsc::channel(1);
        let conn: Arc<dyn Conn + Send + Sync> = timeout(Duration::from_secs(secs), async {
            let c: Arc<dyn Conn + Send + Sync> = if writer {
                a.dial(rx, e.user, e.password).await?
            } else {
                a.accept(rx, e.user, e.password).await?
            };
            Ok::<_, anyhow::Error>(c)
        })
        .await??;
        let pair = Pair::start(lease, conn, remote)?;
        net::selected(self.id, pair, remote, writer).await
    }
}
