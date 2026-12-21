package kite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func FuzzDecode(f *testing.F) {
	for _, k := range []byte{session.Commit, session.Preview, session.Mirror, session.Reply | session.Commit} {
		r := session.Record{Kind: k, Seq: 1, Body: []byte("a")}
		if k&session.Reply != 0 {
			r.Body = nil
		}
		b, _ := r.Encode()
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r, e := session.Decode(b)
		if e != nil {
			return
		}
		got, e := r.Encode()
		if e != nil || !bytes.Equal(got, b) {
			t.Fatal("frame changed")
		}
		if r.Kind&session.Reply == 0 {
			_, _ = session.Transition(b, r.Kind != session.Commit, false, 0, 0)
		}
	})
}
func FuzzReadFrame(f *testing.F) {
	b, _ := (session.Record{Kind: session.Commit, Seq: 1, Body: []byte("example")}).Encode()
	for i := 0; i <= len(b); i++ {
		f.Add(b[:i])
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		body, e := session.ReadFrame(bytes.NewReader(b))
		if e == io.EOF && len(b) != 0 {
			t.Fatal("partial read reported EOF")
		}
		if e == nil && (len(body) < session.Head || len(body) > session.Head+session.MaxBody || !bytes.HasPrefix(b, body)) {
			t.Fatal("framing")
		}
	})
}
func TestPartialReadAndValidation(t *testing.T) {
	r := session.Record{Kind: session.Commit, Seq: 1, Body: []byte("abc")}
	data, _ := r.Encode()
	for i := 1; i < len(data); i++ {
		if _, e := session.ReadFrame(bytes.NewReader(data[:i])); !errors.Is(e, io.ErrUnexpectedEOF) {
			t.Fatal(i, e)
		}
	}
	l := session.NewLink()
	l.CloseFn = func() { t.Error("unclean close") }
	aborted := false
	l.AbortFn = func(code uint64) { aborted = code == 3 }
	l.Tx = func([]byte, bool) error { t.Fatal("unexpected receipt"); return nil }
	l.Emit(session.Packet{Data: data})
	marker := errors.New("application constraint")
	rx := &session.Receiver{Accept: func(session.Snapshot) error { return marker }}
	if e := session.Consume(l, false, rx, nil); !errors.Is(e, session.ErrRejected) || !errors.Is(e, marker) || !aborted || rx.Snapshot() != (session.Snapshot{}) {
		t.Fatal(e, aborted, rx.Snapshot())
	}
}

func TestReceiveCancellationDoesNotInstall(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	link := session.NewLink()
	link.CloseFn = func() { t.Error("canceled receive closed without abort") }
	var abortCode uint64
	link.AbortFn = func(code uint64) { abortCode = code }
	link.Tx = func([]byte, bool) error {
		t.Error("canceled receive attempted a receipt")
		return nil
	}
	frame, err := (session.Record{Kind: session.Commit, Seq: 1, Body: []byte("candidate")}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	link.Emit(session.Packet{Data: frame})
	rx := &session.Receiver{Accept: func(session.Snapshot) error {
		cancel()
		return nil
	}}
	err = session.ConsumeContext(ctx, link, false, rx, nil)
	if !errors.Is(err, context.Canceled) || errors.Is(err, session.ErrRejected) {
		t.Fatalf("want cancellation without application rejection, got %v", err)
	}
	if abortCode != 1 || rx.Snapshot() != (session.Snapshot{}) {
		t.Fatalf("want normal abort without changing state: abort code=%d state=%+v", abortCode, rx.Snapshot())
	}
}

func TestDeadlineAndOutcome(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	l := session.NewLink()
	l.CloseFn = func() { a.Close() }
	l.TxCtx = func(ctx context.Context, data []byte, _ bool) error { return session.WriteContext(ctx, a, data) }
	w := &Writer{l: l, tcp: true}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, e := w.Commit(ctx, []byte("a")); !errors.Is(e, context.Canceled) || errors.Is(e, ErrUnknownOutcome) {
		t.Fatal(e)
	}
	if _, e := w.Commit(t.Context(), nil); !errors.Is(e, session.ErrInvalidRecord) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, e := w.Commit(ctx, []byte("a")); !errors.Is(e, ErrUnknownOutcome) || !errors.Is(e, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatal(e)
	}
	if _, e := w.Commit(t.Context(), []byte("b")); !errors.Is(e, ErrClosed) {
		t.Fatal(e)
	}
}
func TestPendingSlotAndTimer(t *testing.T) {
	l := session.NewLink()
	l.CloseFn = func() {}
	w := &Writer{l: l}
	defer w.Close()
	sent := make(chan string, 2)
	l.Tx = func(b []byte, fast bool) error { r, _ := session.Decode(b); sent <- string(r.Body); return nil }
	if e := w.acquire(t.Context()); e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{"old", "new"} {
		if e := w.PublishPreview([]byte(v)); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, e := w.Commit(ctx, []byte("queued")); !errors.Is(e, context.DeadlineExceeded) || errors.Is(e, ErrUnknownOutcome) {
		t.Fatal(e)
	}
	w.releaseGate()
	select {
	case b := <-sent:
		if b != "new" {
			t.Fatal(b)
		}
	case <-time.After(time.Second):
		t.Fatal("preview blocked")
	}
	q := session.NewLink()
	q.Emit(session.Packet{Data: []byte("queued")})
	if _, e := q.Next(ctx); e != nil {
		t.Fatal(e)
	}
}
func TestRepairCapacityFallback(t *testing.T) {
	l := session.NewLink()
	var attempts int
	l.Tx = func(_ []byte, fast bool) error {
		if fast {
			attempts++
			b, _ := (session.Record{Kind: session.Commit | session.Reply, Seq: 1}).Encode()
			l.Emit(session.Packet{Data: b})
			return session.ErrDatagramUnavailable
		}
		return nil
	}
	_, sent, e := session.Exchange(l, session.Record{Kind: session.Commit, Seq: 1, Body: []byte("ok")}, false, time.Second)
	if e != nil || sent || attempts != 1 {
		t.Fatal(e, sent, attempts)
	}
}
func TestSignalValidationAndIdentityCleanup(t *testing.T) {
	if _, _, err := new(Peer).Offer(t.Context(), Route{}); !errors.Is(err, ErrPeer) {
		t.Fatal(err)
	}
	r := Route{Password: "privatevalue"}
	if strings.Contains(fmt.Sprintf("%v %#v %+v", r, r, r), r.Password) {
		t.Fatal("credential exposure")
	}
	good := `{"From":"x","To":"y","Challenge":"","Expires":12,"User":"h","Password":"p","Candidate":"c"}`
	for _, raw := range []string{good + "{}", strings.Replace(good, "From", "from", 1), strings.Replace(good, "12", "null", 1), strings.Replace(good, "{", `{"User":"a",`, 1), strings.Replace(good, "{", `{"X":"a",`, 1)} {
		if parseInvitation([]byte(raw), new(invitation)) {
			t.Fatal("ambiguous invitation", raw)
		}
	}
	prefix := filepath.Join(t.TempDir(), "peer")
	if err := os.WriteFile(prefix+".crt", []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if session.ExportID(prefix) == nil {
		t.Fatal("replaced cert")
	}
	if _, e := os.Stat(prefix + ".key"); !os.IsNotExist(e) {
		t.Fatal("orphan key")
	}
	b, _ := os.ReadFile(prefix + ".crt")
	if string(b) != "existing" {
		t.Fatal("overwrote cert")
	}
}
