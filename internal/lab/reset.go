package lab

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/zamadshakil/kite-p2p/internal/session"
)

const reset = "QUIC reset"

// Both endpoints are fresh, in-process, mutually pinned and loopback-only.
// This is a competing delivery policy, not an extension of Kite's wire format.
func resetFixture(a, b session.Identity) (*fixture, error) {
	f := new(fixture)
	left, e := socket(&f.ab)
	if e != nil {
		return nil, e
	}
	right, e := socket(&f.ba)
	if e != nil {
		left.Close()
		return nil, e
	}
	cfg := &quic.Config{Versions: []quic.Version{quic.Version1}, MaxIncomingStreams: -1, MaxIncomingUniStreams: 32, MaxStreamReceiveWindow: 65536, MaxConnectionReceiveWindow: 131072}
	srv, e := quic.Listen(right, session.ResetControl(b, a.Leaf, true), cfg)
	if e != nil {
		left.Close()
		right.Close()
		return nil, e
	}
	f.release = func() { srv.Close(); left.Close(); right.Close() }
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	f.start = session.TickNS()
	c, e := quic.Dial(ctx, left, srv.Addr(), session.ResetControl(a, b.Leaf, false), cfg)
	if e != nil {
		f.release()
		return nil, e
	}
	s, e := srv.Accept(ctx)
	if e != nil {
		c.CloseWithError(0, "")
		f.release()
		return nil, e
	}
	f.a, f.b = resetLink(c), resetLink(s)
	return f, nil
}

func resetLink(c *quic.Conn) *session.Link {
	l := session.NewLink()
	l.Secure = c.ConnectionState().TLS
	ctx, cancel := context.WithCancel(context.Background())
	l.CloseFn = func() { cancel(); c.CloseWithError(0, "") }
	// The harness has one writer per direction. Only previews are
	// supersedable. Every receipt and every commit gets a reliable stream.
	var last *quic.SendStream
	l.Tx = func(b []byte, _ bool) error {
		if last != nil {
			last.CancelWrite(0)
			last = nil
		}
		op, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		st, e := c.OpenUniStreamSync(op)
		if e != nil {
			return e
		}
		if e = session.WriteAll(st, b); e != nil {
			st.CancelWrite(1)
			return e
		}
		if b[0] == session.Preview {
			last = st
		}
		return st.Close()
	}
	go func() {
		for {
			st, e := c.AcceptUniStream(ctx)
			if e != nil {
				l.Emit(session.Packet{Err: e})
				return
			}
			// A missing update must never block reading a later stream.
			go func(stream *quic.ReceiveStream) {
				data, e := io.ReadAll(io.LimitReader(stream, 912))
				var reset *quic.StreamError
				if errors.As(e, &reset) && reset.ErrorCode == 0 {
					return
				}
				if e != nil {
					l.Emit(session.Packet{Err: e})
					return
				}
				l.Emit(session.Packet{Data: data})
			}(st)
		}
	}()
	return l
}
