// Package kite replicates one bounded snapshot from a writer to a reader.
// Its experimental receipts confirm volatile state only. Provision both
// identities and verify their SHA-256 pins out of band before connecting.
package kite

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Snapshot contains the latest displayed and committed values in this session.
// Strings own arbitrary bytes. The application chooses their encoding.
type Snapshot struct {
	Shown     uint64
	Value     string
	Confirmed uint64
	Saved     string
	Skipped   uint64
}

var (
	// ErrRejected indicates that the local application refused the candidate.
	ErrRejected = session.ErrRejected
	// ErrInvalidRecord covers invalid sizes, revisions, frames and lanes.
	ErrInvalidRecord = session.ErrInvalidRecord
	// ErrDatagramUnavailable signals a recoverable optional send failure.
	ErrDatagramUnavailable = session.ErrDatagramUnavailable
	// ErrUnknownOutcome means a commit may have been applied. Reconcile before retrying.
	ErrUnknownOutcome = errors.New("commit outcome unknown")
	// ErrClosed is returned when reusing a closed session.
	ErrClosed = io.ErrClosedPipe
	// ErrPeer indicates an uninitialized or incomplete identity pair.
	ErrPeer = errors.New("unconfigured peer")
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
	me             session.Identity
	other          *x509.Certificate
	tcp            bool
	client, server *tls.Config
	seen           recentOffers
}

// Load verifies a provisioned identity and peer digest without opening sockets.
func Load(prefix, peerCert, pin string, mode Mode) (*Peer, error) {
	if mode > Reconnect {
		return nil, errors.New("unknown transport")
	}
	a, b, e := session.ReadIDs(prefix, peerCert, pin)
	if e != nil {
		return nil, e
	}
	return paired(a, b, mode), nil
}
func paired(a session.Identity, b *x509.Certificate, mode Mode) *Peer {
	return &Peer{me: a, other: b, tcp: mode == TCP, client: session.Profile(a, b, false, false, mode == Reconnect), server: session.Profile(a, b, true, false, mode == Reconnect)}
}
func privateAddr(a netip.AddrPort) bool {
	return a.IsValid() && (a.Addr().IsPrivate() || a.Addr().IsLoopback())
}

// Listener accepts one authenticated writer per session.
type Listener struct {
	ep  *session.Endpoint
	tcp bool
}

// Listen binds a private address. A zero port selects an ephemeral port.
func (p *Peer) Listen(addr netip.AddrPort) (*Listener, error) {
	if p == nil || p.server == nil {
		return nil, ErrPeer
	}
	if !privateAddr(addr) {
		return nil, errors.New("use an approved private or loopback address")
	}
	ep, e := session.ListenAt(addr.String(), p.server, p.tcp, nil)
	if e != nil {
		return nil, e
	}
	return &Listener{ep, p.tcp}, nil
}

// Addr reports the actual bound address.
func (s *Listener) Addr() netip.AddrPort { return netip.MustParseAddrPort(s.ep.Addr) }

// Close ends admission. The shared QUIC socket also closes all its readers.
// For QUIC keep the listener alive until its readers have finished.
func (s *Listener) Close() error { s.ep.Close(); return nil }

// Accept waits for a mutually authenticated writer or context cancellation.
func (s *Listener) Accept(ctx context.Context) (*Reader, error) {
	l, e := s.ep.Accept(ctx)
	if e != nil {
		return nil, e
	}
	return &Reader{l: l, tcp: s.tcp}, nil
}

// Dial opens one mutually authenticated session to an approved address.
func (p *Peer) Dial(ctx context.Context, addr netip.AddrPort) (*Writer, error) {
	if p == nil || p.client == nil {
		return nil, ErrPeer
	}
	if !privateAddr(addr) || addr.Port() == 0 {
		return nil, errors.New("use one approved private or loopback peer")
	}
	return p.dial(ctx, addr.String(), nil)
}
func (p *Peer) dial(ctx context.Context, addr string, sock net.PacketConn) (*Writer, error) {
	l, e := session.Connect(ctx, addr, p.client, p.tcp, sock)
	if e != nil {
		return nil, e
	}
	return &Writer{l: l, tcp: p.tcp}, nil
}

// Reader processes one session. Call Receive or ReceiveValidated once.
type Reader struct {
	claimed atomic.Bool
	l       *session.Link
	tcp     bool
	once    sync.Once
	release func()
}

// Close stops the reader and releases its route.
func (r *Reader) Close() error {
	r.once.Do(func() {
		r.l.Close()
		if r.release != nil {
			r.release()
		}
	})
	return nil
}

// Resumed indicates the result of TLS authentication.
func (r *Reader) Resumed() bool { return r.l.Secure.DidResume }

// Receive invokes apply serially after each change and before its receipt.
// Call once per connection. Return promptly from apply.
func (r *Reader) Receive(ctx context.Context, apply func(Snapshot)) error {
	return r.ReceiveValidated(ctx, func(s Snapshot) error {
		if apply != nil {
			apply(s)
		}
		return nil
	})
}

// ReceiveValidated calls accept on the proposed state before installation
// and receipt. Returning an error terminates the session with ErrRejected.
// The callback must return promptly and should check ctx for cancellation.
// If accept returns nil and ctx is already canceled, the proposed state is
// not installed and ReceiveValidated returns ctx.Err(), not ErrRejected.
func (r *Reader) ReceiveValidated(ctx context.Context, accept func(Snapshot) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !r.claimed.CompareAndSwap(false, true) {
		return ErrClosed
	}
	select {
	case <-r.l.Stop:
		return ErrClosed
	default:
	}
	stop := context.AfterFunc(ctx, func() { r.l.Abort(); r.Close() })
	defer stop()
	defer r.Close()
	rx := &session.Receiver{Accept: func(s session.Snapshot) error {
		if accept == nil {
			return nil
		}
		return accept(Snapshot(s))
	}}
	e := session.ConsumeContext(ctx, r.l, r.tcp, rx, nil)
	if errors.Is(e, session.ErrRejected) {
		return e
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if session.CleanExit(e) || errors.Is(e, io.EOF) {
		return nil
	}
	return e
}

// Receipt confirms one revision in volatile memory.
type Receipt struct {
	Revision                  uint64
	RTT                       time.Duration
	MirrorSent, MirrorApplied bool
}

// Writer serializes operations. A failed commit closes it, as the receiver
// may already have applied that revision.
type Writer struct {
	l          *session.Link
	tcp        bool
	init       sync.Once
	gate       chan struct{}
	pendingMu  sync.Mutex
	pending    []byte
	wake       chan struct{}
	background sync.Once
	seq        uint64
	once       sync.Once
	release    func()
}

// Close cancels pending previews and releases the underlying connection.
func (w *Writer) Close() error {
	w.once.Do(func() {
		w.l.Close()
		if w.release != nil {
			w.release()
		}
	})
	return nil
}

// Resumed reports whether this connection reused the authenticated session.
func (w *Writer) Resumed() bool { return w.l.Secure.DidResume }

// Preview can return context.DeadlineExceeded and still permit a new revision.
func (w *Writer) Preview(ctx context.Context, b []byte) (Receipt, error) {
	return w.publish(ctx, session.Preview, b, 200*time.Millisecond)
}

// Commit waits for a matching receipt. On ErrUnknownOutcome the writer closes.
func (w *Writer) Commit(ctx context.Context, b []byte) (Receipt, error) {
	return w.publish(ctx, session.Commit, b, 3*time.Second)
}
func (w *Writer) publish(ctx context.Context, k byte, b []byte, limit time.Duration) (Receipt, error) {
	if len(b) == 0 || len(b) > session.MaxBody {
		return Receipt{}, session.ErrInvalidRecord
	}
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()
	if err := w.acquire(ctx); err != nil {
		return Receipt{}, err
	}
	defer w.releaseGate()
	w.pendingMu.Lock()
	w.pending = nil
	w.pendingMu.Unlock()
	if e := ctx.Err(); e != nil {
		return Receipt{}, e
	}
	if w.seq == ^uint64(0) {
		return Receipt{}, session.ErrInvalidRecord
	}
	w.seq++
	start := session.TickNS()
	ack, sent, e := session.ExchangeContext(ctx, w.l, session.Record{Kind: k, Seq: w.seq, Body: b}, w.tcp, limit)
	if e != nil {
		if k == session.Commit {
			w.l.Abort()
			w.Close()
			return Receipt{}, fmt.Errorf("%w: %w", ErrUnknownOutcome, e)
		}
		if !errors.Is(e, context.Canceled) && !errors.Is(e, context.DeadlineExceeded) && !errors.Is(e, session.ErrDatagramUnavailable) {
			w.Close()
		}
		return Receipt{}, e
	}
	return Receipt{ack.Seq, time.Duration(session.TickNS() - start), sent, ack.Kind == session.Mirror|session.Reply}, nil
}
func (w *Writer) prepare() {
	w.init.Do(func() { w.gate = make(chan struct{}, 1); w.wake = make(chan struct{}, 1) })
}
func (w *Writer) acquire(ctx context.Context) error {
	w.prepare()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.l.Stop:
		return ErrClosed
	case w.gate <- struct{}{}:
	}
	select {
	case <-w.l.Stop:
		w.releaseGate()
		return ErrClosed
	default:
		return nil
	}
}
func (w *Writer) releaseGate() { <-w.gate }

// PublishPreview copies into a single replaceable slot and returns immediately.
// Only QUIC supports this mode. Successful queueing makes no delivery promise.
// A subsequent synchronous operation supersedes an unsent preview.
func (w *Writer) PublishPreview(b []byte) error {
	if w.tcp {
		return session.ErrDatagramUnavailable
	}
	if len(b) == 0 || len(b) > session.MaxBody {
		return session.ErrInvalidRecord
	}
	select {
	case <-w.l.Stop:
		return ErrClosed
	default:
	}
	w.prepare()
	w.pendingMu.Lock()
	w.pending = append(w.pending[:0], b...)
	w.pendingMu.Unlock()
	w.background.Do(func() { go w.pump() })
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return nil
}

func (w *Writer) pump() {
	for {
		select {
		case <-w.l.Stop:
			return
		case <-w.wake:
		}
		if w.acquire(context.Background()) != nil {
			return
		}
		err := w.flush()
		w.releaseGate()
		if err != nil && !errors.Is(err, session.ErrDatagramUnavailable) && !errors.Is(err, context.DeadlineExceeded) {
			w.l.Abort()
			w.Close()
			return
		}
	}
}
func (w *Writer) flush() error {
	w.pendingMu.Lock()
	b := w.pending
	w.pending = nil
	w.pendingMu.Unlock()
	if len(b) == 0 {
		return nil
	}
	// Discard only verified stale receipts. Keep both lanes moving even
	// during a long run of asynchronous previews with no commit.
	for n := len(w.l.In); n > 0; n-- {
		ack, e := session.ReadReceipt(w.l, context.Background(), false)
		if e != nil {
			return e
		}
		if ack.Seq > w.seq {
			return session.Malformed
		}
	}
	if w.seq == ^uint64(0) {
		return session.Malformed
	}
	w.seq++
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	return w.l.SendContext(ctx, session.Record{Kind: session.Preview, Seq: w.seq, Body: b}, true)
}
