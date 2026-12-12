// Kite is an experimental one-writer replicated point. No system VPN,
// secret store, discovery server, raw sockets, or external service required.
package kite

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"
)

const usage = "kite demo | bench/sweep/study NEW_DIRECTORY | identity PREFIX | listen/send/measure -id PREFIX -peer PEER.crt -pin CERT_SHA256 -addr IP:PORT [-tcp] | offer/answer -id PREFIX -peer PEER.crt -pin CERT_SHA256 -signal PRIVATE_PREFIX -local IP -allow IP [-turn IP:PORT]"

// Run executes a Kite lab command. Applications should use the peer API.
func Run(args []string) error {
	if len(args) == 0 || args[0] == "demo" {
		return demo()
	}
	switch args[0] {
	case "identity":
		if len(args) == 2 {
			return exportID(args[1])
		}
	case "study":
		if len(args) == 2 {
			return study(args[1])
		}
	case "sweep":
		if len(args) == 2 {
			return sweep(args[1])
		}
	case "bench":
		if len(args) == 2 {
			return benchmark(args[1])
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
	me, other, e := readIDs(*prefix, *peer, *pin)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if args[0] == "listen" {
		srv, e := listenAt(*addr, tlsProfile(me, other, true, false), *tcp, nil)
		if e != nil {
			return e
		}
		defer srv.close()
		fmt.Println("Listening on", srv.addr)
		l, e := srv.accept(ctx)
		if e != nil {
			return e
		}
		defer l.close()
		fmt.Println("Authenticated", reportTLS(l))
		rx := new(receiver)
		e = consume(l, *tcp, rx, func(r record) {
			s := rx.snapshot()
			fmt.Printf("accepted=%d displayed=%d %q committed=%d %q\n", r.Seq, s.Shown, s.Value, s.Confirmed, s.Saved)
		})
		if errors.Is(e, io.EOF) || cleanExit(e) {
			return nil
		}
		return e
	}
	l, e := connect(ctx, *addr, tlsProfile(me, other, false, false), *tcp, nil)
	if e != nil {
		return e
	}
	defer l.close()
	if args[0] == "measure" {
		return measurePeer(l, *tcp, os.Stdout)
	}
	return sendLines(l, *tcp)
}
func sendLines(l *link, tcp bool) error {
	fmt.Println("Authenticated", reportTLS(l))
	fmt.Println("Enter one full snapshot per line. Begin a preview with ~. A normal line commits. Type /quit to leave.")
	lines := bufio.NewScanner(os.Stdin)
	var seq uint64
	for lines.Scan() {
		s := lines.Text()
		if s == "/quit" {
			break
		}
		kind := byte(commit)
		if strings.HasPrefix(s, "~") {
			s = s[1:]
			kind = preview
		}
		if len(s) == 0 || len(s) > maxBody {
			fmt.Println("Need 1 to 900 bytes")
			continue
		}
		seq++
		timeout := 3 * time.Second
		if kind == preview {
			timeout = 200 * time.Millisecond
		}
		ack, _, err := exchange(l, record{kind, seq, []byte(s)}, tcp, timeout)
		if kind == preview && errors.Is(err, context.DeadlineExceeded) {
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
