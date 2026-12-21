use std::{
    fs::File,
    io::Write,
    path::Path,
    sync::{Arc, OnceLock},
};

#[cfg(not(windows))]
use std::fs::OpenOptions;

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
pub(crate) const RECONNECT: &[u8] = b"kite-lab/2r";
const OID: &str = "2.16.840.1.101.3.4.3.17";

#[cfg(windows)]
fn win32(ok: i32, operation: &'static str) -> Result<()> {
    if ok == 0 {
        return Err(std::io::Error::last_os_error()).context(operation);
    }
    Ok(())
}

// Apply a protected current-user DACL in the same call that creates the path.
#[cfg(windows)]
fn create_private(path: &str) -> Result<File> {
    use std::{
        ffi::OsStr,
        mem::{size_of, zeroed},
        os::windows::{
            ffi::OsStrExt,
            io::{AsRawHandle, FromRawHandle, OwnedHandle},
        },
        ptr::null_mut,
    };
    use windows_sys::Win32::{
        Foundation::{GENERIC_WRITE, INVALID_HANDLE_VALUE, SECURITY_ATTRIBUTES},
        Security::{
            AddAccessAllowedAceEx, GetLengthSid, GetTokenInformation, InitializeAcl,
            InitializeSecurityDescriptor, SetSecurityDescriptorControl,
            SetSecurityDescriptorDacl, TokenUser, ACCESS_ALLOWED_ACE, ACL, ACL_REVISION,
            SE_DACL_PROTECTED, SECURITY_DESCRIPTOR, SECURITY_DESCRIPTOR_REVISION, TOKEN_QUERY,
            TOKEN_USER,
        },
        Storage::FileSystem::{CreateFileW, CREATE_NEW, FILE_ALL_ACCESS, FILE_ATTRIBUTE_NORMAL},
        System::Threading::{GetCurrentProcess, OpenProcessToken},
    };

    let mut token = null_mut();
    win32(
        unsafe { OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &mut token) },
        "open current process token",
    )?;
    let token = unsafe { OwnedHandle::from_raw_handle(token) };

    let mut token_bytes = 0;
    unsafe {
        GetTokenInformation(
            token.as_raw_handle(),
            TokenUser,
            null_mut(),
            0,
            &mut token_bytes,
        );
    }
    if token_bytes < size_of::<TOKEN_USER>() as u32 {
        return Err(std::io::Error::last_os_error()).context("size current process token user");
    }
    let mut token_info = vec![0usize; (token_bytes as usize).div_ceil(size_of::<usize>())];
    win32(
        unsafe {
            GetTokenInformation(
                token.as_raw_handle(),
                TokenUser,
                token_info.as_mut_ptr().cast(),
                token_bytes,
                &mut token_bytes,
            )
        },
        "read current process token user",
    )?;
    let sid = unsafe { (*token_info.as_ptr().cast::<TOKEN_USER>()).User.Sid };
    ensure!(!sid.is_null(), "current process token has no user SID");
    let sid_bytes = unsafe { GetLengthSid(sid) };
    if sid_bytes == 0 {
        return Err(std::io::Error::last_os_error()).context("read current process user SID");
    }

    let acl_bytes = size_of::<ACL>()
        .checked_add(size_of::<ACCESS_ALLOWED_ACE>() - size_of::<u32>())
        .and_then(|size| size.checked_add(sid_bytes as usize))
        .context("owner ACL size")?;
    ensure!(acl_bytes <= u16::MAX as usize, "owner ACL is too large");
    let mut acl_storage = vec![0u32; acl_bytes.div_ceil(size_of::<u32>())];
    let acl = acl_storage.as_mut_ptr().cast::<ACL>();
    win32(
        unsafe { InitializeAcl(acl, acl_bytes as u32, ACL_REVISION) },
        "initialize owner ACL",
    )?;
    win32(
        unsafe { AddAccessAllowedAceEx(acl, ACL_REVISION, 0, FILE_ALL_ACCESS, sid) },
        "grant current user private-file access",
    )?;

    let mut descriptor: SECURITY_DESCRIPTOR = unsafe { zeroed() };
    let descriptor_ptr = (&mut descriptor as *mut SECURITY_DESCRIPTOR).cast();
    win32(
        unsafe { InitializeSecurityDescriptor(descriptor_ptr, SECURITY_DESCRIPTOR_REVISION) },
        "initialize private-file security descriptor",
    )?;
    win32(
        unsafe { SetSecurityDescriptorDacl(descriptor_ptr, 1, acl, 0) },
        "set private-file DACL",
    )?;
    win32(
        unsafe {
            SetSecurityDescriptorControl(
                descriptor_ptr,
                SE_DACL_PROTECTED,
                SE_DACL_PROTECTED,
            )
        },
        "protect private-file DACL",
    )?;

    let mut name: Vec<u16> = OsStr::new(path).encode_wide().collect();
    ensure!(!name.contains(&0), "private-file path contains NUL");
    name.push(0);
    let mut attributes = SECURITY_ATTRIBUTES {
        nLength: size_of::<SECURITY_ATTRIBUTES>() as u32,
        lpSecurityDescriptor: descriptor_ptr,
        bInheritHandle: 0,
    };
    let handle = unsafe {
        CreateFileW(
            name.as_ptr(),
            GENERIC_WRITE,
            0,
            &mut attributes,
            CREATE_NEW,
            FILE_ATTRIBUTE_NORMAL,
            null_mut(),
        )
    };
    if handle == INVALID_HANDLE_VALUE {
        return Err(std::io::Error::last_os_error()).context("create private file");
    }
    Ok(unsafe { File::from_raw_handle(handle) })
}

#[cfg(not(windows))]
fn create_private(path: &str) -> Result<File> {
    let mut opts = OpenOptions::new();
    opts.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        opts.mode(0o600);
    }
    Ok(opts.open(path)?)
}

fn save(path: &str, pem: String) -> Result<()> {
    let pem = zeroize::Zeroizing::new(pem);
    let mut f = create_private(path)?;
    let result = (|| -> Result<()> {
        f.write_all(pem.as_bytes())?;
        f.sync_all()?;
        Ok(())
    })();
    drop(f);
    if result.is_err() {
        let _ = std::fs::remove_file(path);
    }
    result
}

/// Generate a 30-day ML-DSA-44 identity. Returns the SHA-256 certificate pin.
/// Keep the key private. Exchange the pin over an independent channel.
pub fn generate(prefix: &str) -> Result<String> {
    let key = KeyPair::generate_for(&PKCS_ML_DSA_44)?;
    let mut p = CertificateParams::new(vec![NAME.to_owned()])?;
    p.is_ca = rcgen::IsCa::ExplicitNoCa;
    let mut serial = [0; 16];
    ::aws_lc_rs::rand::fill(&mut serial).map_err(|_| anyhow::anyhow!("random serial"))?;
    serial[0] = (serial[0] & 0x7f) | 1;
    p.serial_number = Some(rcgen::SerialNumber::from_slice(&serial));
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
    let key_path = format!("{prefix}.key");
    save(&key_path, key.serialize_pem())?;
    if let Err(err) = save(&cert_path, cert.pem()) {
        let _ = std::fs::remove_file(key_path);
        return Err(err);
    }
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
    ensure!(!c.is_ca(), "CA certificates are forbidden");
    let eku = c.extended_key_usage()?.context("missing EKU")?.value;
    ensure!(
        eku.server_auth
            && eku.client_auth
            && !eku.any
            && !eku.code_signing
            && !eku.email_protection
            && !eku.time_stamping
            && !eku.ocsp_signing
            && eku.other.is_empty()
            && c.key_usage()?.is_some_and(|k| k.value.flags == 1),
        "wrong key usage"
    );
    ensure!(
        c.subject_alternative_name()?.is_some_and(|ns| matches!(
            ns.value.general_names.as_slice(),
            [x509_parser::extensions::GeneralName::DNSName(NAME)]
        )),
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
    pub(crate) local: CertificateDer<'static>,
    pub(crate) key: PrivateKeyDer<'static>,
    pub(crate) seen: std::sync::Mutex<std::collections::HashMap<String, u64>>,
    resume: OnceLock<ClientConfig>,
    cache: crate::tickets::Cache,
    pub(crate) peer: CertificateDer<'static>,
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
        Ok(Self {
            local,
            key,
            peer,
            seen: Default::default(),
            resume: OnceLock::new(),
            cache: Default::default(),
        })
    }
    pub(crate) fn valid_now(&self) -> Result<()> {
        validate(&self.local)?;
        validate(&self.peer)?;
        Ok(())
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
        resume: bool,
    ) -> Result<()> {
        ensure!(
            proto == Some(if resume { RECONNECT } else { ALPN })
                && certs == Some(std::slice::from_ref(&self.peer)),
            "peer or ALPN mismatch"
        );
        validate(&self.local)?;
        validate(&self.peer)?;
        Ok(())
    }
    pub(crate) fn client(&self, resume: bool) -> Result<ClientConfig> {
        if resume {
            if let Some(c) = self.resume.get() {
                return Ok(c.clone());
            }
        }
        let mut cfg = ClientConfig::builder_with_provider(provider())
            .with_protocol_versions(&[&rustls::version::TLS13])?
            .with_root_certificates(self.roots()?)
            .with_client_auth_cert(vec![self.local.clone()], self.key.clone_key())?;
        cfg.enable_early_data = false;
        if resume {
            cfg.alpn_protocols = vec![RECONNECT.to_vec()];
            cfg.resumption = rustls::client::Resumption::in_memory_sessions(1);
            return Ok(self.resume.get_or_init(|| cfg).clone());
        }
        cfg.alpn_protocols = vec![ALPN.to_vec()];
        cfg.resumption = rustls::client::Resumption::disabled();
        Ok(cfg)
    }
    pub(crate) fn server(&self, resume: bool) -> Result<ServerConfig> {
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
        cfg.send_tls13_tickets = usize::from(resume);
        if resume {
            cfg.alpn_protocols = vec![RECONNECT.to_vec()];
            cfg.session_storage = self.cache.handshake();
        }
        cfg.max_early_data_size = 0;
        Ok(cfg)
    }
}
fn provider() -> Arc<rustls::crypto::CryptoProvider> {
    let mut provider = aws_lc_rs::default_provider();
    provider.kx_groups = vec![aws_lc_rs::kx_group::X25519MLKEM768];
    static ALG: OnceLock<rustls::crypto::WebPkiSupportedAlgorithms> = OnceLock::new();
    provider.signature_verification_algorithms = *ALG.get_or_init(|| {
        let entry = *provider
            .signature_verification_algorithms
            .mapping
            .iter()
            .find(|(scheme, _)| *scheme == rustls::SignatureScheme::ML_DSA_44)
            .expect("ML-DSA-44 required");
        rustls::crypto::WebPkiSupportedAlgorithms {
            all: entry.1,
            mapping: Box::leak(Box::new([entry])),
        }
    });
    Arc::new(provider)
}
