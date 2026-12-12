package kite

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/session"
	"os"
	"strconv"
	"testing"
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
	if e = json.Unmarshal(b, &spec); e != nil || spec.ALPN != session.Alpn || len(spec.Valid) < 6 || len(spec.Invalid) < 5 || len(spec.Trace) < 7 || len(spec.Cases) < 9 {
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
		k, _ := strconv.ParseUint(row[0].(string), 16, 8)
		n, _ := strconv.ParseUint(row[1].(string), 10, 64)
		payload, _ := hex.DecodeString(row[2].(string))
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
		if err != nil || state.Shown != uint64(row[3].(float64)) || state.Confirmed != uint64(row[4].(float64)) || row[5] != got {
			t.Fatal(row, err, got, state)
		}
	}
}
