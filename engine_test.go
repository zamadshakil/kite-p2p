package kite

import (
	"github.com/zamadshakil/kite-p2p/internal/session"
	"math/rand/v2"
	"testing"
	"time"
)

func TestDifferential(t *testing.T) {
	rng := rand.New(rand.NewPCG(99, 1))
	for j := 0; j < 128; j++ {
		var a, b session.Receiver
		for n := 0; n < 80; n++ {
			k := byte(session.Preview)
			if rng.IntN(4) == 0 {
				k = session.Commit
			}
			r := session.Record{Kind: k, Seq: uint64(1 + rng.IntN(60)), Body: []byte{byte(n)}}
			p, _ := r.Encode()
			ok, e := a.Apply(r)
			yes, err := b.Install(p, r, k == session.Preview, false)
			if (e == nil) != (err == nil) || ok != yes || a.Snapshot() != b.Snapshot() {
				t.Fatalf("mismatch at trace %d sequence %d: %v", j, n, err)
			}
		}
	}
}
func TestTimerAndWire(t *testing.T) {
	start := session.TickNS()
	time.Sleep(2 * time.Millisecond)
	if session.TickNS() <= start {
		t.Fatal("counter stalled")
	}
	p, _ := (session.Record{Kind: session.Preview, Seq: 7, Body: []byte("xx")}).Encode()
	for _, b := range [][]byte{p[:0], p[:9], append(p, 0), make([]byte, 1024)} {
		if _, e := session.Transition(b, true, false, 0, 0); e == nil {
			t.Fatal("length gate")
		}
	}
	if _, e := session.Transition(p, false, false, 0, 0); e == nil {
		t.Fatal("lane mismatch")
	}
}
