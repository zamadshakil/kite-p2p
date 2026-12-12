package kite

import (
	"crypto/tls"
	"testing"
	"time"
)

func TestSingleUseTickets(t *testing.T) {
	var v ticketVault
	s := &tls.SessionState{EarlyData: true}
	h, _ := v.issue(tls.ConnectionState{}, s)
	if len(h) != 32 || s.EarlyData {
		t.Fatal("unsafe ticket")
	}
	if p, _ := v.take([]byte("bad"), tls.ConnectionState{}); p != nil {
		t.Fatal("wrong handle")
	}
	if p, _ := v.take(h, tls.ConnectionState{}); p != s {
		t.Fatal("ticket missing")
	}
	if p, _ := v.take(h, tls.ConnectionState{}); p != nil {
		t.Fatal("replay")
	}
	v.expires = time.Now().Add(-time.Second)
	h, _ = v.issue(tls.ConnectionState{DidResume: true}, s)
	if p, _ := v.take(h, tls.ConnectionState{}); p != nil {
		t.Fatal("expiry extended")
	}
}
func TestReconnect(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.pq[0], r.pq[1]
	c, s := profile(a, b.leaf, false, false, true), profile(b, a.leaf, true, false, true)
	var out table
	for i, want := range []string{"false", "true", "true", "false"} {
		if i == 3 {
			s = profile(b, a.leaf, true, false, true)
		}
		if e := handSample(c, s, i, &out); e != nil {
			t.Fatal(e)
		}
		if out[i][2] != want {
			t.Fatal(out)
		}
	}
}
