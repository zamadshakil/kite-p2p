package session

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"time"
)

const peerName = "peer.kite.invalid"
const Alpn = "kite-lab/2"

type Identity struct {
	Pair tls.Certificate
	Leaf *x509.Certificate
}

func MakeID(classic bool) (Identity, error) {
	var sk crypto.Signer
	var err error
	if classic {
		_, sk, err = ed25519.GenerateKey(rand.Reader)
	} else {
		sk, err = mldsa.GenerateKey(mldsa.MLDSA44())
	}
	if err != nil {
		return Identity{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return Identity{}, err
	}
	t := time.Now()
	crt := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: peerName}, DNSNames: []string{peerName},
		NotBefore: t.Add(-time.Minute * 5), NotAfter: t.Add(30 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, crt, crt, sk.Public(), sk)
	if err != nil {
		return Identity{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return Identity{}, err
	}
	return Identity{tls.Certificate{Certificate: [][]byte{der}, PrivateKey: sk, Leaf: leaf}, leaf}, nil
}

func Fingerprint(c *x509.Certificate) string { return fmt.Sprintf("%x", sha256.Sum256(c.Raw)) }
func ExportID(prefix string) error {
	id, err := MakeID(false)
	if err != nil {
		return err
	}
	key, err := x509.MarshalPKCS8PrivateKey(id.Pair.PrivateKey)
	if err != nil {
		return err
	}
	var created []string
	complete := false
	defer func() {
		if !complete {
			for _, path := range created {
				_ = os.Remove(path)
			}
		}
	}()
	for _, v := range []struct {
		suffix, label string
		b             []byte
	}{{".key", "PRIVATE KEY", key}, {".crt", "CERTIFICATE", id.Leaf.Raw}} {
		f, e := CreatePrivate(prefix + v.suffix)
		if e != nil {
			return e
		}
		created = append(created, prefix+v.suffix)
		e = pem.Encode(f, &pem.Block{Type: v.label, Bytes: v.b})
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	complete = true
	fmt.Printf("Public certificate: %s.crt   SHA-256 %s\nKeep the .key file private.\n", prefix, Fingerprint(id.Leaf))
	return nil
}

func exactLeaf(c *x509.Certificate) bool {
	if c == nil || c.IsCA || c.KeyUsage != x509.KeyUsageDigitalSignature || len(c.ExtKeyUsage) != 2 || len(c.UnknownExtKeyUsage) > 0 || len(c.URIs)+len(c.IPAddresses)+len(c.EmailAddresses) != 0 || len(c.DNSNames) != 1 || c.DNSNames[0] != peerName {
		return false
	}
	client, server := false, false
	for _, eku := range c.ExtKeyUsage {
		client = client || eku == x509.ExtKeyUsageClientAuth
		server = server || eku == x509.ExtKeyUsageServerAuth
	}
	if !client || !server {
		return false
	}
	k, ok := c.PublicKey.(*mldsa.PublicKey)
	return ok && k.Parameters() == mldsa.MLDSA44() && c.SignatureAlgorithm == x509.MLDSA44 && bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}
func ReadIDs(prefix, peerFile, pin string) (Identity, *x509.Certificate, error) {
	var id Identity
	pair, e := tls.LoadX509KeyPair(prefix+".crt", prefix+".key")
	if e != nil {
		return id, nil, e
	}
	if len(pair.Certificate) != 1 {
		return id, nil, errors.New("expected a single leaf")
	}
	own, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		return id, nil, e
	}
	b, e := os.ReadFile(peerFile)
	if e != nil {
		return id, nil, e
	}
	p, _ := pem.Decode(b)
	if p == nil || p.Type != "CERTIFICATE" {
		return id, nil, errors.New("expected PEM peer certificate")
	}
	peer, e := x509.ParseCertificate(p.Bytes)
	if e != nil {
		return id, nil, e
	}
	want, e := hex.DecodeString(pin)
	h := sha256.Sum256(peer.Raw)
	if e != nil || !bytes.Equal(h[:], want) || bytes.Equal(peer.RawSubjectPublicKeyInfo, own.RawSubjectPublicKeyInfo) {
		return id, nil, errors.New("wrong peer fingerprint or same identity")
	}
	if !exactLeaf(own) || !exactLeaf(peer) {
		return id, nil, errors.New("require ML-DSA-44 certificates")
	}
	return Identity{pair, own}, peer, nil
}

// The only trust anchor is the provisioned peer leaf. Normal TLS verification
// remains enabled in BOTH directions. VerifyConnection narrows it further.
func TlsProfile(id Identity, peer *x509.Certificate, server, classic bool) *tls.Config {
	return Profile(id, peer, server, classic, false)
}
func Profile(id Identity, peer *x509.Certificate, server, classic, resume bool) *tls.Config {
	return profile(id, peer, server, classic, resume, Alpn)
}

// ResetControl uses the same mutual authentication for the isolated
// stream-per-update control. The application protocol is deliberately distinct.
func ResetControl(id Identity, peer *x509.Certificate, server bool) *tls.Config {
	return profile(id, peer, server, false, false, "kite-control/reset/1")
}
func profile(id Identity, peer *x509.Certificate, server, classic, resume bool, proto string) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	curve := tls.X25519MLKEM768
	if resume {
		proto = resumeALPN
	}
	if classic {
		curve = tls.X25519
		proto = "baseline-lab/1"
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, Certificates: []tls.Certificate{id.Pair},
		NextProtos: []string{proto}, SessionTicketsDisabled: true, CurvePreferences: []tls.CurveID{curve}}
	if server {
		cfg.ClientCAs = roots
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else {
		cfg.RootCAs = roots
		cfg.ServerName = peerName
		// Always present this pinned leaf, even when issuer-name matching changes.
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &id.Pair, nil }
	}
	if resume && !classic {
		cfg.SessionTicketsDisabled = false
		if server {
			vault := new(TicketVault)
			cfg.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
				session := cfg.Clone()
				session.GetConfigForClient = nil
				vault.Bind(session)
				return session, nil
			}
		} else {
			cfg.ClientSessionCache = tls.NewLRUClientSessionCache(1)
		}
	}
	// Check immutable certificate properties once per profile. Both leaf
	// validity windows and the exact negotiated peer are checked on every dial.
	valid := classic || (exactLeaf(peer) && exactLeaf(id.Leaf))
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if cs.Version != tls.VersionTLS13 || cs.CurveID != curve || cs.NegotiatedProtocol != proto || (cs.DidResume && (!resume || classic)) || len(cs.VerifiedChains) == 0 || len(cs.PeerCertificates) != 1 || !bytes.Equal(cs.PeerCertificates[0].Raw, peer.Raw) {
			return errors.New("peer or profile mismatch")
		}
		now := time.Now()
		if !valid || now.Before(peer.NotBefore) || now.After(peer.NotAfter) || now.Before(id.Leaf.NotBefore) || now.After(id.Leaf.NotAfter) {
			return errors.New("unexpected signature profile")
		}
		return nil
	}
	return cfg
}
