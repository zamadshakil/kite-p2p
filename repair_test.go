package kite

import (
	"context"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	var m merger
	var rx receiver
	check := func(k byte, n uint64, p string, ok, ack, bad bool) {
		t.Helper()
		r := record{k, n, []byte(p)}
		b, _ := r.encode()
		a, c, e := m.receive(&rx, b, r, k != commit, false)
		if a != ok || c != ack || (e != nil) != bad {
			t.Fatalf("%d at %d %v %v %v", k, n, a, c, e)
		}
	}
	check(mirror, 1, "A", true, true, false)
	check(preview, 3, "C", true, true, false)
	check(mirror, 2, "B", true, true, false)
	check(commit, 1, "A", false, false, false)
	check(commit, 2, "B", false, true, false)
	check(mirror, 2, "B", false, true, false)
	check(mirror, 2, "changed", false, false, true)
	if s := rx.snapshot(); s.Shown != 3 || s.Confirmed != 2 || s.Value != "C" {
		t.Fatal(s)
	}
	check(commit, 4, "D", true, true, false)
	check(mirror, 4, "D", false, true, false)
	check(commit, 4, "D", false, false, true)
}
func TestRecoveryReceipt(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	f, e := r.pair(kite)
	if e != nil {
		t.Fatal(e)
	}
	defer f.close()
	rx := new(receiver)
	go consume(f.b, false, rx, nil)
	for i := uint64(1); i <= 4; i++ {
		if i == 2 {
			f.ab.blackOut(24 * time.Millisecond)
		}
		if i == 3 {
			f.ab.blackOut(75 * time.Millisecond)
		}
		if i == 4 {
			f.ba.blackOut(15 * time.Millisecond)
		}
		a, _, e := exchange(f.a, record{commit, i, []byte("position")}, false, 2*time.Second)
		if e != nil || a.Seq != i || rx.snapshot().Confirmed != i {
			t.Fatal(a, e, rx.snapshot())
		}
	}
}
func TestRepairLane(t *testing.T) {
	l := newLink()
	b, _ := record{mirror | reply, 8, nil}.encode()
	l.in <- packet{data: b, fast: true}
	if _, e := readReceipt(l, context.Background(), true); e == nil {
		t.Fatal("mirror over tcp")
	}
	if repairAfter(0) != 100*time.Millisecond || repairAfter(5*time.Millisecond) != 16*time.Millisecond || repairAfter(80*time.Millisecond) != 100*time.Millisecond {
		t.Fatal("timer")
	}
}
