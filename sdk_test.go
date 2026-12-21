package kite

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestReceiveValidatedCancellation(t *testing.T) {
	env, err := newRunner()
	if err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("application rejected candidate")
	for _, mode := range []struct {
		name string
		mode Mode
	}{{"quic", QUIC}, {"tcp", TCP}} {
		for _, explicit := range []bool{false, true} {
			name := "cancel"
			if explicit {
				name = "cancel-and-reject"
			}
			t.Run(mode.name+"/"+name, func(t *testing.T) {
				a, b := env.pq[0], env.pq[1]
				client, server := paired(a, b.Leaf, mode.mode), paired(b, a.Leaf, mode.mode)
				ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				listener, err := server.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				receiveCtx, cancel := context.WithCancel(ctx)
				defer cancel()

				received := make(chan error, 1)
				go func() {
					rd, err := listener.Accept(ctx)
					if err == nil {
						err = rd.ReceiveValidated(receiveCtx, func(Snapshot) error {
							cancel()
							if explicit {
								return rejected
							}
							return nil
						})
					}
					received <- err
				}()
				w, err := client.Dial(ctx, listener.Addr())
				if err != nil {
					t.Fatal(err)
				}
				defer w.Close()
				if receipt, err := w.Commit(ctx, []byte("candidate")); !errors.Is(err, ErrUnknownOutcome) {
					t.Fatalf("canceled receive must not acknowledge the commit: receipt=%+v err=%v", receipt, err)
				}
				select {
				case err := <-received:
					if explicit {
						if !errors.Is(err, ErrRejected) || !errors.Is(err, rejected) {
							t.Fatalf("explicit rejection must be preserved: %v", err)
						}
					} else if !errors.Is(err, context.Canceled) || errors.Is(err, ErrRejected) {
						t.Fatalf("want cancellation without application rejection, got %v", err)
					}
				case <-ctx.Done():
					t.Fatal("reader did not finish")
				}
			})
		}
	}
}

func TestPeerAPI(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.pq[0], r.pq[1]
	for _, mode := range []Mode{QUIC, TCP, Reconnect} {
		client, server := paired(a, b.Leaf, mode), paired(b, a.Leaf, mode)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		s, e := server.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
		if e != nil {
			t.Fatal(e)
		}
		defer s.Close()
		for i := 0; i < 2; i++ {
			done := make(chan error, 1)
			snapshots := make(chan Snapshot, 2)
			go func() {
				rd, e := s.Accept(ctx)
				if e == nil {
					e = rd.Receive(ctx, func(s Snapshot) { snapshots <- s })
				}
				done <- e
			}()
			w, e := client.Dial(ctx, s.Addr())
			if e != nil {
				t.Fatal(e)
			}
			if w.Resumed() != (i > 0 && mode == Reconnect) {
				t.Fatal("unexpected resumption")
			}
			if _, e = w.Commit(ctx, nil); e == nil {
				t.Fatal("empty record")
			}
			if _, e = w.Preview(ctx, []byte("moving")); e != nil {
				t.Fatal(e)
			}
			if ack, e := w.Commit(ctx, []byte("placed")); e != nil || ack.Revision != 2 {
				t.Fatal(ack, e)
			}
			w.Close()
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if (<-snapshots).Value != "moving" || (<-snapshots).Saved != "placed" {
				t.Fatal("wrong snapshots")
			}
		}
	}
}
