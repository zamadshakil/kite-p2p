package kite

import (
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"io"
	"time"
)

// One provisioned peer and one outstanding commit. Use only the sender's
// monotonic clock. Keep peer addresses, keys and certificates out of results.
func measurePeer(l *session.Link, tcp bool, out io.Writer) error {
	mode := "quic"
	if tcp {
		mode = "tcp"
	}
	for i := 1; i <= 68; i++ {
		size := 64
		if i%2 == 0 {
			size = 768
		}
		body := make([]byte, size)
		body[0] = byte(i)
		start := session.TickNS()
		ack, mirrorSent, e := session.Exchange(l, session.Record{Kind: session.Commit, Seq: uint64(i), Body: body}, tcp, 3*time.Second)
		elapsed := session.TickNS() - start
		if e != nil {
			return e
		}
		if i > 4 {
			if _, e = fmt.Fprintf(out, "sample,%s,%d,%d,%d,%t,%d\n", mode, i-4, size, elapsed, mirrorSent, ack.Kind); e != nil {
				return e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return nil
}
