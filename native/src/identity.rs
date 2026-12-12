use std::{fs::OpenOptions, io::Write, path::Path, sync::Arc};

use ::aws_lc_rs::signature::{UnparsedPublicKey, ML_DSA_44};
use anyhow::{ensure, Context, Result};
use rcgen::{
    CertificateParams, DistinguishedName, DnType, ExtendedKeyUsagePurpose, KeyPair,
    KeyUsagePurpose, PKCS_ML_DSA_44,
};
use rustls::{
    crypto::aws_lc_rs,
    pki_types::{pem::PemObject, CertificateDer, PrivateKeyDer},
    ClientConfig, RootCertStore, ServerConfig,
};
use sha2::{Digest, Sha256};
use x509_parser::prelude::{FromDer, X509Certificate};

pub(crate) const NAME: &str = "peer.kite.invalid";
pub(crate) const ALPN: &[u8] = b"kite-lab/2";
const OID: &str = "2.16.840.1.101.3.4.3.17";

fn save(path: &str, pem: String) -> Result<()> {
    let mut opts = OpenOptions::new();
    opts.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.mode(0o600);
    }
    opts.open(path)?.write_all(pem.as_bytes())?;
    Ok(())
}

/// Generate a 30-day ML-DSA-44 identity. Returns the SHA-256 certificate pin.
/// Keep the key private. Exchange the pin over an independent channel.
pub fn generate(prefix: &str) -> Result<String> {
    let key = KeyPair::generate_for(&PKCS_ML_DSA_44)?;
    let mut p = CertificateParams::new(vec![NAME.to_owned()])?;
    p.distinguished_name = DistinguishedName::new();
    p.distinguished_name.push(DnType::CommonName, NAME);
    let now = time::OffsetDateTime::now_utc();
    p.not_before = now - time::Duration::minutes(5);
    p.not_after = now + time::Duration::days(30);
    p.key_usages = vec![KeyUsagePurpose::DigitalSignature];
    p.extended_key_usages = vec![
        ExtendedKeyUsagePurpose::ServerAuth,
        ExtendedKeyUsagePurpose::ClientAuth,
    ];
    let cert = p.self_signed(&key)?;
    let cert_path = format!("{prefix}.crt");
    ensure!(
        !Path::new(&cert_path).exists(),
        "certificate already exists"
    );
    save(&format!("{prefix}.key"), key.serialize_pem())?;
    save(&cert_path, cert.pem())?;
    Ok(format!("{:x}", Sha256::digest(cert.der())))
}

// The independent pin and this self-signature check narrow the trust store.
// rustls still performs its normal chain, name and CertificateVerify checks.
fn validate(der: &[u8]) -> Result<Vec<u8>> {
    let (rest, c) =
        X509Certificate::from_der(der).map_err(|_| anyhow::anyhow!("bad X.509 certificate"))?;
    ensure!(
        rest.is_empty() && c.validity().is_valid() && c.subject() == c.issuer(),
        "invalid leaf"
    );
    for alg in [
        &c.public_key().algorithm,
        &c.signature_algorithm,
        &c.tbs_certificate.signature,
    ] {
        ensure!(
            alg.algorithm.to_id_string() == OID && alg.parameters.is_none(),
            "require ML-DSA-44"
        );
    }
    let eku = c.extended_key_usage()?.context("missing EKU")?.value;
    ensure!(
        eku.server_auth
            && eku.client_auth
            && c.key_usage()?.is_some_and(|k| k.value.digital_signature()),
        "wrong key usage"
    );
    ensure!(
        c.subject_alternative_name()?.is_some_and(|ns| ns
            .value
            .general_names
            .iter()
            .any(|n| matches!(n, x509_parser::extensions::GeneralName::DNSName(NAME)))),
        "missing Kite name"
    );
    let public = c.public_key().subject_public_key.data.as_ref();
    UnparsedPublicKey::new(&ML_DSA_44, public)
        .verify(c.tbs_certificate.as_ref(), &c.signature_value.data)
        .map_err(|_| anyhow::anyhow!("invalid self-signature"))?;
    Ok(public.to_vec())
}

/// Immutable credentials for exactly one local and one approved peer identity.
pub struct Credentials {
    local: CertificateDer<'static>,
    key: PrivateKeyDer<'static>,
    peer: CertificateDer<'static>,
}
impl Credentials {
    pub fn load(prefix: &str, peer: impl AsRef<Path>, pin: &str) -> Result<Self> {
        let local = CertificateDer::from_pem_file(format!("{prefix}.crt"))?;
        let key = PrivateKeyDer::from_pem_file(format!("{prefix}.key"))?;
        let peer = CertificateDer::from_pem_file(peer)?;
        ensure!(
            format!("{:x}", Sha256::digest(&peer)).eq_ignore_ascii_case(pin),
            "peer fingerprint mismatch"
        );
        ensure!(
            validate(&local)? != validate(&peer)?,
            "identities must differ"
        );
        Ok(Self { local, key, peer })
    }
    fn roots(&self) -> Result<RootCertStore> {
        let mut roots = RootCertStore::empty();
        roots.add(self.peer.clone())?;
        Ok(roots)
    }
    pub(crate) fn check(
        &self,
        certs: Option<&[CertificateDer<'_>]>,
        proto: Option<&[u8]>,
    ) -> Result<()> {
        ensure!(
            proto == Some(ALPN) && certs == Some(std::slice::from_ref(&self.peer)),
            "peer or ALPN mismatch"
        );
        validate(&self.local)?;
        validate(&self.peer)?;
        Ok(())
    }
    pub(crate) fn client(&self) -> Result<ClientConfig> {
        let mut cfg = ClientConfig::builder_with_provider(provider())
            .with_protocol_versions(&[&rustls::version::TLS13])?
            .with_root_certificates(self.roots()?)
            .with_client_auth_cert(vec![self.local.clone()], self.key.clone_key())?;
        cfg.alpn_protocols = vec![ALPN.to_vec()];
        cfg.resumption = rustls::client::Resumption::disabled();
        cfg.enable_early_data = false;
        Ok(cfg)
    }
    pub(crate) fn server(&self) -> Result<ServerConfig> {
        let verify = rustls::server::WebPkiClientVerifier::builder_with_provider(
            Arc::new(self.roots()?),
            provider(),
        )
        .build()?;
        let mut cfg = ServerConfig::builder_with_provider(provider())
            .with_protocol_versions(&[&rustls::version::TLS13])?
            .with_client_cert_verifier(verify)
            .with_single_cert(vec![self.local.clone()], self.key.clone_key())?;
        cfg.alpn_protocols = vec![ALPN.to_vec()];
        cfg.send_tls13_tickets = 0;
        cfg.max_early_data_size = 0;
        Ok(cfg)
    }
}
fn provider() -> Arc<rustls::crypto::CryptoProvider> {
    let mut provider = aws_lc_rs::default_provider();
    provider.kx_groups = vec![aws_lc_rs::kx_group::X25519MLKEM768];
    Arc::new(provider)
}
