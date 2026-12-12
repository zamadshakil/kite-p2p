package kite

import (
	"context"
	"errors"
	"time"

	"github.com/zamadshakil/kite-p2p/recovery"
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

const repairBudget = recovery.Budget

// The 0.1 control, retained for like-for-like measurements.
func repairAfter(rtt time.Duration) time.Duration {
	if rtt <= 0 {
		return 100 * time.Millisecond
	}
	return max(16*time.Millisecond, rtt+rtt/4)
}
func exchange(l *link, r record, tcp bool, limit time.Duration) (record, bool, error) {
	return exchangeContext(context.Background(), l, r, tcp, limit)
}
func exchangeContext(parent context.Context, l *link, r record, tcp bool, limit time.Duration) (record, bool, error) {
	if e := parent.Err(); e != nil {
		return record{}, false, e
	}
	start := time.Now()
	startNS := tickNS()
	if err := l.send(r, r.Kind == preview && !tcp); err != nil {
		return record{}, false, err
	}
	end := start.Add(limit)
	if d, ok := parent.Deadline(); ok && d.Before(end) {
		end = d
	}
	plan := l.timer.Plan()
	hedge := start.Add(plan[0])
	attempts := 0
	mirrored := false
	for {
		at := end
		if r.Kind == commit && !tcp && attempts < repairBudget && hedge.Add(l.timer.RTT()).Before(end) {
			at = hedge
		}
		ctx, cancel := context.WithDeadline(parent, at)
		ack, err := readReceipt(l, ctx, tcp)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && at.Before(end) {
			if parent.Err() != nil {
				return record{}, mirrored, parent.Err()
			}
			if !time.Now().Add(l.timer.RTT()).Before(end) {
				attempts = repairBudget
				continue
			}
			mirrored = true
			attempts++
			if attempts < repairBudget {
				hedge = time.Now().Add(plan[attempts])
			}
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
			l.timer.Observe(time.Duration(tickNS() - startNS))
		}
		return ack, mirrored, nil
	}
}
