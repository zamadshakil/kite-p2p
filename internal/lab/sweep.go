package lab

import (
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"math/rand/v2"
	"os"
	"time"
)

// A separate randomized block study with the same delay in both directions.
func sweep(dir string) error {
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
	var data table
	data.add("round", "mode", "initial_udp_drops", "moves_shown_before_release", "first_shown_us", "move19_us", "terminal_udp_drops", "release_seen_us", "last_confirmed", "delay_each_way_ms", "first_post_gap_us", "aged_moves", "extra_send", "candidate_timer_us", "primer_rtt_ns", "gap_ms")
	type trial struct {
		mode   string
		repeat bool
		gap    int
	}
	var plan []trial
	for _, gap := range []int{0, 12, 24, 43, 75, 110} {
		for n, mode := range []string{stream, datagram, wire, kite, datagram, wire, plain, matchQUIC, matchWG} {
			plan = append(plan, trial{mode, n == 4 || n == 5, gap})
		}
	}
	rng := rand.New(rand.NewPCG(312, 2026))
	for batch := 1; batch <= 12; batch++ {
		rng.Shuffle(len(plan), func(i, j int) { plan[i], plan[j] = plan[j], plan[i] })
		for _, v := range plan {
			if e = disruption(r, v.mode, batch, 10*time.Millisecond, v.repeat, time.Duration(v.gap)*time.Millisecond, nil, &data); e != nil {
				return e
			}
			data[len(data)-1] = append(data[len(data)-1], fmt.Sprint(v.gap))
		}
		fmt.Println("Sweep", batch, "/ 12")
	}
	return data.save(dir, "sweep.csv")
}
