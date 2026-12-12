package main

import (
	"context"
	"errors"
	"time"
)

// One outstanding commit. A mirror carries the exact same payload and revision.
// Stream order and waiting for an application receipt bound receiver history.
type merger struct{ lastMirror, stream uint64 }

func (m *merger) receive(rx *receiver, b []byte, r record, fast, tcp bool) (installed, ack bool, err error) {
	if r.Kind == mirror && (!fast || tcp) {
		return false, false, malformed
	}
	if r.Kind == commit && fast {
		return false, false, malformed
	}
	if !tcp && (r.Kind == commit || r.Kind == mirror) {
		cur := rx.snapshot()
		if r.Kind == commit {
			if r.Seq <= m.stream {
				return false, false, malformed
			}
			m.stream = r.Seq
		}
		if r.Seq <= cur.Confirmed {
			if r.Seq == cur.Confirmed && string(r.Body) != cur.Saved {
				return false, false, malformed
			}
			if r.Kind == commit && r.Seq > m.lastMirror {
				return false, false, malformed
			}
			// Re-acknowledge the reliable original if the mirror receipt was lost.
			return false, r.Seq == cur.Confirmed, nil
		}
	}
	ok, e := rx.install(b, r, fast, tcp)
	if ok && r.Kind == mirror {
		m.lastMirror = r.Seq
	}
	return ok, ok, e
}

// A deliberately simple experimental timer. No network condition is passed
// in. Limit redundant work to three congestion-controlled QUIC datagrams.
const repairBudget = 3

func repairAfter(rtt time.Duration) time.Duration {
	if rtt <= 0 {
		return 100 * time.Millisecond
	}
	return max(16*time.Millisecond, rtt+rtt/4)
}
func exchange(l *link, r record, tcp bool, limit time.Duration) (record, bool, error) {
	start := time.Now()
	if err := l.send(r, r.Kind == preview && !tcp); err != nil {
		return record{}, false, err
	}
	end := start.Add(limit)
	delay := repairAfter(l.rtt)
	hedge := start.Add(delay)
	attempts := 0
	mirrored := false
	for {
		at := end
		if r.Kind == commit && !tcp && attempts < repairBudget && hedge.Before(end) {
			at = hedge
		}
		ctx, cancel := context.WithDeadline(context.Background(), at)
		ack, err := readReceipt(l, ctx, tcp)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && at.Before(end) {
			mirrored = true
			attempts++
			hedge = time.Now().Add(delay)
			if e := l.send(record{mirror, r.Seq, r.Body}, true); e != nil {
				return record{}, true, e
			}
			continue
		}
		if err != nil {
			return record{}, mirrored, err
		}
		if ack.Seq < r.Seq {
			continue
		}
		alternate := mirrored && ack.Kind == mirror|reply
		if ack.Seq != r.Seq || (ack.Kind != r.Kind|reply && !alternate) {
			return record{}, mirrored, malformed
		}
		if !mirrored {
			l.rtt = time.Since(start)
		}
		return ack, mirrored, nil
	}
}
