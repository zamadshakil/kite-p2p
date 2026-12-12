package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// The same workload as the batch measurement, with independent clocks for
// each local pair. Live rounds share CPU time and cannot replace batch data.
type arrivalPoint struct {
	Revision       uint64
	SentUS, SeenUS int64
}
type raceRow struct {
	Extra                   int
	RepairUS                int64
	Mode, Profile           string
	Points                  []arrivalPoint
	FirstUS, SavedUS        int64
	Aged                    int
	MotionDrops, FinalDrops int64
}
type raceRound struct {
	Round, LagMS, GapMS int
	Rows                [9]raceRow
}

func (d *desk) compare(w http.ResponseWriter, r *http.Request, m move) {
	if (m.GapMS != 0 && m.GapMS != 24 && m.GapMS != 75 && m.GapMS != 43 && m.GapMS != 110) || (m.LagMS != 0 && m.LagMS != 10 && m.LagMS != 30) {
		http.Error(w, "unknown condition", 400)
		return
	}
	if !d.busy.CompareAndSwap(false, true) {
		http.Error(w, "A comparison is running. Try again when it finishes.", 409)
		return
	}
	defer d.busy.Store(false)
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	modes := [9]string{kite, stream, datagram, wire, datagram, wire, plain, matchQUIC, matchWG}
	for i := 1; i <= 3; i++ {
		if r.Context().Err() != nil {
			return
		}
		rr := raceRound{Round: i, LagMS: m.LagMS, GapMS: m.GapMS}
		var wg sync.WaitGroup
		var errs [9]error
		for n, mode := range modes {
			wg.Go(func() {
				var unused table
				errs[n] = disruption(d.r, mode, i, time.Duration(m.LagMS)*time.Millisecond, n == 4 || n == 5, time.Duration(m.GapMS)*time.Millisecond, &rr.Rows[n], &unused)
			})
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				_ = enc.Encode(map[string]string{"Error": "A local pair stopped. Run the comparison again."})
				return
			}
		}
		if enc.Encode(rr) != nil {
			return
		}
		_ = http.NewResponseController(w).Flush()
	}
}
