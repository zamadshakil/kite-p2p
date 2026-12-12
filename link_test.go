package kite

import (
	"context"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"testing"
	"time"
)

func TestCrossTransport(t *testing.T) {
	a, e := session.MakeID(false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := session.MakeID(false)
	if e != nil {
		t.Fatal(e)
	}
	for _, tcp := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		s, e := session.ListenAt("127.0.0.1:0", session.TlsProfile(b, a.Leaf, true, false), tcp, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer s.Close()
		rx := new(session.Receiver)
		errCh := make(chan error, 1)
		go func() {
			l, err := s.Accept(ctx)
			if err != nil {
				errCh <- err
				return
			}
			defer l.Close()
			errCh <- session.Consume(l, tcp, rx, nil)
		}()
		l, e := session.Connect(ctx, s.Addr, session.TlsProfile(a, b.Leaf, false, false), tcp, nil)
		if e != nil {
			select {
			case err := <-errCh:
				t.Log(err)
			default:
			}
			t.Fatal(e)
		}
		t.Log(session.ReportTLS(l))
		for _, r := range []session.Record{{Kind: session.Preview, Seq: 1, Body: []byte("one")}, {Kind: session.Commit, Seq: 2, Body: []byte("two")}, {Kind: session.Preview, Seq: 3, Body: []byte("three")}, {Kind: session.Commit, Seq: 4, Body: []byte("four")}} {
			if e = l.Send(r, !tcp && r.Kind == session.Preview); e != nil {
				t.Fatal(e)
			}
			ack, e := session.ReadReceipt(l, ctx, tcp)
			if e != nil || ack.Seq != r.Seq || ack.Kind != r.Kind|session.Reply {
				t.Fatal(ack, e)
			}
		}
		if rx.Snapshot().Saved != "four" {
			t.Fatal(rx.Snapshot())
		}
		l.Close()
		select {
		case <-errCh:
		case <-ctx.Done():
			t.Fatal("peer cleanup timeout")
		}
	}
}
