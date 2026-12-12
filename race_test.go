package main

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRace(t *testing.T) {
	r, err := newRunner()
	if err != nil {
		t.Fatal(err)
	}
	d := desk{r: r}
	req := httptest.NewRequest("POST", "http://127.0.0.1:4444/local", strings.NewReader(""))
	w := httptest.NewRecorder()
	d.compare(w, req, move{Compare: true, GapMS: 1234})
	if w.Code != 400 {
		t.Fatal("gap")
	}
	d.busy.Store(true)
	w = httptest.NewRecorder()
	d.compare(w, req, move{Compare: true})
	if w.Code != 409 {
		t.Fatal("only one run")
	}
	d.busy.Store(false)
	w = httptest.NewRecorder()
	d.compare(w, req, move{Compare: true, GapMS: 24, LagMS: 10})
	dec := json.NewDecoder(w.Body)
	for i := 1; i <= 3; i++ {
		var v raceRound
		if err := dec.Decode(&v); err != nil || v.Round != i || v.GapMS != 24 || v.LagMS != 10 {
			t.Fatal(i, err, v)
		}
		for _, row := range v.Rows {
			if row.Mode == "" || row.Profile == "" || len(row.Points) > 18 {
				t.Fatal(row)
			}
			for _, p := range row.Points {
				if p.SentUS > p.SeenUS || p.Revision < 2 || p.Revision > 19 {
					t.Fatal(p)
				}
			}
		}
	}
	if dec.Decode(&raceRound{}) != io.EOF {
		t.Fatal("round count")
	}
}
