// Package kite replicates one bounded snapshot from a writer to a reader.
// Its experimental receipts confirm volatile state only. Provision both
// identities and verify their SHA-256 pins out of band before connecting.
package kite

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Mode is explicit. There is no protocol negotiation fallback.
type Mode uint8

const (
	QUIC      Mode = iota // kite-lab/2, no tickets
	TCP                   // kite-lab/2 over TLS/TCP
	Reconnect             // kite-lab/2r over QUIC, bounded in-memory resumption
)

// Peer is one provisioned identity pair. Create a fresh Peer on key rotation.
// Reuse a Peer across calls to Dial if using Reconnect.
type Peer struct {
	me             identity
	other          *x509.Certificate
	tcp            bool
	client, server *tls.Config
	seen           recentOffers
}

func Load(prefix, peerCert, pin string, mode Mode) (*Peer, error) {
	if mode > Reconnect {
		return nil, errors.New("unknown transport")
	}
	a, b, e := readIDs(prefix, peerCert, pin)
	if e != nil {
		return nil, e
	}
	return paired(a, b, mode), nil
}
func paired(a identity, b *x509.Certificate, mode Mode) *Peer {
	return &Peer{me: a, other: b, tcp: mode == TCP, client: profile(a, b, false, false, mode == Reconnect), server: profile(a, b, true, false, mode == Reconnect)}
}
func privateAddr(a netip.AddrPort) bool {
	return a.IsValid() && (a.Addr().IsPrivate() || a.Addr().IsLoopback())
}

type Listener struct {
	ep  *endpoint
	tcp bool
}

func (p *Peer) Listen(addr netip.AddrPort) (*Listener, error) {
	if !privateAddr(addr) {
		return nil, errors.New("use an approved private or loopback address")
	}
	ep, e := listenAt(addr.String(), p.server, p.tcp, nil)
	if e != nil {
		return nil, e
	}
	return &Listener{ep, p.tcp}, nil
}
func (s *Listener) Addr() netip.AddrPort { return netip.MustParseAddrPort(s.ep.addr) }
func (s *Listener) Close()               { s.ep.close() }

// Accept on TCP closes the listener if ctx is cancelled while waiting.
func (s *Listener) Accept(ctx context.Context) (*Reader, error) {
	l, e := s.ep.accept(ctx)
	if e != nil {
		return nil, e
	}
	return &Reader{l: l, tcp: s.tcp}, nil
}
func (p *Peer) Dial(ctx context.Context, addr netip.AddrPort) (*Writer, error) {
	if !privateAddr(addr) || addr.Port() == 0 {
		return nil, errors.New("use one approved private or loopback peer")
	}
	return p.dial(ctx, addr.String(), nil)
}
func (p *Peer) dial(ctx context.Context, addr string, sock net.PacketConn) (*Writer, error) {
	l, e := connect(ctx, addr, p.client, p.tcp, sock)
	if e != nil {
		return nil, e
	}
	return &Writer{l: l, tcp: p.tcp}, nil
}

// Snapshot owns immutable byte strings. Shown may lead Confirmed.
type Snapshot = view

type Reader struct {
	l       *link
	tcp     bool
	once    sync.Once
	release func()
}

func (r *Reader) Close() {
	r.once.Do(func() {
		r.l.close()
		if r.release != nil {
			r.release()
		}
	})
}
func (r *Reader) Resumed() bool { return r.l.secure.DidResume }

// Receive invokes apply serially after each change and before its receipt.
// Call once per connection. Return promptly from apply.
func (r *Reader) Receive(ctx context.Context, apply func(Snapshot)) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	stop := context.AfterFunc(ctx, r.Close)
	defer stop()
	defer r.Close()
	rx := new(receiver)
	e := consume(r.l, r.tcp, rx, func(record) {
		if apply != nil {
			apply(rx.snapshot())
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if cleanExit(e) || errors.Is(e, io.EOF) {
		return nil
	}
	return e
}

type Receipt struct {
	Revision                  uint64
	RTT                       time.Duration
	MirrorSent, MirrorApplied bool
}

// Writer serializes operations. A failed commit closes it, as the receiver
// may already have applied that revision.
type Writer struct {
	l       *link
	tcp     bool
	mu      sync.Mutex
	seq     uint64
	once    sync.Once
	release func()
}

func (w *Writer) Close() {
	w.once.Do(func() {
		w.l.close()
		if w.release != nil {
			w.release()
		}
	})
}
func (w *Writer) Resumed() bool { return w.l.secure.DidResume }

// Preview can return context.DeadlineExceeded and still permit a new revision.
func (w *Writer) Preview(ctx context.Context, b []byte) (Receipt, error) {
	return w.publish(ctx, preview, b, 200*time.Millisecond)
}
func (w *Writer) Commit(ctx context.Context, b []byte) (Receipt, error) {
	return w.publish(ctx, commit, b, 3*time.Second)
}
func (w *Writer) publish(ctx context.Context, k byte, b []byte, limit time.Duration) (Receipt, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return Receipt{}, e
	}
	if len(b) == 0 || len(b) > maxBody || w.seq == ^uint64(0) {
		return Receipt{}, malformed
	}
	select {
	case <-w.l.stop:
		return Receipt{}, io.ErrClosedPipe
	default:
	}
	w.seq++
	start := tickNS()
	ack, sent, e := exchangeContext(ctx, w.l, record{k, w.seq, b}, w.tcp, limit)
	if e != nil {
		if k == commit || (!errors.Is(e, context.DeadlineExceeded) && !errors.Is(e, context.Canceled)) {
			w.Close()
		}
		return Receipt{}, e
	}
	return Receipt{ack.Seq, time.Duration(tickNS() - start), sent, ack.Kind == mirror|reply}, nil
}
