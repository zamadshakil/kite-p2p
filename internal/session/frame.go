package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	Preview byte = 1
	Commit  byte = 2
	Mirror  byte = 0x42
	Reply   byte = 0x80
	Head         = 11
	MaxBody      = 900
)

// ErrInvalidRecord indicates invalid framing, lane or state.
var ErrInvalidRecord = errors.New("invalid Kite record")
var Malformed = ErrInvalidRecord

type Record struct {
	Kind byte
	Seq  uint64
	Body []byte
}

func (r Record) Encode() ([]byte, error) {
	if r.Seq == 0 || len(r.Body) > MaxBody || (r.Kind != Preview && r.Kind != Commit && r.Kind != Preview|Reply && r.Kind != Commit|Reply && r.Kind != Mirror && r.Kind != Mirror|Reply) ||
		((r.Kind&Reply == 0) != (len(r.Body) > 0)) {
		return nil, Malformed
	}
	b := make([]byte, Head+len(r.Body))
	b[0] = r.Kind
	binary.BigEndian.PutUint64(b[1:9], r.Seq)
	binary.BigEndian.PutUint16(b[9:11], uint16(len(r.Body)))
	copy(b[Head:], r.Body)
	return b, nil
}
func Decode(b []byte) (Record, error) {
	if len(b) < Head || len(b) > MaxBody+Head || int(binary.BigEndian.Uint16(b[9:11])) != len(b)-Head {
		return Record{}, Malformed
	}
	r := Record{b[0], binary.BigEndian.Uint64(b[1:9]), b[Head:]}
	if r.Seq == 0 || (r.Kind != Preview && r.Kind != Commit && r.Kind != Preview|Reply && r.Kind != Commit|Reply && r.Kind != Mirror && r.Kind != Mirror|Reply) ||
		((r.Kind&Reply == 0) != (len(r.Body) > 0)) {
		return Record{}, Malformed
	}
	return r, nil
}
func ReadFrame(rd io.Reader) ([]byte, error) {
	var h [Head]byte
	if n, e := io.ReadFull(rd, h[:]); e != nil {
		if n > 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, e
	}
	n := int(binary.BigEndian.Uint16(h[9:]))
	if n > MaxBody {
		return nil, Malformed
	}
	p := make([]byte, n+Head)
	copy(p, h[:])
	_, e := io.ReadFull(rd, p[Head:])
	if e != nil && n != 0 {
		e = io.ErrUnexpectedEOF
	}
	return p, e
}

// State belongs to ONE authenticated connection, one writer, one object.
// A checkpoint can advance the committed state behind a newer live preview.
type View = Snapshot

// Snapshot owns immutable bytes. Shown can lead Confirmed after a preview.
type Snapshot struct {
	Shown     uint64
	Value     string
	Confirmed uint64
	Saved     string
	Skipped   uint64
}
type Receiver struct {
	Accept func(Snapshot) error
	mu     sync.Mutex
	v      View
}

func (s *Receiver) Snapshot() View { s.mu.Lock(); defer s.mu.Unlock(); return s.v }
func (s *Receiver) Apply(r Record) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Kind != Preview && r.Kind != Commit || r.Seq == 0 || len(r.Body) == 0 || len(r.Body) > MaxBody {
		return false, Malformed
	}
	if r.Kind == Commit {
		if r.Seq <= s.v.Confirmed || r.Seq == s.v.Shown {
			return false, fmt.Errorf("revision conflict at %d", r.Seq)
		}
		s.v.Confirmed, s.v.Saved = r.Seq, string(r.Body)
	}
	if r.Seq > s.v.Shown {
		s.v.Shown, s.v.Value = r.Seq, string(r.Body)
		return true, nil
	}
	if r.Kind == Preview {
		s.v.Skipped++
	}
	return r.Kind == Commit, nil
}
