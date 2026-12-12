package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	preview byte = 1
	commit  byte = 2
	mirror  byte = 0x42
	reply   byte = 0x80
	head         = 11
	maxBody      = 900
)

var malformed = errors.New("invalid Kite record")

type record struct {
	Kind byte
	Seq  uint64
	Body []byte
}

func (r record) encode() ([]byte, error) {
	if r.Seq == 0 || len(r.Body) > maxBody || (r.Kind != preview && r.Kind != commit && r.Kind != preview|reply && r.Kind != commit|reply && r.Kind != mirror && r.Kind != mirror|reply) ||
		((r.Kind&reply == 0) != (len(r.Body) > 0)) {
		return nil, malformed
	}
	b := make([]byte, head+len(r.Body))
	b[0] = r.Kind
	binary.BigEndian.PutUint64(b[1:9], r.Seq)
	binary.BigEndian.PutUint16(b[9:11], uint16(len(r.Body)))
	copy(b[head:], r.Body)
	return b, nil
}
func decode(b []byte) (record, error) {
	if len(b) < head || len(b) > maxBody+head || int(binary.BigEndian.Uint16(b[9:11])) != len(b)-head {
		return record{}, malformed
	}
	r := record{b[0], binary.BigEndian.Uint64(b[1:9]), b[head:]}
	if r.Seq == 0 || (r.Kind != preview && r.Kind != commit && r.Kind != preview|reply && r.Kind != commit|reply && r.Kind != mirror && r.Kind != mirror|reply) ||
		((r.Kind&reply == 0) != (len(r.Body) > 0)) {
		return record{}, malformed
	}
	return r, nil
}
func readFrame(rd io.Reader) ([]byte, error) {
	var h [head]byte
	if _, e := io.ReadFull(rd, h[:]); e != nil {
		return nil, e
	}
	n := int(binary.BigEndian.Uint16(h[9:]))
	if n > maxBody {
		return nil, malformed
	}
	p := make([]byte, n+head)
	copy(p, h[:])
	_, e := io.ReadFull(rd, p[head:])
	return p, e
}

// State belongs to ONE authenticated connection, one writer, one object.
// A checkpoint can advance the committed state behind a newer live preview.
type view struct {
	Shown     uint64
	Value     string
	Confirmed uint64
	Saved     string
	Skipped   uint64
}
type receiver struct {
	mu sync.Mutex
	v  view
}

func (s *receiver) snapshot() view { s.mu.Lock(); defer s.mu.Unlock(); return s.v }
func (s *receiver) apply(r record) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Kind != preview && r.Kind != commit || r.Seq == 0 || len(r.Body) == 0 || len(r.Body) > maxBody {
		return false, malformed
	}
	if r.Kind == commit {
		if r.Seq <= s.v.Confirmed || r.Seq == s.v.Shown {
			return false, fmt.Errorf("revision conflict at %d", r.Seq)
		}
		s.v.Confirmed, s.v.Saved = r.Seq, string(r.Body)
	}
	if r.Seq > s.v.Shown {
		s.v.Shown, s.v.Value = r.Seq, string(r.Body)
		return true, nil
	}
	if r.Kind == preview {
		s.v.Skipped++
	}
	return r.Kind == commit, nil
}
