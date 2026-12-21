package kite

import (
	"context"
	"crypto/mldsa"
	"errors"
	"flag"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"net/netip"
	"os"
	"time"
)

// The file adapter is for a directory already shared privately by the two
// participants. Applications can use their own authenticated signaling API.
func writeSignal(path string, b []byte) error {
	f, e := session.CreatePrivate(path)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	end := f.Close()
	if e != nil || end != nil {
		_ = os.Remove(path)
	}
	if e != nil {
		return e
	}
	return end
}

func awaitSignal(ctx context.Context, path string) ([]byte, error) {
	poll := time.NewTicker(200 * time.Millisecond)
	defer poll.Stop()
	for {
		f, e := openSignal(path)
		if e == nil {
			info, err := f.Stat()
			if err != nil || !info.Mode().IsRegular() {
				f.Close()
				return nil, errInvite
			}
			b, err := io.ReadAll(io.LimitReader(f, signalSize+1))
			f.Close()
			if err != nil {
				return nil, err
			}
			if len(b) > signalSize {
				return nil, errInvite
			}
			// The peer writes one signed JSON object. Wait for the final brace.
			if len(b) > mldsa.MLDSA44SignatureSize && b[len(b)-1] == '}' {
				return b, nil
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-poll.C:
		}
	}
}

func pairCLI(args []string) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	id := flags.String("id", "", "private identity prefix")
	peer := flags.String("peer", "", "approved peer certificate")
	pin := flags.String("pin", "", "verified SHA-256 peer certificate digest")
	local := flags.String("local", "", "local private or loopback IPv4")
	allowed := flags.String("allow", "", "approved remote host or relay IPv4")
	service := flags.String("turn", "", "operator-provided TURN/UDP IPv4:port (relay only)")
	path := flags.String("signal", "", "fresh prefix in a confidential shared directory")
	if e := flags.Parse(args[1:]); e != nil {
		return e
	}
	if *path == "" {
		return errors.New("a private signaling path is required")
	}
	p, e := Load(*id, *peer, *pin, QUIC)
	if e != nil {
		return e
	}
	var r Route
	if r.Local, e = netip.ParseAddr(*local); e != nil {
		return e
	}
	if r.Allowed, e = netip.ParseAddr(*allowed); e != nil {
		return e
	}
	if *service != "" {
		r.TURN, e = netip.ParseAddrPort(*service)
		if e != nil {
			return e
		}
		r.Username, r.Password = os.Getenv("KITE_TURN_USER"), os.Getenv("KITE_TURN_PASSWORD")
	}
	if _, e = r.options(); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), inviteLife)
	defer cancel()
	out, in := *path+".kite-offer", *path+".kite-answer"
	if args[0] == "offer" {
		pending, b, e := p.Offer(ctx, r)
		if e != nil {
			return e
		}
		defer pending.Close()
		if e = writeSignal(out, b); e != nil {
			return e
		}
		defer os.Remove(out)
		fmt.Println("Private offer ready. Waiting for a signed answer.")
		reply, e := awaitSignal(ctx, in)
		if e != nil {
			return e
		}
		w, e := pending.Dial(ctx, reply)
		if e != nil {
			return e
		}
		defer w.Close()
		return sendLines(w.l, false)
	}
	b, e := awaitSignal(ctx, out)
	if e != nil {
		return e
	}
	wrote := false
	defer func() {
		if wrote {
			os.Remove(in)
		}
	}()
	rd, e := p.Answer(ctx, r, b, func(answer []byte) error {
		err := writeSignal(in, answer)
		wrote = err == nil
		return err
	})
	if e != nil {
		return e
	}
	fmt.Println("Authenticated", session.ReportTLS(rd.l))
	return rd.Receive(context.Background(), func(s Snapshot) {
		fmt.Printf("displayed=%d %q committed=%d %q\n", s.Shown, s.Value, s.Confirmed, s.Saved)
	})
}
