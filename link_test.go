package kite

import (
	"context"
	"testing"
	"time"
)

func TestCrossTransport(t *testing.T) {
	a, e := makeID(false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := makeID(false)
	if e != nil {
		t.Fatal(e)
	}
	for _, tcp := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		s, e := listenAt("127.0.0.1:0", tlsProfile(b, a.leaf, true, false), tcp, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer s.close()
		rx := new(receiver)
		errCh := make(chan error, 1)
		go func() {
			l, err := s.accept(ctx)
			if err != nil {
				errCh <- err
				return
			}
			defer l.close()
			errCh <- consume(l, tcp, rx, nil)
		}()
		l, e := connect(ctx, s.addr, tlsProfile(a, b.leaf, false, false), tcp, nil)
		if e != nil {
			select {
			case err := <-errCh:
				t.Log(err)
			default:
			}
			t.Fatal(e)
		}
		t.Log(reportTLS(l))
		for _, r := range []record{{preview, 1, []byte("one")}, {commit, 2, []byte("two")}, {preview, 3, []byte("three")}, {commit, 4, []byte("four")}} {
			if e = l.send(r, !tcp && r.Kind == preview); e != nil {
				t.Fatal(e)
			}
			ack, e := readReceipt(l, ctx, tcp)
			if e != nil || ack.Seq != r.Seq || ack.Kind != r.Kind|reply {
				t.Fatal(ack, e)
			}
		}
		if rx.snapshot().Saved != "four" {
			t.Fatal(rx.snapshot())
		}
		l.close()
		select {
		case <-errCh:
		case <-ctx.Done():
			t.Fatal("peer cleanup timeout")
		}
	}
}
