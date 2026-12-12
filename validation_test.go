package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"testing/iotest"
	"time"
)

// Fixed wire examples, independent of the encoder and parser.
func TestKiteWireVectors(t *testing.T) {
	for _, v := range []struct {
		wire string
		r    record
	}{
		{"010000000000000001000141", record{preview, 1, []byte("A")}},
		{"020102030405060708000300ff09", record{commit, 0x0102030405060708, []byte{0, 255, 9}}},
		{"8100000000000000010000", record{preview | reply, 1, nil}},
		{"82ffffffffffffffff0000", record{commit | reply, ^uint64(0), nil}},
	} {
		wire, err := hex.DecodeString(v.wire)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.r.encode()
		if err != nil || !bytes.Equal(got, wire) {
			t.Fatalf("encode %x: %x, %v", wire, got, err)
		}
		decoded, err := decode(wire)
		if err != nil || decoded.Seq != v.r.Seq || decoded.Kind != v.r.Kind || !bytes.Equal(decoded.Body, v.r.Body) {
			t.Fatalf("decode %x: %+v, %v", wire, decoded, err)
		}
	}
}

func TestKiteFrameBoundaries(t *testing.T) {
	if head != 11 || maxBody != 900 {
		t.Fatal("wire profile changed")
	}
	payload := bytes.Repeat([]byte{7}, 900)
	full, err := (record{commit, 101, payload}).encode()
	if err != nil {
		t.Fatal(err)
	}
	input := iotest.OneByteReader(bytes.NewReader(bytes.Repeat(full, 2)))
	for i := 0; i < 2; i++ {
		got, err := readFrame(input)
		if err != nil || !bytes.Equal(full, got) {
			t.Fatalf("fragmented frame %d: %v", i, err)
		}
		if _, err = decode(got); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readFrame(input); !errors.Is(err, io.EOF) {
		t.Fatal("expected clean EOF")
	}
	for prefix := 0; prefix < len(full); prefix++ {
		if _, err := decode(full[:prefix]); err == nil {
			t.Fatalf("accepted short datagram %d", prefix)
		}
		if _, err := readFrame(bytes.NewReader(full[:prefix])); err == nil {
			t.Fatalf("accepted short stream %d", prefix)
		}
	}
	bad := append(bytes.Clone(full), 0)
	bad[10]++ // the length now correctly declares 901 bytes
	if _, err := readFrame(bytes.NewReader(bad[:head])); !errors.Is(err, malformed) {
		t.Fatalf("size limit must apply before reading the body: %v", err)
	}
	if _, err := decode(bad); err == nil {
		t.Fatal("oversize datagram accepted")
	}
	for _, wire := range []string{
		"01000000000000000100014142", // trailing byte
		"000000000000000001000141",   // unknown type
		"030000000000000001000141",
		"810000000000000001000141", // response with payload
		"0200000000000000010000",   // empty checkpoint
		"010000000000000000000141", // reserved sequence
		"8200000000000000000000",
	} {
		b, err := hex.DecodeString(wire)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decode(b); err == nil {
			t.Errorf("accepted %x", b)
		}
	}
	for _, r := range []record{
		{preview, 1, nil}, {commit, 0, payload}, {commit, 1, bad[head:]},
		{0x83, 1, nil}, {preview | reply, 2, payload},
	} {
		if _, err := r.encode(); err == nil {
			t.Errorf("encoded invalid kind %x sequence %d", r.Kind, r.Seq)
		}
	}
}

func TestKiteDisplayAndCheckpointOrder(t *testing.T) {
	var s receiver
	step := func(kind byte, n uint64, value string, accepted bool, expected view) {
		t.Helper()
		ok, err := s.apply(record{kind, n, []byte(value)})
		if err != nil || ok != accepted || s.snapshot() != expected {
			t.Fatalf("kind %x seq %d accepted=%v error=%v state=%+v", kind, n, ok, err, s.snapshot())
		}
	}
	step(preview, 3, "C", true, view{3, "C", 0, "", 0})
	step(commit, 2, "B", true, view{3, "C", 2, "B", 0}) // reliable data arrives late
	step(preview, 1, "A", false, view{3, "C", 2, "B", 1})
	step(preview, 3, "C", false, view{3, "C", 2, "B", 2})
	before := s.snapshot()
	for _, r := range []record{
		{commit, 2, []byte("changed")}, {commit, 1, []byte("old")}, {commit, 3, []byte("conflict")},
		{commit | reply, 4, nil}, {preview | reply, 4, nil}, {commit, 0, []byte("zero")}, {commit, 4, nil},
		{preview, 4, make([]byte, maxBody+1)},
	} {
		ok, err := s.apply(r)
		if ok || err == nil || s.snapshot() != before {
			t.Fatalf("invalid transition for kind %x sequence %d", r.Kind, r.Seq)
		}
	}
	step(commit, 7, "G", true, view{7, "G", 7, "G", 2})
	step(preview, 6, "F", false, view{7, "G", 7, "G", 3})
	step(preview, 8, "H", true, view{8, "H", 7, "G", 3})
}

func validationID(t *testing.T) identity {
	t.Helper()
	id, err := makeID(false)
	if err != nil {
		t.Fatal(err)
	}
	pk, ok := id.leaf.PublicKey.(*mldsa.PublicKey)
	if !ok || pk.Parameters() != mldsa.MLDSA44() || id.leaf.SignatureAlgorithm != x509.MLDSA44 {
		t.Fatal("wrong certificate profile")
	}
	h := sha256.Sum256(id.leaf.Raw)
	if fingerprint(id.leaf) != hex.EncodeToString(h[:]) {
		t.Fatal("pin must cover DER leaf")
	}
	return id
}

func TestKiteMutualPinPolicy(t *testing.T) {
	a, b, other := validationID(t), validationID(t), validationID(t)
	for _, server := range []bool{true, false} {
		cfg := tlsProfile(a, b.leaf, server, false)
		if cfg.InsecureSkipVerify || cfg.MinVersion != tls.VersionTLS13 || cfg.MaxVersion != tls.VersionTLS13 ||
			!cfg.SessionTicketsDisabled || len(cfg.NextProtos) != 1 || cfg.NextProtos[0] != "kite-lab/2" ||
			len(cfg.CurvePreferences) != 1 || cfg.CurvePreferences[0] != tls.X25519MLKEM768 ||
			cfg.VerifyConnection == nil {
			t.Fatalf("unsafe profile, server=%v", server)
		}
		if server && (cfg.ClientAuth != tls.RequireAndVerifyClientCert || cfg.ClientCAs == nil) {
			t.Fatal("missing mandatory client verification")
		}
		if !server && (cfg.RootCAs == nil || cfg.ServerName != "peer.kite.invalid") {
			t.Fatal("missing peer verification")
		}
		peer := []*x509.Certificate{b.leaf}
		state := tls.ConnectionState{Version: tls.VersionTLS13, CurveID: tls.X25519MLKEM768, NegotiatedProtocol: "kite-lab/2",
			PeerCertificates: peer, VerifiedChains: [][]*x509.Certificate{peer}}
		if err := cfg.VerifyConnection(state); err != nil {
			t.Fatalf("valid state: %v", err)
		}
		for name, mutate := range map[string]func(*tls.ConnectionState){
			"wrong pin": func(x *tls.ConnectionState) {
				x.PeerCertificates = []*x509.Certificate{other.leaf}
				x.VerifiedChains = [][]*x509.Certificate{x.PeerCertificates}
			},
			"extra certificate": func(x *tls.ConnectionState) { x.PeerCertificates = []*x509.Certificate{b.leaf, other.leaf} },
			"no certificate":    func(x *tls.ConnectionState) { x.PeerCertificates = nil },
			"unverified":        func(x *tls.ConnectionState) { x.VerifiedChains = nil },
			"downgraded":        func(x *tls.ConnectionState) { x.CurveID = tls.X25519 },
			"wrong protocol":    func(x *tls.ConnectionState) { x.NegotiatedProtocol = "baseline-lab/1" },
			"wrong version":     func(x *tls.ConnectionState) { x.Version = tls.VersionTLS12 },
			"resumed":           func(x *tls.ConnectionState) { x.DidResume = true },
		} {
			altered := state
			mutate(&altered)
			if err := cfg.VerifyConnection(altered); err == nil {
				t.Errorf("server=%v accepted %s", server, name)
			}
		}
	}
}

// Drive the TLS handshake at the QUIC API boundary. No sockets, test targets,
// or wall-clock timeouts are required. Packet protection is tested separately.
func exchangeHandshake(t *testing.T, client, server *tls.Config) error {
	t.Helper()
	sides := [2]*tls.QUICConn{
		tls.QUICClient(&tls.QUICConfig{TLSConfig: client}),
		tls.QUICServer(&tls.QUICConfig{TLSConfig: server}),
	}
	for _, side := range sides {
		defer side.Close()
		side.SetTransportParameters(nil)
		if err := side.Start(t.Context()); err != nil {
			return err
		}
	}
	for range 16 {
		progress := false
		for i, side := range sides {
			for {
				ev := side.NextEvent()
				if ev.Kind == tls.QUICNoEvent {
					break
				}
				switch ev.Kind {
				case tls.QUICWriteData:
					progress = true
					if err := sides[1-i].HandleData(ev.Level, bytes.Clone(ev.Data)); err != nil {
						return err
					}
				case tls.QUICErrorEvent:
					return ev.Err
				}
			}
		}
		if sides[0].ConnectionState().HandshakeComplete && sides[1].ConnectionState().HandshakeComplete {
			return nil
		}
		if !progress {
			break
		}
	}
	return errors.New("mutual authentication did not complete")
}

func TestKiteInMemoryTLS(t *testing.T) {
	a, b, c := validationID(t), validationID(t), validationID(t)
	for _, tc := range []struct {
		name                 string
		clientPin, serverPin *x509.Certificate
		expired, accept      bool
	}{
		{"trusted", b.leaf, a.leaf, false, true},
		{"unexpected-server", c.leaf, a.leaf, false, false},
		{"unexpected-client", b.leaf, c.leaf, false, false},
		{"expired", b.leaf, a.leaf, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tlsProfile(a, tc.clientPin, false, false)
			server := tlsProfile(b, tc.serverPin, true, false)
			if tc.expired {
				client.Time = func() time.Time { return b.leaf.NotAfter.Add(time.Second) }
			}
			err := exchangeHandshake(t, client, server)
			if (err == nil) != tc.accept {
				t.Fatalf("handshake: %v", err)
			}
			if !tc.accept {
				var verify *tls.CertificateVerificationError
				if !errors.As(err, &verify) {
					t.Fatalf("expected certificate verification error: %v", err)
				}
			}
		})
	}
}
