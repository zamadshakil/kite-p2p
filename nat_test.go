package kite

import (
	"context"
	"crypto/rand"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/pion/turn/v5"
)

// A complete in-process topology. Neither client has a host socket. Both
// edges use address-and-port-dependent mapping and filtering. The only
// service is a test TURN relay on the parent virtual network.
func TestTwoVirtualNATs(t *testing.T) {
	log := logging.NewDefaultLoggerFactory()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	wan, e := vnet.NewRouter(&vnet.RouterConfig{CIDR: "192.0.2.0/24", LoggerFactory: log})
	must(e)
	host := func(ip string, router *vnet.Router) *vnet.Net {
		n, e := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{ip}})
		must(e)
		must(router.AddNet(n))
		return n
	}
	const relayIP = "192.0.2.10"
	relay := host(relayIP, wan)
	base := Route{Allowed: netip.MustParseAddr(relayIP), TURN: netip.MustParseAddrPort(relayIP + ":3478"), Username: "test", Password: rand.Text()}
	edge := func(pub, lan, addr string) Route {
		subnet, e := vnet.NewRouter(&vnet.RouterConfig{StaticIPs: []string{pub}, CIDR: lan, LoggerFactory: log, NATType: &vnet.NATType{MappingBehavior: vnet.EndpointAddrPortDependent, FilteringBehavior: vnet.EndpointAddrPortDependent}})
		must(e)
		route := base
		route.Local = netip.MustParseAddr(addr)
		route.network = host(addr, subnet)
		must(wan.AddRouter(subnet))
		return route
	}
	left, right := edge("192.0.2.8", "10.80.1.0/24", "10.80.1.2"), edge("192.0.2.9", "10.80.2.0/24", "10.80.2.2")
	must(wan.Start())
	defer wan.Stop()
	sock, e := relay.ListenPacket("udp4", base.TURN.String())
	must(e)
	server, e := turn.NewServer(turn.ServerConfig{Realm: "kite.invalid", LoggerFactory: log,
		AuthHandler: func(a *turn.RequestAttributes) (string, []byte, bool) {
			return a.Username, turn.GenerateAuthKey(a.Username, a.Realm, base.Password), a.Username == base.Username
		}, PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: sock, RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{RelayAddress: net.ParseIP(relayIP), Address: "0.0.0.0", Net: relay}}}})
	must(e)
	defer server.Close()
	r, e := newRunner()
	must(e)
	a, b := r.pq[0], r.pq[1]
	writer, reader := paired(a, b.leaf, QUIC), paired(b, a.leaf, QUIC)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pending, offer, e := writer.Offer(ctx, left)
	must(e)
	defer pending.Close()
	response := make(chan []byte, 1)
	done := make(chan error, 1)
	saved := make(chan Snapshot, 1)
	go func() {
		rd, e := reader.Answer(ctx, right, offer, func(b []byte) error { response <- b; return nil })
		if e == nil {
			e = rd.Receive(ctx, func(s Snapshot) { saved <- s })
		}
		done <- e
	}()
	select {
	case answer := <-response:
		w, e := pending.Dial(ctx, answer)
		must(e)
		defer w.Close()
		ack, e := w.Commit(ctx, make([]byte, 900))
		must(e)
		if ack.Revision != 1 {
			t.Fatal(ack)
		}
		select {
		case s := <-saved:
			if len(s.Saved) != 900 {
				t.Fatal("truncated")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		w.Close()
		cancel()
		<-done
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
