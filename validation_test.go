package kite

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"testing"
	"testing/iotest"
	"time"
)

// Fixed wire examples, independent of the encoder and parser.
func TestKiteWireVectors(t *testing.T) {
	for _, v := range []struct {
		wire string
		r    session.Record
	}{
		{"010000000000000001000141", session.Record{Kind: session.Preview, Seq: 1, Body: []byte("A")}},
		{"020102030405060708000300ff09", session.Record{Kind: session.Commit, Seq: 0x0102030405060708, Body: []byte{0, 255, 9}}},
		{"8100000000000000010000", session.Record{Kind: session.Preview | session.Reply, Seq: 1, Body: nil}},
		{"82ffffffffffffffff0000", session.Record{Kind: session.Commit | session.Reply, Seq: ^uint64(0), Body: nil}},
	} {
		wire, err := hex.DecodeString(v.wire)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.r.Encode()
		if err != nil || !bytes.Equal(got, wire) {
			t.Fatalf("encode %x: %x, %v", wire, got, err)
		}
		decoded, err := session.Decode(wire)
		if err != nil || decoded.Seq != v.r.Seq || decoded.Kind != v.r.Kind || !bytes.Equal(decoded.Body, v.r.Body) {
			t.Fatalf("decode %x: %+v, %v", wire, decoded, err)
		}
	}
}

func TestKiteFrameBoundaries(t *testing.T) {
	if session.Head != 11 || session.MaxBody != 900 {
		t.Fatal("wire profile changed")
	}
	payload := bytes.Repeat([]byte{7}, 900)
	full, err := (session.Record{Kind: session.Commit, Seq: 101, Body: payload}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	input := iotest.OneByteReader(bytes.NewReader(bytes.Repeat(full, 2)))
	for i := 0; i < 2; i++ {
		got, err := session.ReadFrame(input)
		if err != nil || !bytes.Equal(full, got) {
			t.Fatalf("fragmented frame %d: %v", i, err)
		}
		if _, err = session.Decode(got); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := session.ReadFrame(input); !errors.Is(err, io.EOF) {
		t.Fatal("expected clean EOF")
	}
	for prefix := 0; prefix < len(full); prefix++ {
		if _, err := session.Decode(full[:prefix]); err == nil {
			t.Fatalf("accepted short datagram %d", prefix)
		}
		if _, err := session.ReadFrame(bytes.NewReader(full[:prefix])); err == nil {
			t.Fatalf("accepted short stream %d", prefix)
		}
	}
	bad := append(bytes.Clone(full), 0)
	bad[10]++ // the length now correctly declares 901 bytes
	if _, err := session.ReadFrame(bytes.NewReader(bad[:session.Head])); !errors.Is(err, session.Malformed) {
		t.Fatalf("size limit must apply before reading the body: %v", err)
	}
	if _, err := session.Decode(bad); err == nil {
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
		if _, err := session.Decode(b); err == nil {
			t.Errorf("accepted %x", b)
		}
	}
	for _, r := range []session.Record{
		{Kind: session.Preview, Seq: 1, Body: nil}, {Kind: session.Commit, Seq: 0, Body: payload}, {Kind: session.Commit, Seq: 1, Body: bad[session.Head:]},
		{Kind: 0x83, Seq: 1, Body: nil}, {Kind: session.Preview | session.Reply, Seq: 2, Body: payload},
	} {
		if _, err := r.Encode(); err == nil {
			t.Errorf("encoded invalid kind %x sequence %d", r.Kind, r.Seq)
		}
	}
}

func TestKiteDisplayAndCheckpointOrder(t *testing.T) {
	var s session.Receiver
	step := func(kind byte, n uint64, value string, accepted bool, expected session.View) {
		t.Helper()
		ok, err := s.Apply(session.Record{Kind: kind, Seq: n, Body: []byte(value)})
		if err != nil || ok != accepted || s.Snapshot() != expected {
			t.Fatalf("kind %x seq %d accepted=%v error=%v state=%+v", kind, n, ok, err, s.Snapshot())
		}
	}
	step(session.Preview, 3, "C", true, session.View{Shown: 3, Value: "C", Confirmed: 0, Saved: "", Skipped: 0})
	step(session.Commit, 2, "B", true, session.View{Shown: 3, Value: "C", Confirmed: 2, Saved: "B", Skipped: 0}) // reliable data arrives late
	step(session.Preview, 1, "A", false, session.View{Shown: 3, Value: "C", Confirmed: 2, Saved: "B", Skipped: 1})
	step(session.Preview, 3, "C", false, session.View{Shown: 3, Value: "C", Confirmed: 2, Saved: "B", Skipped: 2})
	before := s.Snapshot()
	for _, r := range []session.Record{
		{Kind: session.Commit, Seq: 2, Body: []byte("changed")}, {Kind: session.Commit, Seq: 1, Body: []byte("old")}, {Kind: session.Commit, Seq: 3, Body: []byte("conflict")},
		{Kind: session.Commit | session.Reply, Seq: 4, Body: nil}, {Kind: session.Preview | session.Reply, Seq: 4, Body: nil}, {Kind: session.Commit, Seq: 0, Body: []byte("zero")}, {Kind: session.Commit, Seq: 4, Body: nil},
		{Kind: session.Preview, Seq: 4, Body: make([]byte, session.MaxBody+1)},
	} {
		ok, err := s.Apply(r)
		if ok || err == nil || s.Snapshot() != before {
			t.Fatalf("invalid transition for kind %x sequence %d", r.Kind, r.Seq)
		}
	}
	step(session.Commit, 7, "G", true, session.View{Shown: 7, Value: "G", Confirmed: 7, Saved: "G", Skipped: 2})
	step(session.Preview, 6, "F", false, session.View{Shown: 7, Value: "G", Confirmed: 7, Saved: "G", Skipped: 3})
	step(session.Preview, 8, "H", true, session.View{Shown: 8, Value: "H", Confirmed: 7, Saved: "G", Skipped: 3})
}

func validationID(t *testing.T) session.Identity {
	t.Helper()
	id, err := session.MakeID(false)
	if err != nil {
		t.Fatal(err)
	}
	pk, ok := id.Leaf.PublicKey.(*mldsa.PublicKey)
	if !ok || pk.Parameters() != mldsa.MLDSA44() || id.Leaf.SignatureAlgorithm != x509.MLDSA44 {
		t.Fatal("wrong certificate profile")
	}
	h := sha256.Sum256(id.Leaf.Raw)
	if session.Fingerprint(id.Leaf) != hex.EncodeToString(h[:]) {
		t.Fatal("pin must cover DER leaf")
	}
	return id
}

func TestKiteMutualPinPolicy(t *testing.T) {
	a, b, other := validationID(t), validationID(t), validationID(t)
	for _, server := range []bool{true, false} {
		cfg := session.TlsProfile(a, b.Leaf, server, false)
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
		peer := []*x509.Certificate{b.Leaf}
		state := tls.ConnectionState{Version: tls.VersionTLS13, CurveID: tls.X25519MLKEM768, NegotiatedProtocol: "kite-lab/2",
			PeerCertificates: peer, VerifiedChains: [][]*x509.Certificate{peer}}
		if err := cfg.VerifyConnection(state); err != nil {
			t.Fatalf("valid state: %v", err)
		}
		for name, mutate := range map[string]func(*tls.ConnectionState){
			"wrong pin": func(x *tls.ConnectionState) {
				x.PeerCertificates = []*x509.Certificate{other.Leaf}
				x.VerifiedChains = [][]*x509.Certificate{x.PeerCertificates}
			},
			"extra certificate": func(x *tls.ConnectionState) { x.PeerCertificates = []*x509.Certificate{b.Leaf, other.Leaf} },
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
		{"trusted", b.Leaf, a.Leaf, false, true},
		{"unexpected-server", c.Leaf, a.Leaf, false, false},
		{"unexpected-client", b.Leaf, c.Leaf, false, false},
		{"expired", b.Leaf, a.Leaf, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := session.TlsProfile(a, tc.clientPin, false, false)
			server := session.TlsProfile(b, tc.serverPin, true, false)
			if tc.expired {
				client.Time = func() time.Time { return b.Leaf.NotAfter.Add(time.Second) }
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
