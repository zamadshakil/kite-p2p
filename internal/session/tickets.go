package session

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
type TicketVault struct {
	mu      sync.Mutex
	handle  [32]byte
	state   *tls.SessionState
	Expires time.Time
}

// Each TLS handshake owns its own inherited deadline. A concurrent full
// handshake must never extend another handshake's resumption lineage.
func (v *TicketVault) Bind(cfg *tls.Config) {
	var inherited time.Time
	cfg.UnwrapSession = func(h []byte, _ tls.ConnectionState) (*tls.SessionState, error) {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.state == nil || !bytes.Equal(h, v.handle[:]) {
			return nil, nil
		}
		s := v.state
		v.state = nil
		if !time.Now().Before(v.Expires) {
			return nil, nil
		}
		inherited = v.Expires
		return s, nil
	}
	cfg.WrapSession = func(cs tls.ConnectionState, s *tls.SessionState) ([]byte, error) {
		v.mu.Lock()
		defer v.mu.Unlock()
		var h [32]byte
		rand.Read(h[:])
		s.EarlyData = false
		expires := time.Now().Add(ticketLife)
		if cs.DidResume {
			expires = inherited
			if !time.Now().Before(expires) {
				return h[:], nil
			}
		}
		v.state, v.handle, v.Expires = s, h, expires
		return h[:], nil
	}
}
