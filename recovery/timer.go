// Package recovery schedules at most three optional copies of an in-flight
// commit. A Timer belongs to a single writer on a single path.
package recovery

import "time"

const Budget = 3

type Timer struct {
	mean, deviation time.Duration
}

// Observe takes an unambiguous, positive application receipt time.
// The smoothing constants follow RFC 9002 section 5.3. The delay rule below
// is specific to Kite, independent of the transport's PTO and congestion control.
func (t *Timer) Observe(sample time.Duration) {
	if sample <= 0 || sample > time.Minute {
		return
	}
	if t.mean == 0 {
		t.mean, t.deviation = sample, sample/2
		return
	}
	delta := t.mean - sample
	if delta < 0 {
		delta = -delta
	}
	t.deviation = (3*t.deviation + delta) / 4
	t.mean = (7*t.mean + sample) / 8
}

// Plan returns intervals, not absolute times. The last copy spreads the
// remaining budget across a longer interruption. A caller with a deadline
// must also leave room for a receipt.
func (t Timer) Plan() [Budget]time.Duration {
	d := 100 * time.Millisecond
	if t.mean > 0 {
		d = max(12*time.Millisecond, t.mean+max(t.mean/8, 2*t.deviation))
	}
	return [Budget]time.Duration{d, d + d/2, d * 4}
}

func (t Timer) RTT() time.Duration { return t.mean }
