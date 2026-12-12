package lab

import (
	"context"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	var m session.Merger
	var rx session.Receiver
	check := func(k byte, n uint64, p string, ok, ack, bad bool) {
		t.Helper()
		r := session.Record{Kind: k, Seq: n, Body: []byte(p)}
		b, _ := r.Encode()
		a, c, e := m.Receive(&rx, b, r, k != session.Commit, false)
		if a != ok || c != ack || (e != nil) != bad {
			t.Fatalf("%d at %d %v %v %v", k, n, a, c, e)
		}
	}
	check(session.Mirror, 1, "A", true, true, false)
	check(session.Preview, 3, "C", true, true, false)
	check(session.Mirror, 2, "B", true, true, false)
	check(session.Commit, 1, "A", false, false, false)
	check(session.Commit, 2, "B", false, true, false)
	check(session.Mirror, 2, "B", false, true, false)
	check(session.Mirror, 2, "changed", false, false, true)
	if s := rx.Snapshot(); s.Shown != 3 || s.Confirmed != 2 || s.Value != "C" {
		t.Fatal(s)
	}
	check(session.Commit, 4, "D", true, true, false)
	check(session.Mirror, 4, "D", false, true, false)
	check(session.Commit, 4, "D", false, false, true)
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
	rx := new(session.Receiver)
	go session.Consume(f.b, false, rx, nil)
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
		a, _, e := session.Exchange(f.a, session.Record{Kind: session.Commit, Seq: i, Body: []byte("position")}, false, 2*time.Second)
		if e != nil || a.Seq != i || rx.Snapshot().Confirmed != i {
			t.Fatal(a, e, rx.Snapshot())
		}
	}
}
func TestRepairLane(t *testing.T) {
	l := session.NewLink()
	b, _ := session.Record{Kind: session.Mirror | session.Reply, Seq: 8, Body: nil}.Encode()
	l.In <- session.Packet{Data: b, Fast: true}
	if _, e := session.ReadReceipt(l, context.Background(), true); e == nil {
		t.Fatal("mirror over tcp")
	}
	if session.RepairAfter(0) != 100*time.Millisecond || session.RepairAfter(5*time.Millisecond) != 16*time.Millisecond || session.RepairAfter(80*time.Millisecond) != 100*time.Millisecond {
		t.Fatal("timer")
	}
}
