package lab

import (
	"context"
	"crypto/tls"
	"errors"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"os"
	"time"
)

// study runs locally. Counterbalance old/new policy order within each
// condition. Neither timer receives the interruption length.
func study(dir string) error {
	if e := os.Mkdir(dir, 0755); e != nil {
		return e
	}
	if e := session.InitEngine(); e != nil {
		return e
	}
	r, e := newRunner()
	if e != nil {
		return e
	}
	var rec table
	hand, e := r.setupStudy(context.Background(), 24)
	if e != nil {
		return e
	}
	if e = hand.save(dir, "handshakes.csv"); e != nil {
		return e
	}
	rec.add("pair", "mode", "lag_ms", "gap_ms", "applied_us", "copies", "first_timer_us", "primer_rtt_ns", "dropped")
	for n := 1; n <= 8; n++ {
		for _, lag := range []int{0, 10, 5} {
			gaps := []int{0, 24, 43, 75, 110}
			if lag == 5 {
				gaps = []int{15, 35, 60, 90, 140}
			}
			for _, gap := range gaps {
				modes := []string{legacy, kite, stream, matchQUIC, matchWG}
				for i := range modes {
					mode := modes[(n+i+lag/10+gap)%len(modes)]
					var trace raceRow
					var raw table
					if e = disruption(r, mode, n, time.Duration(lag)*time.Millisecond, false, time.Duration(gap)*time.Millisecond, &trace, &raw); e != nil {
						return e
					}
					rec.add(n, mode, lag, gap, trace.SavedUS, trace.Extra, trace.RepairUS, raw[0][14], trace.FinalDrops)
				}
			}
		}
	}
	return rec.save(dir, "recovery.csv")
}

func (r *runner) setupStudy(ctx context.Context, pairs int) (table, error) {
	var hand table
	hand.add("pair", "profile", "resumed", "first_receipt_ns", "udp_payload_bytes", "packets", "curve")
	a, b := r.pq[0], r.pq[1]
	for i := 1; i <= pairs; i++ {
		for j := 0; j < 2; j++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			cached := (i+j)%2 == 0
			c, s := session.Profile(a, b.Leaf, false, false, cached), session.Profile(b, a.Leaf, true, false, cached)
			if cached {
				if e := handSample(c, s, 0, nil); e != nil {
					return nil, e
				}
			}
			if e := handSample(c, s, i, &hand); e != nil {
				return nil, e
			}
		}
	}
	return hand, nil
}

func handSample(c, s *tls.Config, i int, out *table) error {
	f, e := configuredFixture(c, s, false)
	if e != nil {
		return e
	}
	defer f.close()
	go session.Consume(f.b, false, new(session.Receiver), nil)
	_, _, e = session.Exchange(f.a, session.Record{Kind: session.Commit, Seq: 1, Body: make([]byte, 64)}, false, 2*time.Second)
	elapsed := session.TickNS() - f.start
	total := f.ab.bytes.Load() + f.ba.bytes.Load()
	count := f.ab.packets.Load() + f.ba.packets.Load()
	if e != nil {
		return e
	}
	cs := f.a.Secure
	if cs.DidResume != f.b.Secure.DidResume || cs.CurveID != tls.X25519MLKEM768 {
		return errors.New("unexpected handshake state")
	}
	if out != nil {
		out.add(i, cs.NegotiatedProtocol, cs.DidResume, elapsed, total, count, cs.CurveID)
	}
	return nil
}
