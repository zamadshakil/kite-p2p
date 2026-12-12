package kite

import (
	"fmt"
	"io"
	"time"
)

// One provisioned peer and one outstanding commit. Use only the sender's
// monotonic clock. Keep peer addresses, keys and certificates out of results.
func measurePeer(l *link, tcp bool, out io.Writer) error {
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
		start := tickNS()
		ack, mirrorSent, e := exchange(l, record{commit, uint64(i), body}, tcp, 3*time.Second)
		elapsed := tickNS() - start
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
