package kite

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	quic "github.com/quic-go/quic-go"
	"github.com/zamadshakil/kite-p2p/recovery"
)

// A link is a single-writer, single-object connection. Both directions can
// use either lane. Only the writer opens the one bidirectional stream.
type packet struct {
	data []byte
	fast bool
	err  error
}
type link struct {
	in      chan packet
	stop    chan struct{}
	once    sync.Once
	tx      func([]byte, bool) error
	closeFn func()
	secure  tls.ConnectionState
	timer   recovery.Timer
}

func newLink() *link   { return &link{in: make(chan packet, 64), stop: make(chan struct{})} }
func (l *link) close() { l.once.Do(func() { close(l.stop); l.closeFn() }) }
func (l *link) emit(p packet) bool {
	select {
	case <-l.stop:
		return false
	case l.in <- p:
		return true
	}
}
func (l *link) send(r record, fast bool) error {
	b, e := r.encode()
	if e != nil {
		return e
	}
	return l.tx(b, fast)
}
func (l *link) next(ctx context.Context) (packet, error) {
	select {
	case <-l.stop:
		return packet{}, io.EOF
	case <-ctx.Done():
		return packet{}, ctx.Err()
	case p := <-l.in:
		return p, p.err
	}
}

type timedWriter interface {
	io.Writer
	SetWriteDeadline(time.Time) error
}

func writeAll(s timedWriter, b []byte) error {
	if e := s.SetWriteDeadline(time.Now().Add(3 * time.Second)); e != nil {
		return e
	}
	n, e := s.Write(b)
	if e == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return e
}
func (l *link) readStream(s io.Reader) {
	for {
		b, e := readFrame(s)
		if !l.emit(packet{b, false, e}) || e != nil {
			return
		}
	}
}

func qconfig() *quic.Config {
	return &quic.Config{Versions: []quic.Version{quic.Version1}, EnableDatagrams: true, Allow0RTT: false, MaxIncomingStreams: 1, MaxIncomingUniStreams: -1, HandshakeIdleTimeout: 5 * time.Second, MaxIdleTimeout: 60 * time.Second, MaxStreamReceiveWindow: 64 * 1024, MaxConnectionReceiveWindow: 128 * 1024}
}
func qlink(c *quic.Conn, client bool) (*link, error) {
	cs := c.ConnectionState()
	if !cs.SupportsDatagrams.Local || !cs.SupportsDatagrams.Remote {
		c.CloseWithError(1, "DATAGRAM required")
		return nil, errors.New("DATAGRAM required")
	}
	l := newLink()
	l.secure = cs.TLS
	ctx, cancel := context.WithCancel(context.Background())
	var stream atomic.Pointer[quic.Stream]
	l.closeFn = func() { cancel(); c.CloseWithError(0, "") }
	l.tx = func(b []byte, fast bool) error {
		if fast {
			return c.SendDatagram(b)
		}
		s := stream.Load()
		if s == nil {
			return errors.New("no incoming stream")
		}
		return writeAll(s, b)
	}
	if client {
		st, e := c.OpenStreamSync(ctx)
		if e != nil {
			l.close()
			return nil, e
		}
		stream.Store(st)
		go l.readStream(st)
	} else {
		go func() {
			st, e := c.AcceptStream(ctx)
			if e != nil {
				l.emit(packet{err: e})
				return
			}
			stream.Store(st)
			l.readStream(st)
		}()
	}
	go func() {
		for {
			b, e := c.ReceiveDatagram(ctx)
			if !l.emit(packet{b, true, e}) || e != nil {
				return
			}
		}
	}()
	return l, nil
}
func tcpLink(c *tls.Conn) *link {
	l := newLink()
	l.secure = c.ConnectionState()
	l.tx = func(b []byte, _ bool) error { return writeAll(c, b) }
	l.closeFn = func() { c.Close() }
	go l.readStream(c)
	return l
}

// A receipt means the receiver applied a record to volatile memory.
// It doesn't certify persistent storage or imply that a person saw it.
func consume(l *link, streamOnly bool, rx *receiver, seen func(record)) error {
	var copies merger
	for {
		p, e := l.next(context.Background())
		if e != nil {
			return e
		}
		r, e := decode(p.data)
		if e != nil || r.Kind&reply != 0 || p.fast != ((r.Kind == preview || r.Kind == mirror) && !streamOnly) {
			return malformed
		}
		ok, ack, e := copies.receive(rx, p.data, r, p.fast, streamOnly)
		if e != nil {
			return e
		}
		if ack {
			if ok && seen != nil {
				seen(r)
			}
			if e = l.send(record{Kind: r.Kind | reply, Seq: r.Seq}, p.fast); e != nil {
				return e
			}
		}
	}
}
func readReceipt(l *link, ctx context.Context, streamOnly bool) (record, error) {
	p, e := l.next(ctx)
	if e != nil {
		return record{}, e
	}
	r, e := decode(p.data)
	if e != nil || r.Kind&reply == 0 || (streamOnly && r.Kind == mirror|reply) || p.fast != ((r.Kind == preview|reply || r.Kind == mirror|reply) && !streamOnly) {
		return record{}, malformed
	}
	return r, nil
}

type endpoint struct {
	listener net.Listener
	q        *quic.Listener
	sock     net.PacketConn
	addr     string
}

func listenAt(addr string, cfg *tls.Config, tcp bool, sock net.PacketConn) (*endpoint, error) {
	if tcp {
		ln, e := tls.Listen("tcp", addr, cfg)
		if e != nil {
			return nil, e
		}
		return &endpoint{listener: ln, addr: ln.Addr().String()}, nil
	}
	var e error
	if sock == nil {
		sock, e = net.ListenPacket("udp", addr)
		if e != nil {
			return nil, e
		}
	}
	q, e := quic.Listen(sock, cfg, qconfig())
	if e != nil {
		sock.Close()
		return nil, e
	}
	return &endpoint{q: q, sock: sock, addr: q.Addr().String()}, nil
}
func (s *endpoint) close() {
	if s.q != nil {
		s.q.Close()
		s.sock.Close()
	} else {
		s.listener.Close()
	}
}
func (s *endpoint) accept(ctx context.Context) (*link, error) {
	if s.q != nil {
		q, e := s.q.Accept(ctx)
		if e != nil {
			return nil, e
		}
		return qlink(q, false)
	}
	done := context.AfterFunc(ctx, func() { s.listener.Close() })
	defer done()
	c, e := s.listener.Accept()
	if e != nil {
		return nil, e
	}
	secure := c.(*tls.Conn)
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if e = secure.HandshakeContext(hctx); e != nil {
		c.Close()
		return nil, e
	}
	return tcpLink(secure), nil
}
func connect(ctx context.Context, addr string, cfg *tls.Config, tcp bool, sock net.PacketConn) (*link, error) {
	if tcp {
		d := &tls.Dialer{Config: cfg}
		c, e := d.DialContext(ctx, "tcp", addr)
		if e != nil {
			return nil, e
		}
		return tcpLink(c.(*tls.Conn)), nil
	}
	var q *quic.Conn
	var e error
	if sock == nil {
		q, e = quic.DialAddr(ctx, addr, cfg, qconfig())
	} else {
		a, err := net.ResolveUDPAddr("udp", addr)
		if err != nil {
			return nil, err
		}
		q, e = quic.Dial(ctx, sock, a, cfg, qconfig())
	}
	if e != nil {
		return nil, e
	}
	return qlink(q, true)
}
func reportTLS(l *link) string {
	s := l.secure
	return fmt.Sprintf("%s / %s / %s / %s / %s", tls.VersionName(s.Version), s.CurveID, s.PeerCertificates[0].SignatureAlgorithm, tls.CipherSuiteName(s.CipherSuite), s.NegotiatedProtocol)
}
