package kite

import (
	"github.com/zamadshakil/kite-p2p/internal/session"
	"net/netip"
)

var loop = netip.MustParseAddr("127.0.0.1")

type testIdentities struct{ pq [2]session.Identity }

func newRunner() (*testIdentities, error) {
	r := new(testIdentities)
	for i := range r.pq {
		a, err := session.MakeID(false)
		if err != nil {
			return nil, err
		}
		r.pq[i] = a
	}
	return r, nil
}
