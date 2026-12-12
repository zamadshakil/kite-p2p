package lab

import (
	"context"
	"net"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
	"github.com/zamadshakil/kite-p2p/internal/session"
)

const channels = "WebRTC SCTP"

// The two endpoints exchange descriptions in memory. They share no keys with
// Kite. The measured sockets accept only loopback destinations. There are no
// external ICE servers or media devices.
func channelPeer(g *gate, ready chan<- struct{}) (*webrtc.PeerConnection, *session.Link, error) {
	socket, e := socket(g)
	if e != nil {
		return nil, nil, e
	}
	mux := ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: socket})
	var se webrtc.SettingEngine
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEUDPMux(mux)
	se.SetIPFilter(func(ip net.IP) bool { return ip.Equal(net.IPv4(127, 0, 0, 1)) })
	se.SetIncludeLoopbackCandidate(true)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	pc, e := api.NewPeerConnection(webrtc.Configuration{})
	if e != nil {
		mux.Close()
		return nil, nil, e
	}
	l := session.NewLink()
	l.CloseFn = func() { pc.Close(); mux.Close() }
	negotiated := true
	zero := uint16(0)
	var paths [2]*webrtc.DataChannel
	for i, name := range []string{"commit", "preview"} {
		id := uint16(i)
		ordered := i == 0
		cfg := &webrtc.DataChannelInit{ID: &id, Negotiated: &negotiated, Ordered: &ordered}
		if !ordered {
			cfg.MaxRetransmits = &zero
		}
		dc, e := pc.CreateDataChannel(name, cfg)
		if e != nil {
			l.Close()
			return nil, nil, e
		}
		dc.OnOpen(func() { ready <- struct{}{} })
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			l.Emit(session.Packet{Data: append([]byte(nil), msg.Data...), Fast: !ordered})
		})
		paths[i] = dc
	}
	l.Tx = func(b []byte, fast bool) error {
		if fast {
			return paths[1].Send(b)
		}
		return paths[0].Send(b)
	}
	return pc, l, nil
}
func channelFixture() (*fixture, error) {
	f := &fixture{release: func() {}}
	ready := make(chan struct{}, 4)
	a, left, err := channelPeer(&f.ab, ready)
	if err != nil {
		return nil, err
	}
	b, right, err := channelPeer(&f.ba, ready)
	if err != nil {
		left.Close()
		return nil, err
	}
	f.a, f.b = left, right
	// Metrics are already complete. Stop both producers before either
	// ICE mux loses its destination, then let queued loopback reads drain.
	f.quiesce = func() {
		f.ab.closing.Store(true)
		f.ba.closing.Store(true)
		time.Sleep(5 * time.Millisecond)
	}
	connected := false
	defer func() {
		if !connected {
			f.close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	transfer := func(local, other *webrtc.PeerConnection, d webrtc.SessionDescription) error {
		done := webrtc.GatheringCompletePromise(local)
		if e := local.SetLocalDescription(d); e != nil {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
		}
		return other.SetRemoteDescription(*local.LocalDescription())
	}
	f.start = session.TickNS()
	offer, e := a.CreateOffer(nil)
	if e != nil {
		return nil, e
	}
	if e = transfer(a, b, offer); e != nil {
		return nil, e
	}
	answer, e := b.CreateAnswer(nil)
	if e != nil {
		return nil, e
	}
	if e = transfer(b, a, answer); e != nil {
		return nil, e
	}
	for i := 0; i < 4; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ready:
		}
	}
	connected = true
	return f, nil
}
