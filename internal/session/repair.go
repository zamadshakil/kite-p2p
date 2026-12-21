package session

import (
	"context"
	"errors"
	"time"

	"github.com/zamadshakil/kite-p2p/recovery"
)

// One outstanding commit. A mirror carries the exact same payload and revision.
// Stream order and waiting for an application receipt bound receiver history.
type Merger struct{ lastMirror, stream uint64 }

func (m *Merger) Receive(rx *Receiver, b []byte, r Record, fast, tcp bool) (installed, ack bool, err error) {
	return m.receive(context.Background(), rx, b, r, fast, tcp)
}

func (m *Merger) receive(ctx context.Context, rx *Receiver, b []byte, r Record, fast, tcp bool) (installed, ack bool, err error) {
	if e := ctx.Err(); e != nil {
		return false, false, e
	}
	if r.Kind == Mirror && (!fast || tcp) {
		return false, false, Malformed
	}
	if r.Kind == Commit && fast {
		return false, false, Malformed
	}
	if !tcp && (r.Kind == Commit || r.Kind == Mirror) {
		cur := rx.Snapshot()
		if r.Kind == Commit {
			if r.Seq <= m.stream {
				return false, false, Malformed
			}

		}
		if r.Seq <= cur.Confirmed {
			if r.Seq == cur.Confirmed && string(r.Body) != cur.Saved {
				return false, false, Malformed
			}
			if r.Kind == Commit && r.Seq > m.lastMirror {
				return false, false, Malformed
			}
			// Re-acknowledge the reliable original if the mirror receipt was lost.
			if r.Kind == Commit {
				m.stream = r.Seq
			}
			return false, r.Seq == cur.Confirmed, nil
		}
	}
	ok, e := rx.install(ctx, b, r, fast, tcp)
	if e == nil && r.Kind == Commit && !tcp {
		m.stream = r.Seq
	}
	if ok && r.Kind == Mirror {
		m.lastMirror = r.Seq
	}
	return ok, ok, e
}

const RepairBudget = recovery.Budget

// The 0.1 control, retained for like-for-like measurements.
func RepairAfter(rtt time.Duration) time.Duration {
	if rtt <= 0 {
		return 100 * time.Millisecond
	}
	return max(16*time.Millisecond, rtt+rtt/4)
}
func Exchange(l *Link, r Record, tcp bool, limit time.Duration) (Record, bool, error) {
	return ExchangeContext(context.Background(), l, r, tcp, limit)
}
func ExchangeContext(parent context.Context, l *Link, r Record, tcp bool, limit time.Duration) (Record, bool, error) {
	if e := parent.Err(); e != nil {
		return Record{}, false, e
	}
	start := time.Now()
	startNS := TickNS()

	end := start.Add(limit)
	if d, ok := parent.Deadline(); ok && d.Before(end) {
		end = d
	}
	op, finish := context.WithDeadline(parent, end)
	defer finish()
	if err := l.SendContext(op, r, r.Kind == Preview && !tcp); err != nil {
		return Record{}, false, err
	}
	plan := l.Timer.Plan()
	hedge := start.Add(plan[0])
	attempts := 0
	mirrored := false
	for {
		at := end
		if r.Kind == Commit && !tcp && attempts < RepairBudget && hedge.Add(l.Timer.RTT()).Before(end) {
			at = hedge
		}
		ctx, cancel := context.WithDeadline(parent, at)
		ack, err := ReadReceipt(l, ctx, tcp)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && at.Before(end) {
			if parent.Err() != nil {
				return Record{}, mirrored, parent.Err()
			}
			if !time.Now().Add(l.Timer.RTT()).Before(end) {
				attempts = RepairBudget
				continue
			}

			attempts++
			if attempts < RepairBudget {
				hedge = time.Now().Add(plan[attempts])
			}
			if e := l.SendContext(op, Record{Mirror, r.Seq, r.Body}, true); e != nil {
				if errors.Is(e, ErrDatagramUnavailable) {
					attempts = RepairBudget
					continue
				}
				return Record{}, mirrored, e
			}
			mirrored = true
			continue
		}
		if err != nil {
			return Record{}, mirrored, err
		}
		if ack.Seq < r.Seq {
			continue
		}
		alternate := mirrored && ack.Kind == Mirror|Reply
		if ack.Seq != r.Seq || (ack.Kind != r.Kind|Reply && !alternate) {
			return Record{}, mirrored, Malformed
		}
		if !mirrored {
			l.Timer.Observe(time.Duration(TickNS() - startNS))
		}
		return ack, mirrored, nil
	}
}
