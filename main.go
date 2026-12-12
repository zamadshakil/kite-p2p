// Kite is an experimental one-writer replicated point. No system VPN,
// secret store, discovery server, raw sockets, or external service required.
package kite

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"
)

const usage = "kite demo | bench/sweep/study/controls/channels NEW_DIRECTORY | identity PREFIX | listen/send/measure -id PREFIX -peer PEER.crt -pin CERT_SHA256 -addr IP:PORT [-tcp] | offer/answer -id PREFIX -peer PEER.crt -pin CERT_SHA256 -signal PRIVATE_PREFIX -local IP -allow IP [-turn IP:PORT]"

// RunPeer executes a provisioned peer command. Applications should use the peer API.
func RunPeer(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "identity":
		if len(args) == 2 {
			return session.ExportID(args[1])
		}
	case "listen", "send", "measure":
		return peerCLI(args)
	case "offer", "answer":
		return pairCLI(args)
	case "help", "--help", "-h":
		fmt.Println(usage)
		return nil
	}
	return errors.New(usage)
}
func peerCLI(args []string) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	prefix := flags.String("id", "", "local certificate and key prefix")
	peer := flags.String("peer", "", "trusted peer certificate file")
	pin := flags.String("pin", "", "SHA-256 of peer certificate DER (independently checked)")
	addr := flags.String("addr", "", "approved loopback or private LAN IP:port")
	tcp := flags.Bool("tcp", false, "use explicitly permitted TLS/TCP instead of QUIC")
	if e := flags.Parse(args[1:]); e != nil {
		return e
	}
	ap, e := netip.ParseAddrPort(*addr)
	if e != nil || ap.Port() == 0 || (!ap.Addr().IsLoopback() && !ap.Addr().IsPrivate()) {
		return errors.New("specify one allowed private or loopback address")
	}
	me, other, e := session.ReadIDs(*prefix, *peer, *pin)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if args[0] == "listen" {
		srv, e := session.ListenAt(*addr, session.TlsProfile(me, other, true, false), *tcp, nil)
		if e != nil {
			return e
		}
		defer srv.Close()
		fmt.Println("Listening on", srv.Addr)
		l, e := srv.Accept(ctx)
		if e != nil {
			return e
		}
		defer l.Close()
		fmt.Println("Authenticated", session.ReportTLS(l))
		rx := new(session.Receiver)
		e = session.Consume(l, *tcp, rx, func(r session.Record) {
			s := rx.Snapshot()
			fmt.Printf("accepted=%d displayed=%d %q committed=%d %q\n", r.Seq, s.Shown, s.Value, s.Confirmed, s.Saved)
		})
		if errors.Is(e, io.EOF) || session.CleanExit(e) {
			return nil
		}
		return e
	}
	l, e := session.Connect(ctx, *addr, session.TlsProfile(me, other, false, false), *tcp, nil)
	if e != nil {
		return e
	}
	defer l.Close()
	if args[0] == "measure" {
		return measurePeer(l, *tcp, os.Stdout)
	}
	return sendLines(l, *tcp)
}
func sendLines(l *session.Link, tcp bool) error {
	fmt.Println("Authenticated", session.ReportTLS(l))
	fmt.Println("Enter one full snapshot per line. Begin a preview with ~. A normal line commits. Type /quit to leave.")
	lines := bufio.NewScanner(os.Stdin)
	var seq uint64
	for lines.Scan() {
		s := lines.Text()
		if s == "/quit" {
			break
		}
		kind := byte(session.Commit)
		if strings.HasPrefix(s, "~") {
			s = s[1:]
			kind = session.Preview
		}
		if len(s) == 0 || len(s) > session.MaxBody {
			fmt.Println("Need 1 to 900 bytes")
			continue
		}
		seq++
		timeout := 3 * time.Second
		if kind == session.Preview {
			timeout = 200 * time.Millisecond
		}
		ack, _, err := session.Exchange(l, session.Record{Kind: kind, Seq: seq, Body: []byte(s)}, tcp, timeout)
		if kind == session.Preview && errors.Is(err, context.DeadlineExceeded) {
			fmt.Println("Preview unconfirmed")
			continue
		}
		if err != nil {
			return fmt.Errorf("unconfirmed revision %d: %w", seq, err)
		}
		fmt.Printf("Receipt %d kind 0x%x\n", seq, ack.Kind)
	}
	return lines.Err()
}
