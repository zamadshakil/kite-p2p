package kite

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	}
	if e = json.Unmarshal(b, &spec); e != nil || spec.ALPN != alpn || len(spec.Valid) != 6 || len(spec.Invalid) < 5 || len(spec.Trace) != 7 {
		t.Fatal(e)
	}
	for _, item := range spec.Valid {
		p, err := hex.DecodeString(item.Wire)
		r, e := decode(p)
		if err != nil || e != nil || fmt.Sprintf("%02x", r.Kind) != item.Kind || strconv.FormatUint(r.Seq, 10) != item.Revision || hex.EncodeToString(r.Body) != item.Payload {
			t.Fatal(item)
		}
		q, err := r.encode()
		if err != nil || hex.EncodeToString(q) != item.Wire {
			t.Fatal(item)
		}
	}
	for _, v := range spec.Invalid {
		p, err := hex.DecodeString(v)
		if err != nil {
			t.Fatal(v)
		}
		if _, err = decode(p); err == nil {
			t.Fatal("bad frame accepted", v)
		}
	}
	var m merger
	var rx receiver
	for _, row := range spec.Trace {
		k, _ := strconv.ParseUint(row[0].(string), 16, 8)
		n, _ := strconv.ParseUint(row[1].(string), 10, 64)
		payload, _ := hex.DecodeString(row[2].(string))
		r := record{byte(k), n, payload}
		frame, err := r.encode()
		if err != nil {
			t.Fatal(err)
		}
		_, ack, err := m.receive(&rx, frame, r, r.Kind != commit, false)
		state := rx.snapshot()
		got := "-"
		if ack {
			got = fmt.Sprintf("%02x", r.Kind|reply)
		}
		if err != nil || state.Shown != uint64(row[3].(float64)) || state.Confirmed != uint64(row[4].(float64)) || row[5] != got {
			t.Fatal(row, err, got, state)
		}
	}
}
