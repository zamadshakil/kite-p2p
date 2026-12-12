package lab

import (
	"testing"
	"time"
)

func TestResetControl(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	var row raceRow
	var raw table
	if e = disruption(r, reset, 1, 5*time.Millisecond, false, 35*time.Millisecond, &row, &raw); e != nil {
		t.Fatal(e)
	}
	if row.Mode != reset || row.Extra != 0 || row.SavedUS < 0 || row.FinalDrops == 0 {
		t.Fatal(row)
	}
}
