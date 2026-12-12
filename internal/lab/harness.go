package lab

// Fixed, in-process benchmark fixtures. Every real socket in this file binds
// 127.0.0.1. The optional gate acts on ciphertext after the protocol stack.
import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

var loop = netip.MustParseAddr("127.0.0.1")

// Single ordered, bounded queue per direction for the optional delay condition.
type delayed struct {
	due    time.Time
	packet []byte
	send   func([]byte) error
}
type delayLine struct {
	q      chan delayed
	done   chan struct{}
	failed atomic.Bool
	lag    time.Duration
}

func (g *gate) shape(d time.Duration) {
	if d == 0 {
		return
	}
	line := &delayLine{make(chan delayed, 128), make(chan struct{}), atomic.Bool{}, d}
	go func() {
		for {
			select {
			case <-line.done:
				return
			case a := <-line.q:
				time.Sleep(time.Until(a.due))
				select {
				case <-line.done:
					return
				default:
				}
				if a.send(a.packet) != nil {
					line.failed.Store(true)
				}
			}
		}
	}()
	g.line.Store(line)
}
func (g *gate) later(p []byte, send func([]byte) error) bool {
	line := g.line.Load()
	if line == nil {
		return false
	}
	select {
	case line.q <- delayed{time.Now().Add(line.lag), append([]byte(nil), p...), send}:
	default:
		line.failed.Store(true)
	}
	return true
}
func (g *gate) finish() {
	if l := g.line.Swap(nil); l != nil {
		close(l.done)
	}
}
func (g *gate) check() bool { return g.line.Load() == nil || !g.line.Load().failed.Load() }

type gate struct {
	closing                 atomic.Bool
	line                    atomic.Pointer[delayLine]
	until                   atomic.Int64
	dropped, packets, bytes atomic.Int64
}

func (g *gate) lose(n int) bool {
	if session.TickNS() < g.until.Load() {
		g.dropped.Add(1)
		return true
	}
	g.packets.Add(1)
	g.bytes.Add(int64(n))
	return false
}
func (g *gate) blackOut(t time.Duration) { g.until.Store(session.TickNS() + t.Nanoseconds()) }

type measuredUDP struct {
	net.PacketConn
	*gate
}

func (s measuredUDP) WriteTo(p []byte, a net.Addr) (int, error) {
	if !a.(*net.UDPAddr).IP.IsLoopback() {
		return 0, errors.New("only loopback")
	}
	if s.closing.Load() || s.lose(len(p)) {
		return len(p), nil
	}
	if s.later(p, func(p []byte) error { _, err := s.PacketConn.WriteTo(p, a); return err }) {
		return len(p), nil
	}
	return s.PacketConn.WriteTo(p, a)
}
func (s measuredUDP) SetReadBuffer(n int) error { return s.PacketConn.(*net.UDPConn).SetReadBuffer(n) }
func (s measuredUDP) SetWriteBuffer(n int) error {
	return s.PacketConn.(*net.UDPConn).SetWriteBuffer(n)
}
func socket(g *gate) (net.PacketConn, error) {
	s, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	return measuredUDP{s, g}, nil
}

// Deliberately small AF_INET Bind for wireguard-go, with no system tunnel,
// port exposure, routing table changes or offload. Wrap the same loss gate.
type localBind struct {
	socket *net.UDPConn
	gate   *gate
	port   uint16
}

func (b *localBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)})
	if e != nil {
		return nil, 0, e
	}
	b.socket = c
	b.port = c.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	read := func(pkts [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		n, a, e := c.ReadFromUDPAddrPort(pkts[0])
		if e != nil {
			return 0, e
		}
		sizes[0] = n
		eps[0] = &conn.StdNetEndpoint{AddrPort: a}
		return 1, nil
	}
	return []conn.ReceiveFunc{read}, b.port, nil
}
func (b *localBind) Close() error {
	if b.socket != nil {
		e := b.socket.Close()
		b.socket = nil
		return e
	}
	return nil
}
func (b *localBind) SetMark(uint32) error { return nil }
func (b *localBind) BatchSize() int       { return 1 }
func (b *localBind) ParseEndpoint(a string) (conn.Endpoint, error) {
	x, e := netip.ParseAddrPort(a)
	if e != nil || x.Addr() != loop {
		return nil, errors.New("loopback only")
	}
	return &conn.StdNetEndpoint{AddrPort: x}, nil
}
func (b *localBind) Send(pkts [][]byte, ep conn.Endpoint) error {
	dest := ep.(*conn.StdNetEndpoint).AddrPort
	if dest.Addr() != loop {
		return errors.New("loopback only")
	}
	for _, p := range pkts {
		if b.gate.lose(len(p)) {
			continue
		}
		c := b.socket
		if b.gate.later(p, func(p []byte) error { _, err := c.WriteToUDPAddrPort(p, dest); return err }) {
			continue
		}
		if _, e := b.socket.WriteToUDPAddrPort(p, dest); e != nil {
			return e
		}
	}
	return nil
}

type fixture struct {
	a, b    *session.Link
	ab, ba  gate
	start   int64
	quiesce func()
	release func()
}

func (f *fixture) close() {
	if f.quiesce != nil {
		f.quiesce()
	}
	f.a.Close()
	f.b.Close()
	f.release()
}
func wgFixture() (*fixture, error) {
	f := &fixture{}
	var dev [2]*device.Device
	var binds [2]*localBind
	var network [2]*netstack.Net
	var keys [2]*ecdh.PrivateKey
	var udp [2]net.Conn
	inner := [2]netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:9000"), netip.MustParseAddrPort("192.0.2.2:9000")}
	ok := false
	f.release = func() {
		for _, d := range dev {
			if d != nil {
				d.Close()
			}
		}
	}
	defer func() {
		if !ok {
			for _, s := range udp {
				if s != nil {
					s.Close()
				}
			}
			f.release()
		}
	}()
	for i := range dev {
		key, e := ecdh.X25519().GenerateKey(rand.Reader)
		if e != nil {
			return nil, e
		}
		keys[i] = key
		tun, n, e := netstack.CreateNetTUN([]netip.Addr{inner[i].Addr()}, nil, 1400)
		if e != nil {
			return nil, e
		}
		network[i] = n
		binds[i] = &localBind{gate: []*gate{&f.ab, &f.ba}[i]}
		d := device.NewDevice(tun, binds[i], device.NewLogger(device.LogLevelSilent, ""))
		dev[i] = d
		if e = d.IpcSet(fmt.Sprintf("private_key=%x\n", key.Bytes())); e != nil {
			return nil, e
		}
		if e = d.Up(); e != nil {
			return nil, e
		}
	}
	for i, d := range dev {
		other := 1 - i
		cfg := fmt.Sprintf("public_key=%x\nallowed_ip=%s/32\nendpoint=127.0.0.1:%d\n", keys[other].PublicKey().Bytes(), inner[other].Addr(), binds[other].port)
		if e := d.IpcSet(cfg); e != nil {
			return nil, e
		}
		c, e := network[i].DialUDPAddrPort(inner[i], inner[other])
		if e != nil {
			return nil, e
		}
		udp[i] = c
	}
	f.a = wgLink(udp[0])
	f.b = wgLink(udp[1])
	ok = true
	f.start = session.TickNS() // WG handshake starts on first payload.
	return f, nil
}
func wgLink(c net.Conn) *session.Link {
	l := session.NewLink()
	l.Tx = func(p []byte, _ bool) error { return session.WriteAll(c, p) }
	l.CloseFn = func() { c.Close() }
	go func() {
		for {
			b := make([]byte, 1024)
			n, e := c.Read(b)
			if !l.Emit(session.Packet{Data: b[:n], Fast: true, Err: e}) || e != nil {
				return
			}
		}
	}()
	return l
}

func tlsFixture(a, b session.Identity, tcp, classic bool) (*fixture, error) {
	return configuredFixture(session.TlsProfile(a, b.Leaf, false, classic), session.TlsProfile(b, a.Leaf, true, classic), tcp)
}
func configuredFixture(cfg, srvCfg *tls.Config, tcp bool) (*fixture, error) {
	f := &fixture{}
	var clientSock, serverSock net.PacketConn
	var e error
	if !tcp {
		serverSock, e = socket(&f.ba)
		if e != nil {
			return nil, e
		}
		clientSock, e = socket(&f.ab)
		if e != nil {
			serverSock.Close()
			return nil, e
		}
	}
	srv, e := session.ListenAt("127.0.0.1:0", srvCfg, tcp, serverSock)
	if e != nil {
		if clientSock != nil {
			clientSock.Close()
		}
		return nil, e
	}
	f.release = func() {
		srv.Close()
		if clientSock != nil {
			clientSock.Close()
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	accepted := make(chan error, 1)
	go func() { var err error; f.b, err = srv.Accept(ctx); accepted <- err }()
	f.start = session.TickNS()
	f.a, e = session.Connect(ctx, srv.Addr, cfg, tcp, clientSock)
	if e != nil {
		cancel()
		f.release()
		<-accepted
		if f.b != nil {
			f.b.Close()
		}
		return nil, e
	}
	if err := <-accepted; err != nil {
		f.a.Close()
		f.release()
		return nil, err
	}
	return f, nil
}
