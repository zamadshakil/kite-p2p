// Package tlswriter independently implements the writer side of the Kite
// TCP profile. It uses only the Go standard library. No Kite internals.
package tlswriter

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"net/netip"
	"os"
	"time"
)

func valid(c *x509.Certificate) bool {
	k, ok := c.PublicKey.(*mldsa.PublicKey)
	return ok && k.Parameters() == mldsa.MLDSA44() && c.SignatureAlgorithm == x509.MLDSA44 && bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}

// Push sends a preview and a checkpoint. The caller must independently
// authenticate pin, the lowercase SHA-256 digest of peer's DER encoding.
func Push(ctx context.Context, addr, prefix, peer, pin string, preview, commit []byte) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Port() == 0 || !(ap.Addr().IsLoopback() || ap.Addr().IsPrivate()) {
		return errors.New("private address required")
	}
	pair, err := tls.LoadX509KeyPair(prefix+".crt", prefix+".key")
	if err != nil {
		return err
	}
	own, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || !valid(own) || len(pair.Certificate) != 1 {
		return errors.New("check local certificate")
	}
	data, err := os.ReadFile(peer)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return errors.New("missing certificate")
	}
	h := sha256.Sum256(block.Bytes)
	their, err := x509.ParseCertificate(block.Bytes)
	if err != nil || hex.EncodeToString(h[:]) != pin || !valid(their) || bytes.Equal(their.RawSubjectPublicKeyInfo, own.RawSubjectPublicKeyInfo) {
		return errors.New("peer identity rejected")
	}
	roots := x509.NewCertPool()
	roots.AddCert(their)
	profile := &tls.Config{
		ServerName: "peer.kite.invalid", RootCAs: roots,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}, NextProtos: []string{"kite-lab/2"},
		MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &pair, nil },
		VerifyConnection: func(s tls.ConnectionState) error {
			if s.NegotiatedProtocol != "kite-lab/2" || s.DidResume || s.CurveID != tls.X25519MLKEM768 || len(s.VerifiedChains) == 0 || len(s.PeerCertificates) != 1 || !bytes.Equal(their.Raw, s.PeerCertificates[0].Raw) {
				return errors.New("wrong peer or protocol")
			}
			return nil
		}}
	d := tls.Dialer{Config: profile}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	for n, payload := range [][]byte{preview, commit} {
		if len(payload) < 1 || len(payload) > 900 {
			return errors.New("invalid snapshot length")
		}
		typ := byte(n + 1)
		buf := make([]byte, len(payload)+11)
		buf[0] = typ
		binary.BigEndian.PutUint64(buf[1:9], uint64(n+1))
		binary.BigEndian.PutUint16(buf[9:11], uint16(len(payload)))
		copy(buf[11:], payload)
		end := time.Now().Add(3 * time.Second)
		if t, ok := ctx.Deadline(); ok && t.Before(end) {
			end = t
		}
		if err = c.SetDeadline(end); err != nil {
			return err
		}
		if _, err = c.Write(buf); err != nil {
			return err
		}
		var ack [11]byte
		if _, err = io.ReadFull(c, ack[:]); err != nil {
			return err
		}
		if ack[0] != typ|128 || !bytes.Equal(ack[1:9], buf[1:9]) || ack[9] != 0 || ack[10] != 0 {
			return errors.New("incorrect receipt")
		}
	}
	return nil
}
