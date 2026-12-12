package kite

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"sync"
	"time"
)

const resumeALPN = "kite-lab/2r"
const ticketLife = 2 * time.Minute

// Each server profile is bound to one leaf pair and one transport. Keep a
// single opaque, consumable handle in memory. TLS still validates the binder,
// requires fresh hybrid key agreement and checks the cached verified chain.
type ticketVault struct {
	mu      sync.Mutex
	handle  [32]byte
	state   *tls.SessionState
	expires time.Time
}

func (v *ticketVault) issue(cs tls.ConnectionState, s *tls.SessionState) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	rand.Read(v.handle[:])
	s.EarlyData = false
	v.state = s
	if !cs.DidResume {
		v.expires = time.Now().Add(ticketLife)
	}
	return bytes.Clone(v.handle[:]), nil
}
func (v *ticketVault) take(h []byte, _ tls.ConnectionState) (*tls.SessionState, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.state == nil || !bytes.Equal(v.handle[:], h) {
		return nil, nil
	}
	s := v.state
	v.state = nil
	if !time.Now().Before(v.expires) {
		return nil, nil
	}
	return s, nil
}
