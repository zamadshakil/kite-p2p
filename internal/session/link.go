package session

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
type Packet struct {
	Data []byte
	Fast bool
	Err  error
}
type Link struct {
	In      chan Packet
	Stop    chan struct{}
	once    sync.Once
	Tx      func([]byte, bool) error
	TxCtx   func(context.Context, []byte, bool) error
	AbortFn func(uint64)
	dgBusy  atomic.Bool
	CloseFn func()
	Secure  tls.ConnectionState
	Timer   recovery.Timer
}

func NewLink() *Link   { return &Link{In: make(chan Packet, 64), Stop: make(chan struct{})} }
func (l *Link) Close() { l.once.Do(func() { close(l.Stop); l.CloseFn() }) }
func (l *Link) Abort() { l.abortWith(1) }
func (l *Link) abortWith(code uint64) {
	l.once.Do(func() {
		close(l.Stop)
		if l.AbortFn != nil {
			l.AbortFn(code)
		} else if l.CloseFn != nil {
			l.CloseFn()
		}
	})
}
func (l *Link) SendContext(ctx context.Context, r Record, fast bool) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	b, e := r.Encode()
	if e != nil {
		return e
	}
	if l.TxCtx != nil {
		return l.TxCtx(ctx, b, fast)
	}
	return l.Tx(b, fast)
}
func (l *Link) Emit(p Packet) bool {
	select {
	case <-l.Stop:
		return false
	case l.In <- p:
		return true
	}
}
func (l *Link) Send(r Record, fast bool) error {
	b, e := r.Encode()
	if e != nil {
		return e
	}
	return l.Tx(b, fast)
}
func (l *Link) Next(ctx context.Context) (Packet, error) {
	select {
	case <-l.Stop:
		return Packet{}, io.EOF
	case <-ctx.Done():
		// Prefer receipts already queued when the timer fires.
		select {
		case p := <-l.In:
			return p, p.Err
		default:
			return Packet{}, ctx.Err()
		}
	case p := <-l.In:
		return p, p.Err
	}
}

type timedWriter interface {
	io.Writer
	SetWriteDeadline(time.Time) error
}

func WriteAll(s timedWriter, b []byte) error {
	return WriteContext(context.Background(), s, b)
}
func WriteContext(ctx context.Context, s timedWriter, b []byte) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	deadline := time.Now().Add(3 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	if e := s.SetWriteDeadline(deadline); e != nil {
		return e
	}
	fired := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { s.SetWriteDeadline(time.Now()); close(fired) })
	n, e := s.Write(b)
	if !stop() {
		<-fired
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e != nil && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	if e == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return e
}
func (l *Link) readStream(s io.Reader) {
	for {
		if tc, ok := s.(*tls.Conn); ok {
			if e := tc.SetReadDeadline(time.Now().Add(time.Minute)); e != nil {
				l.Emit(Packet{Err: e})
				return
			}
		}
		b, e := ReadFrame(s)
		if !l.Emit(Packet{b, false, e}) || e != nil {
			return
		}
	}
}

func qconfig() *quic.Config {
	return &quic.Config{Versions: []quic.Version{quic.Version1}, EnableDatagrams: true, Allow0RTT: false, MaxIncomingStreams: 1, MaxIncomingUniStreams: -1, HandshakeIdleTimeout: 5 * time.Second, MaxIdleTimeout: 60 * time.Second, MaxStreamReceiveWindow: 64 * 1024, MaxConnectionReceiveWindow: 128 * 1024}
}
func qlink(c *quic.Conn, client bool) (*Link, error) {
	cs := c.ConnectionState()
	if !cs.SupportsDatagrams.Local || !cs.SupportsDatagrams.Remote {
		c.CloseWithError(1, "DATAGRAM required")
		return nil, errors.New("DATAGRAM required")
	}
	l := NewLink()
	l.Secure = cs.TLS
	ctx, cancel := context.WithCancel(context.Background())
	var stream atomic.Pointer[quic.Stream]
	l.CloseFn = func() { cancel(); c.CloseWithError(0, "") }
	l.AbortFn = func(code uint64) { cancel(); c.CloseWithError(quic.ApplicationErrorCode(code), "session error") }
	sendDgram := func(b []byte) error {
		err := c.SendDatagram(b)
		var over *quic.DatagramTooLargeError
		if errors.As(err, &over) {
			return fmt.Errorf("%w: %w", ErrDatagramUnavailable, err)
		}
		return err
	}
	l.Tx = func(b []byte, fast bool) error {
		if fast {
			return sendDgram(b)
		}
		return l.TxCtx(context.Background(), b, false)
	}
	l.TxCtx = func(op context.Context, b []byte, fast bool) error {
		if fast {
			// quic-go may block on its bounded queue. Only one such send may be outstanding.
			if !l.dgBusy.CompareAndSwap(false, true) {
				return ErrDatagramUnavailable
			}
			done := make(chan error, 1)
			go func() { err := sendDgram(b); l.dgBusy.Store(false); done <- err }()
			select {
			case err := <-done:
				return err
			case <-op.Done():
				return op.Err()
			}
		}
		s := stream.Load()
		if s == nil {
			return errors.New("no incoming stream")
		}
		return WriteContext(op, s, b)
	}
	if client {
		st, e := c.OpenStreamSync(ctx)
		if e != nil {
			l.Close()
			return nil, e
		}
		stream.Store(st)
		go l.readStream(st)
	} else {
		go func() {
			st, e := c.AcceptStream(ctx)
			if e != nil {
				l.Emit(Packet{Err: e})
				return
			}
			if st.StreamID() != 0 {
				l.Abort()
				return
			}
			stream.Store(st)
			l.readStream(st)
		}()
	}
	go func() {
		for {
			b, e := c.ReceiveDatagram(ctx)
			if CleanExit(e) {
				return
			} // stream reader classifies partial frames
			if !l.Emit(Packet{b, true, e}) || e != nil {
				return
			}
		}
	}()
	return l, nil
}
func tcpLink(c *tls.Conn) *Link {
	l := NewLink()
	l.Secure = c.ConnectionState()
	l.Tx = func(b []byte, _ bool) error { return WriteAll(c, b) }
	l.TxCtx = func(ctx context.Context, b []byte, _ bool) error {
		e := WriteContext(ctx, c, b)
		// TCP may have accepted a prefix. The next frame cannot safely follow it.
		if e != nil {
			l.Abort()
		}
		return e
	}
	l.CloseFn = func() { c.SetWriteDeadline(time.Now().Add(100 * time.Millisecond)); c.Close() }
	l.AbortFn = func(uint64) { c.NetConn().Close() }
	go l.readStream(c)
	return l
}

// A receipt means the receiver applied a record to volatile memory.
// It doesn't certify persistent storage or imply that a person saw it.
func Consume(l *Link, streamOnly bool, rx *Receiver, seen func(Record)) error {
	return ConsumeContext(context.Background(), l, streamOnly, rx, seen)
}

func ConsumeContext(ctx context.Context, l *Link, streamOnly bool, rx *Receiver, seen func(Record)) (result error) {
	defer func() {
		if errors.Is(result, ErrRejected) {
			l.abortWith(3)
		} else if errors.Is(result, ErrInvalidRecord) || errors.Is(result, io.ErrUnexpectedEOF) {
			l.abortWith(2)
		} else if result != nil && result != io.EOF && !CleanExit(result) {
			l.Abort()
		} else {
			l.Close()
		}
	}()
	var copies Merger
	for {
		p, e := l.Next(ctx)
		if e != nil {
			return e
		}
		r, e := Decode(p.Data)
		if e != nil || r.Kind&Reply != 0 || p.Fast != ((r.Kind == Preview || r.Kind == Mirror) && !streamOnly) {
			return Malformed
		}
		ok, ack, e := copies.receive(ctx, rx, p.Data, r, p.Fast, streamOnly)
		if e != nil {
			return e
		}
		if ack {
			if ok && seen != nil {
				seen(r)
			}
			if e = l.Send(Record{Kind: r.Kind | Reply, Seq: r.Seq}, p.Fast); e != nil {
				if p.Fast && errors.Is(e, ErrDatagramUnavailable) {
					continue
				}
				return e
			}
		}
	}
}
func ReadReceipt(l *Link, ctx context.Context, streamOnly bool) (Record, error) {
	p, e := l.Next(ctx)
	if e != nil {
		return Record{}, e
	}
	r, e := Decode(p.Data)
	if e != nil || r.Kind&Reply == 0 || (streamOnly && r.Kind == Mirror|Reply) || p.Fast != ((r.Kind == Preview|Reply || r.Kind == Mirror|Reply) && !streamOnly) {
		return Record{}, Malformed
	}
	return r, nil
}

type Endpoint struct {
	listener net.Listener
	ready    chan *Link
	shutdown chan struct{}
	tcpOnce  sync.Once
	tcpStop  context.CancelFunc
	q        *quic.Listener
	sock     net.PacketConn
	Addr     string
}

func ListenAt(addr string, cfg *tls.Config, tcp bool, sock net.PacketConn) (*Endpoint, error) {
	if tcp {
		ln, e := tls.Listen("tcp", addr, cfg)
		if e != nil {
			return nil, e
		}
		ctx, stop := context.WithCancel(context.Background())
		ep := &Endpoint{listener: ln, Addr: ln.Addr().String(), ready: make(chan *Link), shutdown: make(chan struct{}), tcpStop: stop}
		go ep.handshakes(ctx)
		return ep, nil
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
	return &Endpoint{q: q, sock: sock, Addr: q.Addr().String()}, nil
}
func (s *Endpoint) Close() {
	if s.q != nil {
		s.q.Close()
		s.sock.Close()
	} else {
		s.tcpOnce.Do(func() { s.tcpStop(); s.listener.Close() })
	}
}

// No more than four provisional TLS sessions per listener. Unauthenticated
// failures release a slot without ending the accept loop.
func (s *Endpoint) handshakes(ctx context.Context) {
	defer close(s.shutdown)
	slots := make(chan struct{}, 4)
	for {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		conn, e := s.listener.Accept()
		if e != nil {
			return
		}
		go func(c *tls.Conn) {
			defer func() { <-slots }()
			op, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			if c.HandshakeContext(op) != nil {
				c.NetConn().Close()
				return
			}
			l := tcpLink(c)
			select {
			case s.ready <- l:
			case <-op.Done():
				l.Abort()
			}
		}(conn.(*tls.Conn))
	}
}
func (s *Endpoint) Accept(ctx context.Context) (*Link, error) {
	if s.q != nil {
		for {
			q, e := s.q.Accept(ctx)
			if e != nil {
				return nil, e
			}
			l, e := qlink(q, false)
			if e == nil {
				return l, nil
			}
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.shutdown:
		return nil, net.ErrClosed
	case l := <-s.ready:
		return l, nil
	}
}
func Connect(ctx context.Context, addr string, cfg *tls.Config, tcp bool, sock net.PacketConn) (*Link, error) {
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
	cfgQ := qconfig()
	cfgQ.MaxIncomingStreams = -1
	if sock == nil {
		q, e = quic.DialAddr(ctx, addr, cfg, cfgQ)
	} else {
		a, err := net.ResolveUDPAddr("udp", addr)
		if err != nil {
			return nil, err
		}
		q, e = quic.Dial(ctx, sock, a, cfg, cfgQ)
	}
	if e != nil {
		return nil, e
	}
	return qlink(q, true)
}
func ReportTLS(l *Link) string {
	s := l.Secure
	return fmt.Sprintf("%s / %s / %s / %s / %s", tls.VersionName(s.Version), s.CurveID, s.PeerCertificates[0].SignatureAlgorithm, tls.CipherSuiteName(s.CipherSuite), s.NegotiatedProtocol)
}

func CleanExit(e error) bool {
	var q *quic.ApplicationError
	return errors.As(e, &q) && q.ErrorCode == 0
}
