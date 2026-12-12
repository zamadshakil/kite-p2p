package main

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestDifferential(t *testing.T) {
	rng := rand.New(rand.NewPCG(99, 1))
	for j := 0; j < 128; j++ {
		var a, b receiver
		for n := 0; n < 80; n++ {
			k := byte(preview)
			if rng.IntN(4) == 0 {
				k = commit
			}
			r := record{k, uint64(1 + rng.IntN(60)), []byte{byte(n)}}
			p, _ := r.encode()
			ok, e := a.apply(r)
			yes, err := b.install(p, r, k == preview, false)
			if (e == nil) != (err == nil) || ok != yes || a.snapshot() != b.snapshot() {
				t.Fatalf("mismatch at trace %d sequence %d: %v", j, n, err)
			}
		}
	}
}
func TestTimerAndWire(t *testing.T) {
	start := tickNS()
	time.Sleep(2 * time.Millisecond)
	if tickNS() <= start {
		t.Fatal("counter stalled")
	}
	p, _ := (record{preview, 7, []byte("xx")}).encode()
	for _, b := range [][]byte{p[:0], p[:9], append(p, 0), make([]byte, 1024)} {
		if _, e := transition(b, true, false, 0, 0); e == nil {
			t.Fatal("length gate")
		}
	}
	if _, e := transition(p, false, false, 0, 0); e == nil {
		t.Fatal("lane mismatch")
	}
}
