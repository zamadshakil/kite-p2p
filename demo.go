package kite

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/quic-go/quic-go"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

func cleanExit(e error) bool {
	var q *quic.ApplicationError
	return errors.As(e, &q) && q.ErrorCode == 0
}

//go:embed lab/live.html
var dashboard []byte

//go:embed results/baseline/summary.json
var report []byte

//go:embed results/v02/dashboard.json
var measurements []byte

//go:embed lab/measurements.js
var measurementScript []byte

//go:embed lab/measurements.css
var measurementStyle []byte

//go:embed lab/desk.css
var styles []byte

//go:embed lab/desk.js
var behavior []byte

//go:embed lab/fonts/manrope.woff2
var font []byte

var livePage = func() []byte {
	page := bytes.Replace(dashboard, []byte("/*STYLE*/"), styles, 1)
	page = bytes.Replace(page, []byte("/*SCRIPT*/"), behavior, 1)
	page = bytes.Replace(page, []byte("KITE_ARCHIVE"), report, 1)
	page = bytes.Replace(page, []byte("/*MEASUREMENTS*/"), measurementScript, 1)
	page = bytes.Replace(page, []byte("/*PLOTS*/"), measurementStyle, 1)
	page = bytes.Replace(page, []byte("KITE_RESULTS"), measurements, 1)
	return bytes.Replace(page, []byte("FONT_DATA"), []byte(base64.StdEncoding.EncodeToString(font)), 1)
}()

type move struct {
	X, Y              int
	Compare           bool
	Setup             bool
	LagMS, GapMS      int
	Final, Gap, Reset bool
}
type readout struct {
	State           view
	Profile         string
	Sequence, Drops uint64
	Ack             bool
	ElapsedUS       int64
	Mirrored        bool
}
type desk struct {
	busy atomic.Bool
	mu   sync.Mutex
	r    *runner
	f    *fixture
	rx   *receiver
	seq  uint64
	last time.Time
}

func (d *desk) step(m move) (readout, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m.X < 0 || m.Y < 0 || m.X > 1000 || m.Y > 1000 {
		return readout{}, malformed
	}
	if d.f == nil || m.Reset || time.Since(d.last) > 45*time.Second {
		if d.f != nil {
			d.f.close()
			d.f = nil
		}
		f, e := d.r.pair(kite)
		if e != nil {
			return readout{}, e
		}
		d.f = f
		d.rx = new(receiver)
		d.seq = 0
		go consume(f.b, false, d.rx, nil)
	}
	d.last = time.Now()
	f := d.f
	d.seq++
	kind := byte(preview)
	limit := 150 * time.Millisecond
	if m.Final {
		kind = commit
		limit = 3 * time.Second
	}
	if m.Gap && m.Final {
		f.ab.blackOut(65 * time.Millisecond)
	}
	t := tickNS()
	_, mirrored, e := exchange(f.a, record{kind, d.seq, []byte(fmt.Sprintf("%d,%d", m.X, m.Y))}, false, limit)
	if e != nil && !errors.Is(e, context.DeadlineExceeded) {
		return readout{}, e
	}
	result := readout{d.rx.snapshot(), reportTLS(f.a), d.seq, uint64(f.ab.dropped.Load()), e == nil, (tickNS() - t) / 1000, mirrored}
	if m.Final && e != nil {
		f.close()
		d.f = nil
	}
	return result, nil
}
func (d *desk) handler(host, path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; img-src data:; font-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != host || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(livePage)
			return
		}
		if r.Method != "POST" || r.Header.Get("Origin") != "http://"+host || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "local session required", 403)
			return
		}
		var m move
		r.Body = http.MaxBytesReader(w, r.Body, 384)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&m) != nil {
			http.Error(w, "invalid point", 400)
			return
		}
		if m.Setup {
			if !d.busy.CompareAndSwap(false, true) {
				http.Error(w, "Wait for the current comparison to finish.", 409)
				return
			}
			defer d.busy.Store(false)
			rows, e := d.r.setupStudy(r.Context(), 6)
			if e != nil {
				http.Error(w, "Connection test stopped.", 500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(rows[1:])
			return
		}
		if m.Compare {
			d.compare(w, r, m)
			return
		}
		state, e := d.step(m)
		if e != nil {
			http.Error(w, "connection ended, reset the pair", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(state)
	}
}
func demo() error {
	r, e := newRunner()
	if e != nil {
		return e
	}
	d := &desk{r: r}
	s, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	host := s.Addr().String()
	path := "/" + rand.Text()
	srv := &http.Server{Handler: d.handler(host, path), ReadTimeout: 5 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	fmt.Printf("Kite local lab. Open this URL. Press Ctrl+C here to stop.\nhttp://%s%s\n", host, path)
	return srv.Serve(s)
}
