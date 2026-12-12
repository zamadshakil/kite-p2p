package kite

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
const alpn = "kite-lab/2"

type identity struct {
	pair tls.Certificate
	leaf *x509.Certificate
}

func makeID(classic bool) (identity, error) {
	var sk crypto.Signer
	var err error
	if classic {
		_, sk, err = ed25519.GenerateKey(rand.Reader)
	} else {
		sk, err = mldsa.GenerateKey(mldsa.MLDSA44())
	}
	if err != nil {
		return identity{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return identity{}, err
	}
	t := time.Now()
	crt := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: peerName}, DNSNames: []string{peerName},
		NotBefore: t.Add(-time.Minute * 5), NotAfter: t.Add(30 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, crt, crt, sk.Public(), sk)
	if err != nil {
		return identity{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return identity{}, err
	}
	return identity{tls.Certificate{Certificate: [][]byte{der}, PrivateKey: sk, Leaf: leaf}, leaf}, nil
}

func fingerprint(c *x509.Certificate) string { return fmt.Sprintf("%x", sha256.Sum256(c.Raw)) }
func exportID(prefix string) error {
	id, err := makeID(false)
	if err != nil {
		return err
	}
	key, err := x509.MarshalPKCS8PrivateKey(id.pair.PrivateKey)
	if err != nil {
		return err
	}
	for _, v := range []struct {
		suffix, label string
		b             []byte
	}{{".key", "PRIVATE KEY", key}, {".crt", "CERTIFICATE", id.leaf.Raw}} {
		f, e := os.OpenFile(prefix+v.suffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		e = pem.Encode(f, &pem.Block{Type: v.label, Bytes: v.b})
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	fmt.Printf("Public certificate: %s.crt   SHA-256 %s\nKeep the .key file private.\n", prefix, fingerprint(id.leaf))
	return nil
}

func exactLeaf(c *x509.Certificate) bool {
	k, ok := c.PublicKey.(*mldsa.PublicKey)
	return ok && k.Parameters() == mldsa.MLDSA44() && c.SignatureAlgorithm == x509.MLDSA44 && bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}
func readIDs(prefix, peerFile, pin string) (identity, *x509.Certificate, error) {
	var id identity
	pair, e := tls.LoadX509KeyPair(prefix+".crt", prefix+".key")
	if e != nil {
		return id, nil, e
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
	return identity{pair, own}, peer, nil
}

// The only trust anchor is the provisioned peer leaf. Normal TLS verification
// remains enabled in BOTH directions. VerifyConnection narrows it further.
func tlsProfile(id identity, peer *x509.Certificate, server, classic bool) *tls.Config {
	return profile(id, peer, server, classic, false)
}
func profile(id identity, peer *x509.Certificate, server, classic, resume bool) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	curve := tls.X25519MLKEM768
	proto := alpn
	if resume {
		proto = resumeALPN
	}
	if classic {
		curve = tls.X25519
		proto = "baseline-lab/1"
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, Certificates: []tls.Certificate{id.pair},
		NextProtos: []string{proto}, SessionTicketsDisabled: true, CurvePreferences: []tls.CurveID{curve}}
	if server {
		cfg.ClientCAs = roots
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else {
		cfg.RootCAs = roots
		cfg.ServerName = peerName
		// Always present this pinned leaf, even when issuer-name matching changes.
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &id.pair, nil }
	}
	if resume && !classic {
		cfg.SessionTicketsDisabled = false
		if server {
			vault := new(ticketVault)
			cfg.WrapSession, cfg.UnwrapSession = vault.issue, vault.take
		} else {
			cfg.ClientSessionCache = tls.NewLRUClientSessionCache(1)
		}
	}
	// Check immutable certificate properties once per profile. Both leaf
	// validity windows and the exact negotiated peer are checked on every dial.
	valid := classic || (exactLeaf(peer) && exactLeaf(id.leaf))
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if cs.Version != tls.VersionTLS13 || cs.CurveID != curve || cs.NegotiatedProtocol != proto || (cs.DidResume && (!resume || classic)) || len(cs.VerifiedChains) == 0 || len(cs.PeerCertificates) != 1 || !bytes.Equal(cs.PeerCertificates[0].Raw, peer.Raw) {
			return errors.New("peer or profile mismatch")
		}
		now := time.Now()
		if !valid || now.Before(peer.NotBefore) || now.After(peer.NotAfter) || now.Before(id.leaf.NotBefore) || now.After(id.leaf.NotAfter) {
			return errors.New("unexpected signature profile")
		}
		return nil
	}
	return cfg
}
