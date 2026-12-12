package recovery

import (
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	var x Timer
	if x.Plan()[0] != 100*time.Millisecond {
		t.Fatal(x)
	}
	for i := 0; i < 30; i++ {
		x.Observe(20 * time.Millisecond)
	}
	if x.Plan()[0] != 25000*time.Microsecond {
		t.Fatal(x)
	}
	x.Observe(60 * time.Millisecond)
	if x.RTT() != 25*time.Millisecond || x.Plan()[0] < 45*time.Millisecond {
		t.Fatal(x)
	}
	prev := x
	x.Observe(-1)
	x.Observe(2 * time.Minute)
	if x != prev {
		t.Fatal("invalid sample accepted")
	}
	for i := 0; i < 60; i++ {
		x.Observe(time.Millisecond)
	}
	if x.Plan() != [3]time.Duration{25 * time.Millisecond, 25 * time.Millisecond, 31250 * time.Microsecond} {
		t.Fatal(x.Plan())
	}
}
