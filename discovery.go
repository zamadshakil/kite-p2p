package kite

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
)

// Route pins the local interface and the one IPv4 address approved to
// supply the remote ICE candidate. TURN is optional and relay-only.
// For a relayed session, Allowed is the other peer's relay IP.
type Route struct {
	Local, Allowed     netip.Addr
	TURN               netip.AddrPort
	Username, Password string
	network            transport.Net // In-memory test network, nil on real routes.
}

const signalSize = 8192
const inviteLife = 2 * time.Minute

var errInvite = errors.New("invalid, expired or unauthorized Kite invitation")
var domain = &mldsa.Options{Context: "kite-lab/2 ice invitation v1"}

type invitation struct {
	From, To, Challenge       string
	Expires                   int64
	User, Password, Candidate string
}

// No untrusted input is decoded before verifying its length and signature.
// An answer signs the digest of the exact offer, including its ICE credentials.
func (p *Peer) sign(i invitation) ([]byte, error) {
	i.From, i.To = fingerprint(p.me.leaf), fingerprint(p.other)
	i.Expires = time.Now().Add(inviteLife).Unix()
	b, e := json.Marshal(i)
	if e != nil {
		return nil, e
	}
	sig, e := p.me.pair.PrivateKey.(*mldsa.PrivateKey).Sign(rand.Reader, b, domain)
	if e != nil {
		return nil, e
	}
	if len(b)+len(sig) > signalSize {
		return nil, errInvite
	}
	return append(sig, b...), nil
}
func (p *Peer) verify(b []byte, challenge string, route Route) (invitation, ice.Candidate, error) {
	var i invitation
	const n = mldsa.MLDSA44SignatureSize
	if len(b) <= n || len(b) > signalSize || mldsa.Verify(p.other.PublicKey.(*mldsa.PublicKey), b[n:], b[:n], domain) != nil {
		return i, nil, errInvite
	}
	now := time.Now()
	if json.Unmarshal(b[n:], &i) != nil || i.From != fingerprint(p.other) || i.To != fingerprint(p.me.leaf) || i.Challenge != challenge ||
		i.Expires <= now.Unix() || i.Expires > now.Add(inviteLife).Unix() || now.Before(p.other.NotBefore) || now.After(p.other.NotAfter) ||
		now.Before(p.me.leaf.NotBefore) || now.After(p.me.leaf.NotAfter) || len(i.User) < 4 || len(i.User) > 256 || len(i.Password) < 22 || len(i.Password) > 256 || len(i.Candidate) > 512 {
		return i, nil, errInvite
	}
	c, e := ice.UnmarshalCandidate(i.Candidate)
	if e != nil || c.Address() != route.Allowed.String() || c.Port() < 1 || c.Port() > 65535 || c.Component() != 1 || c.NetworkType() != ice.NetworkTypeUDP4 || c.Type() != route.kind() {
		return i, nil, errInvite
	}
	return i, c, nil
}
func (r Route) kind() ice.CandidateType {
	if r.TURN.IsValid() {
		return ice.CandidateTypeRelay
	}
	return ice.CandidateTypeHost
}
func approvedIP(a netip.Addr) bool { return a.Is4() && (a.IsPrivate() || a.IsLoopback()) }
func (r Route) options() ([]ice.AgentOption, error) {
	if !approvedIP(r.Local) || !r.Allowed.Is4() || (!r.Allowed.IsGlobalUnicast() && !r.Allowed.IsLoopback()) {
		return nil, errInvite
	}
	opts := []ice.AgentOption{ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4}),
		ice.WithCandidateTypes([]ice.CandidateType{r.kind()}),
		ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled),
		ice.WithIPFilter(func(a net.IP) bool { return a.Equal(net.IP(r.Local.AsSlice())) }),
		ice.WithRemoteIPFilter(func(a net.IP) bool { return a.Equal(net.IP(r.Allowed.AsSlice())) }),
		ice.WithSTUNGatherTimeout(4 * time.Second)}
	if r.network != nil {
		opts = append(opts, ice.WithNet(r.network))
	}
	if r.Local.IsLoopback() {
		opts = append(opts, ice.WithIncludeLoopback())
	}
	if r.TURN.IsValid() {
		a := r.TURN.Addr()
		if !a.Is4() || (!a.IsGlobalUnicast() && !a.IsLoopback()) || r.TURN.Port() == 0 || r.Username == "" || r.Password == "" {
			return nil, errInvite
		}
		u, e := stun.ParseURI("turn:" + r.TURN.String() + "?transport=udp")
		if e != nil {
			return nil, e
		}
		u.Username, u.Password = r.Username, r.Password
		opts = append(opts, ice.WithUrls([]*stun.URI{u}))
	} else if !approvedIP(r.Allowed) {
		return nil, errInvite
	}
	return opts, nil
}

// A Pending offer owns the local socket until Dial or Close. Never share the
// invitation on a public channel. Signatures do not encrypt ICE credentials.
type Pending struct {
	peer      *Peer
	route     Route
	agent     *ice.Agent
	challenge string
	expires   time.Time
	mu        sync.Mutex
}

func (p *Pending) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.agent != nil {
		p.agent.Close()
		p.agent = nil
	}
}
func (p *Pending) claim() (*ice.Agent, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.agent
	p.agent = nil
	if a == nil {
		return nil, errInvite
	}
	return a, nil
}
func digest(b []byte) string {
	d := sha256.Sum256(b)
	return hex.EncodeToString(d[:])
}
func (p *Peer) gather(ctx context.Context, r Route, challenge string) (*Pending, []byte, error) {
	if p.tcp || p.client.NextProtos[0] != alpn {
		return nil, nil, errors.New("discovery requires QUIC mode")
	}
	opts, e := r.options()
	if e != nil {
		return nil, nil, e
	}
	a, e := ice.NewAgentWithOptions(opts...)
	if e != nil {
		return nil, nil, e
	}
	job := &Pending{peer: p, route: r, agent: a}
	ok := false
	defer func() {
		if !ok {
			job.Close()
		}
	}()
	done := make(chan struct{})
	e = a.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			close(done)
		}
	})
	if e != nil {
		return nil, nil, e
	}
	if e = a.GatherCandidates(); e != nil {
		return nil, nil, e
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-done:
	}
	candidates, e := a.GetLocalCandidates()
	if e != nil || len(candidates) != 1 || candidates[0].Type() != r.kind() {
		return nil, nil, errors.New("expected exactly one authorized ICE candidate")
	}
	u, pw, e := a.GetLocalUserCredentials()
	if e != nil {
		return nil, nil, e
	}
	job.expires = time.Now().Add(inviteLife)
	b, e := p.sign(invitation{User: u, Password: pw, Candidate: candidates[0].Marshal(), Challenge: challenge})
	if e != nil {
		return nil, nil, e
	}
	ok = true
	job.challenge = digest(b)
	return job, b, nil
}

func (p *Peer) Offer(ctx context.Context, r Route) (*Pending, []byte, error) {
	return p.gather(ctx, r, "")
}

// icePacket keeps QUIC on the selected peer. Route changes need a new offer.
type icePacket struct {
	*ice.Conn
	local, remote net.Addr
}

func (s *icePacket) LocalAddr() net.Addr { return s.local }
func (s *icePacket) ReadFrom(buf []byte) (int, net.Addr, error) {
	n, e := s.Read(buf)
	if e == nil && !s.stable() {
		e = errInvite
	}
	return n, s.remote, e
}
func (s *icePacket) stable() bool {
	a := s.Conn.RemoteAddr()
	return a != nil && a.String() == s.remote.String()
}
func (s *icePacket) WriteTo(buf []byte, a net.Addr) (int, error) {
	if a == nil || a.String() != s.remote.String() || !s.stable() {
		return 0, errInvite
	}
	return s.Write(buf)
}
func selectPair(ctx context.Context, a *ice.Agent, remote ice.Candidate, i invitation, dial bool) (*icePacket, error) {
	if e := a.AddRemoteCandidate(remote); e != nil {
		return nil, e
	}
	fn := a.Accept
	if dial {
		fn = a.Dial
	}
	deadline := time.Now().Add(12 * time.Second)
	if exp := time.Unix(i.Expires, 0); exp.Before(deadline) {
		deadline = exp
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	c, e := fn(ctx, i.User, i.Password)
	if e != nil {
		return nil, e
	}
	local, other := c.LocalAddr(), c.RemoteAddr()
	if local == nil || other == nil || other.String() != net.JoinHostPort(remote.Address(), strconv.Itoa(remote.Port())) {
		c.Close()
		return nil, errInvite
	}
	return &icePacket{c, local, other}, nil
}

func (o *Pending) Dial(ctx context.Context, answer []byte) (*Writer, error) {
	a, e := o.claim()
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			a.Close()
		}
	}()
	if !time.Now().Before(o.expires) {
		return nil, errInvite
	}
	i, c, e := o.peer.verify(answer, o.challenge, o.route)
	if e != nil {
		return nil, e
	}
	sock, e := selectPair(ctx, a, c, i, true)
	if e != nil {
		return nil, e
	}
	w, e := o.peer.dial(ctx, sock.remote.String(), sock)
	if e != nil {
		return nil, e
	}
	w.release = func() { a.Close() }
	ok = true
	return w, nil
}

// Answer authenticates the offer before gathering or contacting candidates.
// send must transfer the answer over the application's private signal channel.
func (p *Peer) Answer(ctx context.Context, r Route, offer []byte, send func([]byte) error) (*Reader, error) {
	i, c, e := p.verify(offer, "", r)
	if e != nil {
		return nil, e
	}
	if send == nil || !p.seen.remember(digest(offer), i.Expires) {
		return nil, errInvite
	}
	pending, b, e := p.gather(ctx, r, digest(offer))
	if e != nil {
		return nil, e
	}
	defer pending.Close()
	if e = send(b); e != nil {
		return nil, e
	}
	a, e := pending.claim()
	if e != nil {
		return nil, e
	}
	sock, e := selectPair(ctx, a, c, i, false)
	if e != nil {
		a.Close()
		return nil, e
	}
	srv, e := listenAt("", p.server, false, sock)
	if e != nil {
		a.Close()
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	l, e := srv.accept(ctx)
	if e != nil {
		srv.close()
		return nil, e
	}
	return &Reader{l: l, release: srv.close}, nil
}

type recentOffers struct {
	mu      sync.Mutex
	expires map[string]int64
}

func (r *recentOffers) remember(id string, expiry int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().Unix()
	if r.expires == nil {
		r.expires = make(map[string]int64)
	}
	for k, v := range r.expires {
		if v <= now {
			delete(r.expires, k)
		}
	}
	if _, dup := r.expires[id]; dup || len(r.expires) >= 64 {
		return false
	}
	r.expires[id] = expiry
	return true
}
