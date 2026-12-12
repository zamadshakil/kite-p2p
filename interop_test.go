package kite

import (
	"context"
	"github.com/zamadshakil/kite-p2p/examples/tlswriter"
	"path/filepath"
	"testing"
	"time"
)

func TestIndependentTCPWriter(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if exportID(a) != nil || exportID(b) != nil {
		t.Fatal("identities")
	}
	server, peer, e := readIDs(a, b+".crt", certHash(t, b+".crt"))
	if e != nil {
		t.Fatal(e)
	}
	srv, e := listenAt("127.0.0.1:0", tlsProfile(server, peer, true, false), true, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer srv.close()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	completions := make(chan error, 1)
	rx := new(receiver)
	go func() {
		l, e := srv.accept(ctx)
		if e != nil {
			completions <- e
			return
		}
		defer l.close()
		e = consume(l, true, rx, nil)
		if e != nil && rx.snapshot().Confirmed < 2 {
			completions <- e
			return
		}
		completions <- nil
	}()
	if e = tlswriter.Push(ctx, srv.addr, b, a+".crt", "00", []byte("start"), []byte("end")); e == nil {
		t.Fatal("bad pin")
	}
	if e = tlswriter.Push(ctx, srv.addr, b, a+".crt", certHash(t, a+".crt"), []byte("start"), []byte("end")); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-completions:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	v := rx.snapshot()
	if v.Shown != 2 || v.Saved != "end" || v.Confirmed != 2 {
		t.Fatal(v)
	}
}
