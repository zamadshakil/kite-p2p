package lab

import (
	"os"
	"time"
)

// Half the TCP connect interval after name lookup, rounded to microseconds.
// Recomputed by lab/controls.py from the published HTTPS trace. No requests
// leave loopback when running this experiment.
var sampledLagUS = []int{64340, 68963, 87474, 109957, 63633, 65740, 63359, 61447, 70206, 69992, 67464, 66708}

func controls(dir string) error {
	return measurePolicies(dir, []string{kite, reset, stream, matchQUIC, matchWG}, "controls.csv")
}
func measurePolicies(dir string, modes []string, filename string) error {
	if e := os.Mkdir(dir, 0755); e != nil {
		return e
	}
	runner, e := newRunner()
	if e != nil {
		return e
	}
	var out table
	out.add("series", "pair", "mode", "lag_us", "gap_ms", "fresh_us", "final_us", "shown", "repairs", "motion_drops", "final_drops", "primer_rtt_ns")
	trial := func(series string, pair, lag, gap int) error {
		for i := range modes {
			mode := modes[(pair+i+gap)%len(modes)]
			var row raceRow
			var raw table
			if e := disruption(runner, mode, pair, time.Duration(lag)*time.Microsecond, false, time.Duration(gap)*time.Millisecond, &row, &raw); e != nil {
				return e
			}
			out.add(series, pair, mode, lag, gap, row.FirstUS, row.SavedUS, raw[0][3], row.Extra, row.MotionDrops, row.FinalDrops, raw[0][14])
		}
		return nil
	}
	for i := 1; i <= 8; i++ {
		for _, gap := range []int{15, 35, 60, 90, 140} {
			if e := trial("later", i, 5000, gap); e != nil {
				return e
			}
		}
	}
	for i, lag := range sampledLagUS {
		for _, gap := range []int{0, 75} {
			if e := trial("trace-delay", i+1, lag, gap); e != nil {
				return e
			}
		}
	}
	return out.save(dir, filename)
}
