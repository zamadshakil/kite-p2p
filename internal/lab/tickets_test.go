package lab

import (
	"crypto/tls"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"testing"
	"time"
)

func TestSingleUseTickets(t *testing.T) {
	var v session.TicketVault
	var cfg tls.Config
	v.Bind(&cfg)
	s := &tls.SessionState{EarlyData: true}
	h, _ := cfg.WrapSession(tls.ConnectionState{}, s)
	if len(h) != 32 || s.EarlyData {
		t.Fatal("unsafe ticket")
	}
	if p, _ := cfg.UnwrapSession([]byte("bad"), tls.ConnectionState{}); p != nil {
		t.Fatal("wrong handle")
	}
	if p, _ := cfg.UnwrapSession(h, tls.ConnectionState{}); p != s {
		t.Fatal("ticket missing")
	}
	if p, _ := cfg.UnwrapSession(h, tls.ConnectionState{}); p != nil {
		t.Fatal("replay")
	}
	v.Bind(&cfg) // A resumed handshake without a matching take must not inherit the vault deadline.
	h, _ = cfg.WrapSession(tls.ConnectionState{DidResume: true}, s)
	if p, _ := cfg.UnwrapSession(h, tls.ConnectionState{}); p != nil {
		t.Fatal("expiry extended")
	}
}
func TestOverlappingTicketLineages(t *testing.T) {
	var v session.TicketVault
	var a, b, c tls.Config
	v.Bind(&a)
	v.Bind(&b)
	v.Bind(&c)
	h, _ := a.WrapSession(tls.ConnectionState{}, new(tls.SessionState))
	early := time.Now().Add(time.Second)
	v.Expires = early
	state, _ := b.UnwrapSession(h, tls.ConnectionState{})
	if state == nil {
		t.Fatal("missing initial session")
	}
	c.WrapSession(tls.ConnectionState{}, new(tls.SessionState))
	b.WrapSession(tls.ConnectionState{DidResume: true}, state)
	if v.Expires != early {
		t.Fatal("another full handshake extended this ticket")
	}
}
func TestReconnect(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.pq[0], r.pq[1]
	c, s := session.Profile(a, b.Leaf, false, false, true), session.Profile(b, a.Leaf, true, false, true)
	var out table
	for i, want := range []string{"false", "true", "true", "false"} {
		if i == 3 {
			s = session.Profile(b, a.Leaf, true, false, true)
		}
		if e := handSample(c, s, i, &out); e != nil {
			t.Fatal(e)
		}
		if out[i][2] != want {
			t.Fatal(out)
		}
	}
}
