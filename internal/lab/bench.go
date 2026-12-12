package lab

// This benchmark has no target option. It runs two local endpoints, one
// outstanding RTT sample at a time, or one short sequence of pointer moves.
import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"
)

const (
	stream    = "QUIC stream"
	datagram  = "QUIC datagram"
	edStream  = "QUIC classical"
	wire      = "WG UDP"
	kite      = "Kite"
	legacy    = "Kite 0.1"
	plain     = "Kite base"
	matchQUIC = "QUIC matched"
	matchWG   = "WG matched"
	tcpPath   = "Kite TCP"
)

type runner struct{ pq, ed [2]session.Identity }

func newRunner() (*runner, error) {
	r := new(runner)
	for i := 0; i < 2; i++ {
		var e error
		if r.pq[i], e = session.MakeID(false); e != nil {
			return nil, e
		}
		if r.ed[i], e = session.MakeID(true); e != nil {
			return nil, e
		}
	}
	return r, nil
}
func (r *runner) pair(mode string) (*fixture, error) {
	if mode == channels {
		return channelFixture()
	}
	if mode == reset {
		return resetFixture(r.pq[0], r.pq[1])
	}
	if mode == wire {
		return wgFixture()
	}
	keys := r.pq
	if mode == edStream {
		keys = r.ed
	}
	return tlsFixture(keys[0], keys[1], mode == tcpPath, mode == edStream)
}
func fastLane(mode string, kind byte) bool {
	switch mode {
	case datagram, wire:
		return true
	case kite, channels:
		return kind == session.Preview
	default:
		return false
	}
}
func rawEcho(l *session.Link) {
	for {
		p, e := l.Next(context.Background())
		if e != nil {
			return
		}
		if len(p.Data) < session.Head {
			return
		}
		ack := [session.Head]byte{}
		copy(ack[:9], p.Data[:9])
		ack[0] |= session.Reply
		if l.Tx(ack[:], p.Fast) != nil {
			return
		}
	}
}
func sample(f *fixture, mode string, n int, kind byte, body []byte) (int64, error) {
	r := session.Record{Kind: kind, Seq: uint64(n), Body: body}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := session.TickNS()
	if e := f.a.Send(r, fastLane(mode, kind)); e != nil {
		return 0, e
	}
	p, e := f.a.Next(ctx)
	if e != nil {
		return 0, e
	}
	x, e := session.Decode(p.Data)
	if e != nil || x.Kind != kind|session.Reply || x.Seq != r.Seq || p.Fast != fastLane(mode, kind) {
		return 0, errors.New("incorrect receipt")
	}
	return session.TickNS() - start, nil
}

type table [][]string

func (t *table) add(fields ...any) {
	r := make([]string, len(fields))
	for i, x := range fields {
		r[i] = fmt.Sprint(x)
	}
	*t = append(*t, r)
}
func (t table) save(folder, name string) error {
	f, e := os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	e = csv.NewWriter(f).WriteAll(t)
	e2 := f.Close()
	if e != nil {
		return e
	}
	return e2
}
func runLatency(r *runner, mode string, run, size int, kind byte, out *table) error {
	f, e := r.pair(mode)
	if e != nil {
		return e
	}
	defer f.close()
	profile := "WireGuard Noise IKpsk2 zero-PSK"
	if mode != wire {
		profile = session.ReportTLS(f.a)
	}
	if mode == kite || mode == tcpPath {
		go session.Consume(f.b, mode == tcpPath, new(session.Receiver), nil)
	} else {
		go rawEcho(f.b)
	}
	body := make([]byte, size-session.Head)
	for i := 1; i <= 89; i++ {
		ns, e := sample(f, mode, i, kind, body)
		if e != nil {
			return e
		}
		if i == 1 {
			ns = session.TickNS() - f.start
			bytes := f.ab.bytes.Load() + f.ba.bytes.Load()
			if mode == tcpPath {
				bytes = -1
			}
			out.add(run, mode, kind, size, "cold", 0, ns, bytes, profile)
		} else if i > 9 {
			out.add(run, mode, kind, size, "warm", i-9, ns, "", "")
		}
	}
	return nil
}

// For the interruption trial ALL variants use the same bounded decoder,
// two frontiers and replies. Only the mapping to lanes changes. WireGuard
// carries UDP, not a reliable stream. Start every trial with a live session.
func disruption(r *runner, mode string, run int, lag time.Duration, repeat bool, off time.Duration, trace *raceRow, out *table) error {
	label := mode
	switch mode {
	case plain, legacy:
		mode = kite
	case matchQUIC:
		mode = datagram
	case matchWG:
		mode = wire
	}
	adaptive := label == kite || label == legacy || label == matchQUIC || label == matchWG
	f, e := r.pair(mode)
	if e != nil {
		return e
	}
	defer f.close()
	// QUIC has already negotiated. Prime WireGuard's lazy handshake before
	// adding delay so the control timer learns steady-state application RTT.
	if mode == wire {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, peers := range [][2]*session.Link{{f.a, f.b}, {f.b, f.a}} {
			if err := peers[0].Tx([]byte{0}, true); err != nil {
				return err
			}
			packet, err := peers[1].Next(ctx)
			if err != nil || len(packet.Data) != 1 || packet.Data[0] != 0 {
				return errors.New("WireGuard preflight")
			}
		}
	}
	f.ab.shape(lag)
	f.ba.shape(lag)
	defer f.ab.finish()
	defer f.ba.finish()
	type arrival struct {
		seq uint64
		ns  int64
	}
	events := make(chan arrival, 32)
	errs := make(chan error, 2)
	rx := new(session.Receiver)
	var copies session.Merger
	applied := make(chan time.Time, 1)
	go func() {
		for {
			p, e := f.b.Next(context.Background())
			if e != nil {
				errs <- e
				return
			}
			x, e := session.Decode(p.Data)
			if e != nil || p.Fast != (fastLane(mode, x.Kind) || x.Kind == session.Mirror) {
				errs <- session.Malformed
				return
			}
			if (repeat || label == matchQUIC || label == matchWG) && x.Seq == 20 && rx.Snapshot().Confirmed == 20 {
				continue
			}
			ok, ack, e := copies.Receive(rx, p.Data, x, x.Kind == session.Preview || x.Kind == session.Mirror, false)
			if e != nil {
				errs <- e
				return
			}
			if ok {
				events <- arrival{x.Seq, session.TickNS()}
			}
			if ack {
				if e = f.b.Send(session.Record{Kind: x.Kind | session.Reply, Seq: x.Seq}, p.Fast); e != nil {
					errs <- e
					return
				}
			}
		}
	}()
	body := make([]byte, 245)
	rtt, e := sample(f, mode, 1, session.Commit, body)
	if e != nil {
		return e
	}
	<-events
	f.a.Timer.Observe(time.Duration(rtt))
	receipts := make(chan arrival, 18)
	time.Sleep(24 * time.Millisecond)
	go func() {
		for {
			p, e := f.a.Next(context.Background())
			if e != nil {
				return
			}
			a, e := session.Decode(p.Data)
			if e != nil || a.Kind&session.Reply == 0 {
				errs <- session.Malformed
				return
			}
			if a.Seq >= 2 && a.Seq <= 19 {
				select {
				case receipts <- arrival{a.Seq, session.TickNS()}:
				default:
				}
			}
			if a.Seq == 20 {
				select {
				case applied <- time.Now():
				default:
				}
			}
		}
	}()
	var sentNS [21]int64
	t0 := session.TickNS()
	f.ab.blackOut(off)
	for seq := uint64(2); seq <= 19; seq++ {
		sentNS[seq] = session.TickNS()
		if e = f.a.Send(session.Record{Kind: session.Preview, Seq: seq, Body: body}, fastLane(mode, session.Preview)); e != nil {
			return e
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Allow a quiet interval so delayed ordered records can catch up.
	time.Sleep(max(100*time.Millisecond, 2*lag+25*time.Millisecond))
	dropped := f.ab.dropped.Load()
	var first, last int64 = -1, -1
	var shown, old int
	var fresh int64 = -1
	for len(events) > 0 {
		ev := <-events
		if trace != nil {
			trace.Points = append(trace.Points, arrivalPoint{ev.seq, time.Duration(sentNS[ev.seq] - t0).Microseconds(), time.Duration(ev.ns - t0).Microseconds()})
		}
		if time.Duration(sentNS[ev.seq]-t0) >= off && fresh < 0 {
			fresh = time.Duration(ev.ns - t0).Microseconds()
		}
		if time.Duration(ev.ns-sentNS[ev.seq]) > lag+15*time.Millisecond {
			old++
		}
		if ev.seq == 19 {
			last = time.Duration(ev.ns - t0).Microseconds()
		}
		if first < 0 {
			first = time.Duration(ev.ns - t0).Microseconds()
		}
		shown++
	}
	for len(receipts) > 0 {
		a := <-receipts
		f.a.Timer.Observe(time.Duration(a.ns - sentNS[a.seq]))
	}
	plan := f.a.Timer.Plan()
	reserve := f.a.Timer.RTT()
	if label == legacy {
		d := session.RepairAfter(time.Duration(rtt))
		plan = [session.RepairBudget]time.Duration{d, d, d}
		reserve = 0
	}
	t1 := time.Now()
	t1ns := session.TickNS()
	f.ab.blackOut(off)
	if e = f.a.Send(session.Record{Kind: session.Commit, Seq: 20, Body: body}, fastLane(mode, session.Commit)); e != nil {
		return e
	}
	delay := plan[0]
	extra := 0
	if adaptive {
	retry:
		for extra < session.RepairBudget {
			interval := plan[extra]
			if time.Since(t1)+interval+reserve >= 450*time.Millisecond {
				break
			}
			select {
			case <-applied:
				break retry
			case <-time.After(interval):
				if time.Since(t1)+reserve < 450*time.Millisecond {
					k := byte(session.Commit)
					if mode == kite {
						k = session.Mirror
					}
					if e = f.a.Send(session.Record{Kind: k, Seq: 20, Body: body}, true); e != nil {
						return e
					}
					extra++
				} else {
					break retry
				}
			}
		}
	}
	if repeat {
		extra = 1
		time.Sleep(55 * time.Millisecond)
		if e = f.a.Send(session.Record{Kind: session.Commit, Seq: 20, Body: body}, true); e != nil {
			return e
		}
	}
	timer := time.NewTimer(time.Until(t1.Add(450 * time.Millisecond)))
	defer timer.Stop()
	var final int64 = -1
wait:
	for {
		select {
		case ev := <-events:
			if ev.seq == 20 && time.Duration(ev.ns-t1ns) <= 450*time.Millisecond {
				final = time.Duration(ev.ns - t1ns).Microseconds()
				break wait
			}
		case e := <-errs:
			return e
		case <-timer.C:
			break wait
		}
	}
	if !f.ab.check() || !f.ba.check() {
		return errors.New("emulated link queue or send failure")
	}
	mode = label
	if repeat {
		mode += " +repeat"
	}
	if trace != nil {
		trace.Mode = mode
		trace.Extra = extra
		trace.RepairUS = delay.Microseconds()
		trace.FirstUS, trace.SavedUS, trace.Aged = fresh, final, old
		trace.MotionDrops, trace.FinalDrops = dropped, f.ab.dropped.Load()-dropped
		trace.Profile = "Noise IKpsk2, no added PSK"
		if mode == channels {
			trace.Profile = "WebRTC DTLS/SCTP"
		}
		if f.a.Secure.Version != 0 {
			trace.Profile = session.ReportTLS(f.a)
		}
	}
	out.add(run, mode, dropped, shown, first, last, f.ab.dropped.Load()-dropped, final, func() uint64 {
		if final < 0 {
			return 1
		}
		return 20
	}(), lag.Milliseconds(), fresh, old, extra, delay.Microseconds(), rtt)
	return nil
}
func benchmark(dir string) error {
	if e := os.Mkdir(dir, 0755); e != nil {
		return e
	}
	if e := session.InitEngine(); e != nil {
		return e
	}
	run, e := newRunner()
	if e != nil {
		return e
	}
	var times, loss table
	times.add("round", "mode", "record_type", "wire_record_bytes", "phase", "sample", "elapsed_ns", "cold_udp_payload_bytes", "negotiated")
	loss.add("round", "mode", "initial_udp_drops", "moves_shown_before_release", "first_shown_us", "move19_us", "terminal_udp_drops", "release_seen_us", "last_confirmed", "delay_each_way_ms", "first_post_gap_us", "aged_moves", "extra_send", "candidate_timer_us", "primer_rtt_ns")
	rng := rand.New(rand.NewPCG(311, 2026))
	modes := []string{stream, edStream, datagram, kite, "Kite preview", wire, tcpPath}
	// The raw and Kite comparisons use the same wire size and 11-byte reply.
	for batch := 1; batch <= 12; batch++ {
		for _, size := range []int{64, 768} {
			rng.Shuffle(len(modes), func(i, j int) { modes[i], modes[j] = modes[j], modes[i] })
			for _, mode := range modes {
				k := byte(session.Commit)
				if mode == "Kite preview" {
					mode = kite
					k = session.Preview
				}
				if mode == datagram || mode == wire {
					k = session.Preview
				}
				if e = runLatency(run, mode, batch, size, k, &times); e != nil {
					return fmt.Errorf("%s latency batch %d: %w", mode, batch, e)
				}
			}
		}
		fmt.Println("Latency round", batch, "/ 12")
	}
	if e = times.save(dir, "latency.csv"); e != nil {
		return e
	}
	paths := []string{stream, datagram, wire, kite, plain, matchQUIC, matchWG, "repeatWG", "repeatQUIC"}
	for batch := 1; batch <= 12; batch++ {
		rng.Shuffle(len(paths), func(i, j int) { paths[i], paths[j] = paths[j], paths[i] })
		for _, path := range paths {
			repeat := path == "repeatWG" || path == "repeatQUIC"
			if path == "repeatWG" {
				path = wire
			} else if path == "repeatQUIC" {
				path = datagram
			}
			for _, lag := range []time.Duration{0, 10 * time.Millisecond} {
				if e = disruption(run, path, batch, lag, repeat, 24*time.Millisecond, nil, &loss); e != nil {
					return fmt.Errorf("%s interruption: %w", path, e)
				}
			}
		}
		fmt.Println("Interruption round", batch, "/ 12")
	}
	return loss.save(dir, "interruption.csv")
}
