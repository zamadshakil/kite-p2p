package lab

import (
	"bytes"
	"context"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"testing"
	"time"
)

func TestWireGuardUserspace(t *testing.T) {
	f, e := wgFixture()
	if e != nil {
		t.Fatal(e)
	}
	defer f.close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for _, d := range [][2]*session.Link{{f.a, f.b}, {f.b, f.a}} {
		data := []byte("authenticated userspace echo")
		if e := d[0].Tx(data, true); e != nil {
			t.Fatal(e)
		}
		p, e := d[1].Next(ctx)
		if e != nil || !bytes.Equal(data, p.Data) {
			t.Fatalf("delivery %v; packets %d,%d", e, f.ab.packets.Load(), f.ba.packets.Load())
		}
	}
	if f.ab.packets.Load() < 2 || f.ba.packets.Load() < 2 {
		t.Fatal("expected handshake plus data")
	}
	t.Log("WG outer datagrams", f.ab.packets.Load(), f.ba.packets.Load())
}
