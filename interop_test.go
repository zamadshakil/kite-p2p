package kite

import (
	"context"
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"github.com/zamadshakil/kite-p2p/examples/tlswriter"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIndependentTCPWriter(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if session.ExportID(a) != nil || session.ExportID(b) != nil {
		t.Fatal("identities")
	}
	server, peer, e := session.ReadIDs(a, b+".crt", certHash(t, b+".crt"))
	if e != nil {
		t.Fatal(e)
	}
	srv, e := session.ListenAt("127.0.0.1:0", session.TlsProfile(server, peer, true, false), true, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	completions := make(chan error, 1)
	rx := new(session.Receiver)
	go func() {
		l, e := srv.Accept(ctx)
		if e != nil {
			completions <- e
			return
		}
		defer l.Close()
		e = session.Consume(l, true, rx, nil)
		if e != nil && rx.Snapshot().Confirmed < 2 {
			completions <- e
			return
		}
		completions <- nil
	}()
	if e = tlswriter.Push(ctx, srv.Addr, b, a+".crt", "00", []byte("start"), []byte("end")); e == nil {
		t.Fatal("bad pin")
	}
	if e = tlswriter.Push(ctx, srv.Addr, b, a+".crt", certHash(t, a+".crt"), []byte("start"), []byte("end")); e != nil {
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
	v := rx.Snapshot()
	if v.Shown != 2 || v.Saved != "end" || v.Confirmed != 2 {
		t.Fatal(v)
	}
}

func TestIssuedIdentity(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if session.ExportID(a) != nil || session.ExportID(b) != nil {
		t.Fatal("export")
	}
	if session.ExportID(a) == nil {
		t.Fatal("identity overwrite")
	}
	if _, _, e := session.ReadIDs(a, b+".crt", "00"); e == nil {
		t.Fatal("pin")
	}
	if _, _, e := session.ReadIDs(a, b+".crt", certHash(t, b+".crt")); e != nil {
		t.Fatal(e)
	}
	if _, _, e := session.ReadIDs(a, a+".crt", certHash(t, a+".crt")); e == nil {
		t.Fatal("self as peer")
	}
}
func certHash(t *testing.T, name string) string {
	raw, e := os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatal("PEM")
	}
	return fmt.Sprintf("%x", sha256.Sum256(block.Bytes))
}
