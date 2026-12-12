package kite

import (
	"context"
	"net/netip"
	"testing"
	"time"
)

func TestPeerAPI(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.pq[0], r.pq[1]
	for _, mode := range []Mode{QUIC, TCP, Reconnect} {
		client, server := paired(a, b.Leaf, mode), paired(b, a.Leaf, mode)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		s, e := server.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
		if e != nil {
			t.Fatal(e)
		}
		defer s.Close()
		for i := 0; i < 2; i++ {
			done := make(chan error, 1)
			snapshots := make(chan Snapshot, 2)
			go func() {
				rd, e := s.Accept(ctx)
				if e == nil {
					e = rd.Receive(ctx, func(s Snapshot) { snapshots <- s })
				}
				done <- e
			}()
			w, e := client.Dial(ctx, s.Addr())
			if e != nil {
				t.Fatal(e)
			}
			if w.Resumed() != (i > 0 && mode == Reconnect) {
				t.Fatal("unexpected resumption")
			}
			if _, e = w.Commit(ctx, nil); e == nil {
				t.Fatal("empty record")
			}
			if _, e = w.Preview(ctx, []byte("moving")); e != nil {
				t.Fatal(e)
			}
			if ack, e := w.Commit(ctx, []byte("placed")); e != nil || ack.Revision != 2 {
				t.Fatal(ack, e)
			}
			w.Close()
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if (<-snapshots).Value != "moving" || (<-snapshots).Saved != "placed" {
				t.Fatal("wrong snapshots")
			}
		}
	}
}
