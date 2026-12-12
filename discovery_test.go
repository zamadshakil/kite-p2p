package kite

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/pion/turn/v5"
)

func localRelay(t *testing.T) Route {
	t.Helper()
	sock, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	r := Route{Local: loop, Allowed: loop, TURN: sock.LocalAddr().(*net.UDPAddr).AddrPort(), Username: "kite-test", Password: rand.Text()}
	const realm = "kite.invalid"
	srv, e := turn.NewServer(turn.ServerConfig{Realm: realm, AuthHandler: func(a *turn.RequestAttributes) (string, []byte, bool) {
		if a.Username != r.Username {
			return "", nil, false
		}
		return a.Username, turn.GenerateAuthKey(r.Username, realm, r.Password), true
	}, PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: sock, RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{RelayAddress: net.IPv4(127, 0, 0, 1), Address: "127.0.0.1"}}}})
	if e != nil {
		sock.Close()
		t.Fatal(e)
	}
	t.Cleanup(func() { srv.Close() })
	return r
}
func TestDiscovery(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.pq[0], r.pq[1]
	alice, bob := paired(a, b.Leaf, QUIC), paired(b, a.Leaf, QUIC)
	for _, relay := range []bool{false, true} {
		name := "direct"
		if relay {
			name = "relay"
		}
		t.Run(name, func(t *testing.T) {
			route := Route{Local: loop, Allowed: loop}
			if relay {
				route = localRelay(t)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			pending, offer, e := alice.Offer(ctx, route)
			if e != nil {
				t.Fatal(e)
			}
			defer pending.Close()
			corrupt := append([]byte{}, offer...)
			corrupt[0] ^= 1
			for _, bad := range [][]byte{nil, corrupt, make([]byte, signalSize+1)} {
				if _, _, e = bob.verify(bad, "", route); e == nil {
					t.Fatal("tampered signal accepted")
				}
			}
			wrong := route
			wrong.Allowed = netip.MustParseAddr("127.0.0.2")
			if _, _, e = bob.verify(offer, "", wrong); e == nil {
				t.Fatal("wrong candidate accepted")
			}
			i, _, e := bob.verify(offer, "", route)
			if e != nil {
				t.Fatal(e)
			}
			i.Expires = time.Now().Add(-time.Second).Unix()
			content, _ := json.Marshal(i)
			sig, _ := a.Pair.PrivateKey.(*mldsa.PrivateKey).Sign(rand.Reader, content, domain)
			if _, _, e = bob.verify(append(sig, content...), "", route); e == nil {
				t.Fatal("expired offer")
			}
			for _, seconds := range []int{140, 160} {
				i.Expires = time.Now().Unix() + int64(seconds)
				content, _ = json.Marshal(i)
				sig, _ = a.Pair.PrivateKey.(*mldsa.PrivateKey).Sign(rand.Reader, content, domain)
				if _, _, err := bob.verify(append(sig, content...), "", route); (err == nil) != (seconds == 140) {
					t.Fatal("wrong skew policy", seconds, err)
				}
			}
			answer := make(chan []byte, 1)
			done := make(chan error, 1)
			saved := make(chan string, 1)
			go func() {
				rd, e := bob.Answer(ctx, route, offer, func(b []byte) error { answer <- b; return nil })
				if e == nil {
					e = rd.Receive(ctx, func(s Snapshot) { saved <- s.Saved })
				}
				done <- e
			}()
			var response []byte
			select {
			case response = <-answer:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if _, _, e = alice.verify(response, "different", route); e == nil {
				t.Fatal("unbound response")
			}
			if _, err := pending.Dial(ctx, corrupt); err == nil {
				t.Fatal("unrelated answer")
			}
			w, e := pending.Dial(ctx, response)
			if e != nil {
				t.Fatal(e)
			}
			defer w.Close()
			if _, e = w.Commit(ctx, []byte("private channel")); e != nil {
				t.Fatal(e)
			}
			select {
			case s := <-saved:
				if s != "private channel" {
					t.Fatal(s)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if _, e = pending.Dial(ctx, response); e == nil {
				t.Fatal("reused pending offer")
			}
			if _, e = bob.Answer(ctx, route, offer, func([]byte) error { t.Fatal("sent replay"); return nil }); e == nil {
				t.Fatal("replayed offer")
			}
			w.Close()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				cancel()
				<-done
			}
		})
	}
}
