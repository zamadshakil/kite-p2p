package kite

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/zamadshakil/kite-p2p/internal/session"
)

func TestPublishedVectors(t *testing.T) {
	b, e := os.ReadFile("docs/vectors.json")
	if e != nil {
		t.Fatal(e)
	}
	var spec struct {
		ALPN    string
		Valid   []struct{ Kind, Revision, Payload, Wire string }
		Invalid []string
		Trace   [][]any
		Cases   []struct {
			Name, Transport string
			Rows            [][]any
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber() // Trace frontiers must round-trip the entire uint64 range.
	if e = decoder.Decode(&spec); e != nil || spec.ALPN != session.Alpn || len(spec.Valid) < 6 || len(spec.Invalid) < 5 || len(spec.Trace) < 7 || len(spec.Cases) < 9 {
		t.Fatal(e)
	}
	for _, item := range spec.Valid {
		p, err := hex.DecodeString(item.Wire)
		r, e := session.Decode(p)
		if err != nil || e != nil || fmt.Sprintf("%02x", r.Kind) != item.Kind || strconv.FormatUint(r.Seq, 10) != item.Revision || hex.EncodeToString(r.Body) != item.Payload {
			t.Fatal(item)
		}
		q, err := r.Encode()
		if err != nil || hex.EncodeToString(q) != item.Wire {
			t.Fatal(item)
		}
	}
	for _, v := range spec.Invalid {
		p, err := hex.DecodeString(v)
		if err != nil {
			t.Fatal(v)
		}
		if _, err = session.Decode(p); err == nil {
			t.Fatal("bad frame accepted", v)
		}
	}
	checkTrace(t, false, spec.Trace)
	for _, c := range spec.Cases {
		t.Run(c.Name, func(t *testing.T) { checkTrace(t, c.Transport == "tcp", c.Rows) })
	}
}
func checkTrace(t *testing.T, tcp bool, rows [][]any) {
	t.Helper()
	var m session.Merger
	var rx session.Receiver
	for _, row := range rows {
		k, kindErr := strconv.ParseUint(row[0].(string), 16, 8)
		n, revisionErr := strconv.ParseUint(row[1].(string), 10, 64)
		payload, payloadErr := hex.DecodeString(row[2].(string))
		shown, shownErr := strconv.ParseUint(row[3].(json.Number).String(), 10, 64)
		confirmed, confirmedErr := strconv.ParseUint(row[4].(json.Number).String(), 10, 64)
		if kindErr != nil || revisionErr != nil || payloadErr != nil || shownErr != nil || confirmedErr != nil {
			t.Fatalf("invalid vector row %v: %v, %v, %v, %v, %v", row, kindErr, revisionErr, payloadErr, shownErr, confirmedErr)
		}
		r := session.Record{Kind: byte(k), Seq: n, Body: payload}
		frame, err := r.Encode()
		if err != nil {
			t.Fatal(err)
		}
		fast := r.Kind != session.Commit
		if len(row) > 6 {
			fast = row[6] == "datagram"
		}
		old, before := m, rx.Snapshot()
		_, ack, err := m.Receive(&rx, frame, r, fast, tcp)
		if row[5] == "error" {
			if err == nil || ack || m != old || before != rx.Snapshot() {
				t.Fatal("failed transition changed state", row)
			}
			continue
		}
		state := rx.Snapshot()
		got := "-"
		if ack {
			got = fmt.Sprintf("%02x", r.Kind|session.Reply)
		}
		if err != nil || state.Shown != shown || state.Confirmed != confirmed || row[5] != got {
			t.Fatal(row, err, got, state)
		}
	}
}
