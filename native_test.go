package kite

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// No services, project keys, or remote peers. The CLI runs in a throwaway directory.
func rustPeer(t *testing.T, ctx context.Context, mode Mode, role string, extra ...string) (*Peer, *exec.Cmd) {
	t.Helper()
	bin := os.Getenv("KITE_NATIVE")
	if bin == "" {
		t.Skip("set KITE_NATIVE to the native executable")
	}
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	for _, path := range []string{a, b} {
		if err := session.ExportID(path); err != nil {
			t.Fatal(err)
		}
	}
	pin := func(prefix string) string {
		data, err := os.ReadFile(prefix + ".crt")
		if err != nil {
			t.Fatal(err)
		}
		block, _ := pem.Decode(data)
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return session.Fingerprint(c)
	}
	p, err := Load(a, b+".crt", pin(b), mode)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{role, "-id", b, "-peer", a + ".crt", "-pin", pin(a)}, extra...)...)
	cmd.Stderr = os.Stderr
	return p, cmd
}
func startRust(t *testing.T, cmd *exec.Cmd) (netip.AddrPort, *bufio.Scanner) {
	t.Helper()
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	s := bufio.NewScanner(pipe)
	if !s.Scan() || !strings.HasPrefix(s.Text(), "Listening on ") {
		t.Fatal("native listener failed", s.Text())
	}
	return netip.MustParseAddrPort(strings.TrimPrefix(s.Text(), "Listening on ")), s
}
func TestNativeReconnect(t *testing.T) {
	for _, role := range []string{"send", "listen"} {
		t.Run(role, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			p, cmd := rustPeer(t, ctx, Reconnect, role, "-resume", "-addr", "127.0.0.1:0")
			var addr netip.AddrPort
			var s *Listener
			var out *bufio.Scanner
			var output bytes.Buffer
			if role == "send" {
				var e error
				s, e = p.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
				if e != nil {
					t.Fatal(e)
				}
				defer s.Close()
				cmd.Args[len(cmd.Args)-1] = s.Addr().String()
				cmd.Stdin = strings.NewReader("first\n/quit\nsecond\n/quit\n")
				cmd.Stdout = &output
				if e = cmd.Start(); e != nil {
					t.Fatal(e)
				}
			} else {
				addr, out = startRust(t, cmd)
			}
			for i := 0; i < 2; i++ {
				if role == "send" {
					rd, e := s.Accept(ctx)
					if e != nil {
						t.Fatal(e)
					}
					if rd.Resumed() != (i == 1) {
						t.Fatalf("connection %d resumed=%v", i, rd.Resumed())
					}
					var saved string
					if e = rd.Receive(ctx, func(v Snapshot) { saved = v.Saved }); e != nil || saved != []string{"first", "second"}[i] {
						t.Fatal(e, saved)
					}
				} else {
					w, e := p.Dial(ctx, addr)
					if e != nil {
						t.Fatal(e)
					}
					if w.Resumed() != (i == 1) {
						t.Fatalf("connection %d resumed=%v", i, w.Resumed())
					}
					if _, e = w.Commit(ctx, []byte("saved")); e != nil {
						t.Fatal(e)
					}
					w.Close()
				}
			}
			if out != nil {
				for out.Scan() {
					fmt.Fprintln(&output, out.Text())
				}
			}
			if e := cmd.Wait(); e != nil {
				t.Fatal(e, output.String())
			}
		})
	}
}
func TestNativeLostReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	p, cmd := rustPeer(t, ctx, QUIC, "listen", "-addr", "127.0.0.1:0")
	addr, lines := startRust(t, cmd)
	w, e := p.Dial(ctx, addr)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	// Hold the stream original, deliver its mirror and discard its receipt
	// at the test boundary. The delayed original must elicit 82 without
	// running the application callback again.
	for _, kind := range []byte{session.Mirror, session.Commit} {
		if e = w.l.Send(session.Record{Kind: kind, Seq: 1, Body: []byte("once")}, kind == session.Mirror); e != nil {
			t.Fatal(e)
		}
		ack, e := session.ReadReceipt(w.l, ctx, false)
		if e != nil || ack.Kind != kind|session.Reply || ack.Seq != 1 {
			t.Fatal(ack, e)
		}
	}
	w.Close()
	applied := 0
	for lines.Scan() {
		if strings.Contains(lines.Text(), "committed=1") {
			applied++
		}
	}
	if e = cmd.Wait(); e != nil || applied != 1 {
		t.Fatal(e, applied)
	}
}

func TestNativeWriterSeesUnknownOutcomeOnGoCancellation(t *testing.T) {
	for _, profile := range []struct {
		name string
		mode Mode
		args []string
	}{
		{"quic", QUIC, nil},
		{"tcp", TCP, []string{"-tcp"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			args := append(profile.args, "-addr", "127.0.0.1:0")
			p, cmd := rustPeer(t, ctx, profile.mode, "send", args...)
			listener, err := p.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			cmd.Args[len(cmd.Args)-1] = listener.Addr().String()
			cmd.Stdin = strings.NewReader("first\nsecond\n/quit\n")
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			reader, err := listener.Accept(ctx)
			if err != nil {
				t.Fatal(err)
			}
			receiveCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			var proposals []string
			err = reader.ReceiveValidated(receiveCtx, func(s Snapshot) error {
				proposals = append(proposals, s.Saved)
				if s.Confirmed == 2 {
					cancel()
				}
				return nil
			})
			if !errors.Is(err, context.Canceled) || errors.Is(err, ErrRejected) {
				t.Fatalf("Go reader returned %v, want cancellation only", err)
			}
			if len(proposals) != 2 || proposals[0] != "first" || proposals[1] != "second" {
				t.Fatalf("Go reader got proposals %q", proposals)
			}
			if err = cmd.Wait(); err == nil || !strings.Contains(stderr.String(), "outcome of revision 2 unknown") {
				t.Fatalf("Rust writer did not report unknown outcome: err=%v stderr=%q", err, &stderr)
			}
			if !strings.Contains(stdout.String(), "Receipt 1 kind") || strings.Contains(stdout.String(), "Receipt 2 kind") {
				t.Fatalf("wanted only the first receipt: stdout=%q", &stdout)
			}
		})
	}
}

func TestNativeLocalTURN(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 22*time.Second)
	defer cancel()
	r := localRelay(t)
	path := filepath.Join(t.TempDir(), "signal")
	p, cmd := rustPeer(t, ctx, QUIC, "answer", "-local", "127.0.0.1", "-allow", "127.0.0.1", "-turn", r.TURN.String(), "-signal", path)
	cmd.Env = append(os.Environ(), "KITE_TURN_USER="+r.Username, "KITE_TURN_PASSWORD="+r.Password)
	var output bytes.Buffer
	cmd.Stdout = &output
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	pending, b, e := p.Offer(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	defer pending.Close()
	if e = writeSignal(path+".kite-offer", b); e != nil {
		t.Fatal(e)
	}
	answer, e := awaitSignal(ctx, path+".kite-answer")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pending.Dial(ctx, []byte("invalid")); !errors.Is(e, ErrInvitation) {
		t.Fatal(e)
	}
	w, e := pending.Dial(ctx, answer)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Commit(ctx, []byte("relay")); e != nil {
		t.Fatal(e)
	}
	w.Close()
	if e = cmd.Wait(); e != nil || !strings.Contains(output.String(), "committed=1") {
		t.Fatal(e, output.String())
	}
}
