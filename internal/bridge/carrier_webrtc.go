package bridge

// A Bridge carrier that moves frames over a WebRTC data channel. The idea
// (IRAN-2026.md, docs/SHUTDOWN-RELAYS.md) is that two servers we own each join
// a call on a domestic service that stays reachable inside a whitelist, and
// pass the Bridge's (already-encrypted) frames through the call's data channel.
//
// This file is the transport half only, and it is complete and tested on its
// own: given a Signaler that carries the handshake to the peer and back, it
// sets up a peer connection, opens one unreliable/unordered data channel (kcp
// above handles reliability, so head-of-line blocking is not wanted here), and
// meets the Carrier interface. It is point-to-point, so SetPeer is a no-op and
// the session layer above still encrypts every frame.
//
// The other half — HOW the two sides find each other — lives entirely in the
// Signaler. The real one would carry the offer and answer inside a Bale Meet
// session (following kulikov0/whitelist-bypass-iran); that is not built, needs
// a Bale account and can only be worked out and tested inside Iran, and so is
// a design note in docs/SHUTDOWN-RELAYS.md. Beta: no production Signaler ships
// yet, so this carrier is wired nowhere and enabled nowhere; tests drive it
// with an in-process stand-in.

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

// Signaler carries the WebRTC handshake — the SDP offer and the answer — to the
// one peer and back. It is the only part that knows how the two sides reach
// each other; the carrier itself is transport-only. Candidates ride inside the
// SDP (gathering finishes before it is sent), so a Signaler only has to move
// two messages in all.
type Signaler interface {
	// Offerer reports whether this side creates the offer (the dialer) rather
	// than answering the peer's.
	Offerer() bool
	// Send hands one signaling message to the peer.
	Send(msg []byte) error
	// Incoming delivers the peer's signaling messages; it is closed on Close.
	Incoming() <-chan []byte
	// Close stops the signaler.
	Close() error
}

// webrtcLabel is the data channel both sides agree on.
const webrtcLabel = "dvxb"

// WebRTCCarrier moves Bridge frames over one WebRTC data channel.
type WebRTCCarrier struct {
	name string
	sig  Signaler
	api  *webrtc.API
	cfg  webrtc.Configuration

	mu   sync.Mutex
	pc   *webrtc.PeerConnection
	dc   *webrtc.DataChannel
	recv func(frame []byte, src any)

	up      atomic.Bool
	lastErr atomic.Pointer[errAt]

	closed chan struct{}
	once   sync.Once
}

// NewWebRTCCarrier builds the carrier. name is its kind as the panel would show
// it; sig is how the two sides exchange the handshake; iceServers are optional
// STUN/TURN (none for a direct link or a loopback test).
func NewWebRTCCarrier(name string, sig Signaler, iceServers []webrtc.ICEServer) (*WebRTCCarrier, error) {
	if sig == nil {
		return nil, errors.New("bridge: the WebRTC carrier needs a signaler")
	}
	se := webrtc.SettingEngine{}
	se.SetIncludeLoopbackCandidate(true) // so two peers on one host connect in tests
	return &WebRTCCarrier{
		name:   name,
		sig:    sig,
		api:    webrtc.NewAPI(webrtc.WithSettingEngine(se)),
		cfg:    webrtc.Configuration{ICEServers: iceServers},
		closed: make(chan struct{}),
	}, nil
}

func (c *WebRTCCarrier) Name() string { return c.name }
func (c *WebRTCCarrier) Up() bool     { return c.up.Load() }

// SetPeer is a no-op: the data channel already binds the two ends.
func (c *WebRTCCarrier) SetPeer(any) {}

// Start opens the peer connection and begins the handshake. It returns once the
// connection is set up; Up becomes true when the data channel opens.
func (c *WebRTCCarrier) Start(recv func(frame []byte, src any)) error {
	c.recv = recv
	pc, err := c.api.NewPeerConnection(c.cfg)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.pc = pc
	c.mu.Unlock()

	// a lost or failed connection takes the carrier down; the scheduler fails over
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed, webrtc.PeerConnectionStateDisconnected:
			c.up.Store(false)
		}
	})

	if c.sig.Offerer() {
		// the offerer creates the channel; unordered and no retransmits, like a
		// lossy carrier, since kcp above already makes the stream reliable
		ordered, noRetransmit := false, uint16(0)
		dc, err := pc.CreateDataChannel(webrtcLabel, &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &noRetransmit})
		if err != nil {
			pc.Close()
			return err
		}
		c.bindChannel(dc)
	} else {
		pc.OnDataChannel(func(dc *webrtc.DataChannel) {
			if dc.Label() == webrtcLabel {
				c.bindChannel(dc)
			}
		})
	}

	go c.handshake()
	return nil
}

// bindChannel wires a data channel's open, message and close to the carrier.
func (c *WebRTCCarrier) bindChannel(dc *webrtc.DataChannel) {
	c.mu.Lock()
	c.dc = dc
	c.mu.Unlock()
	dc.OnOpen(func() { c.up.Store(true) })
	dc.OnClose(func() { c.up.Store(false) })
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if c.recv != nil && len(m.Data) > 0 {
			c.recv(m.Data, c) // point-to-point: the source token is unused
		}
	})
}

// handshake creates or answers the offer and exchanges the full SDP.
func (c *WebRTCCarrier) handshake() {
	pc := c.pc
	if c.sig.Offerer() {
		offer, err := pc.CreateOffer(nil)
		if err != nil {
			c.fail(err)
			return
		}
		if err := c.setLocalAndSend(offer); err != nil {
			c.fail(err)
			return
		}
		answer, err := c.recvDesc()
		if err != nil {
			c.fail(err)
			return
		}
		if err := pc.SetRemoteDescription(answer); err != nil {
			c.fail(err)
		}
		return
	}
	offer, err := c.recvDesc()
	if err != nil {
		c.fail(err)
		return
	}
	if err := pc.SetRemoteDescription(offer); err != nil {
		c.fail(err)
		return
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		c.fail(err)
		return
	}
	if err := c.setLocalAndSend(answer); err != nil {
		c.fail(err)
	}
}

// setLocalAndSend sets our description, waits for ICE gathering to finish, then
// sends the complete SDP (candidates embedded) to the peer.
func (c *WebRTCCarrier) setLocalAndSend(desc webrtc.SessionDescription) error {
	gather := webrtc.GatheringCompletePromise(c.pc)
	if err := c.pc.SetLocalDescription(desc); err != nil {
		return err
	}
	select {
	case <-gather:
	case <-c.closed:
		return errors.New("bridge: webrtc carrier closed")
	}
	msg, err := json.Marshal(c.pc.LocalDescription())
	if err != nil {
		return err
	}
	return c.sig.Send(msg)
}

// recvDesc waits for one signaling message and reads it as a session description.
func (c *WebRTCCarrier) recvDesc() (webrtc.SessionDescription, error) {
	select {
	case msg, ok := <-c.sig.Incoming():
		if !ok {
			return webrtc.SessionDescription{}, errors.New("bridge: signaler closed before the handshake finished")
		}
		var d webrtc.SessionDescription
		if err := json.Unmarshal(msg, &d); err != nil {
			return webrtc.SessionDescription{}, err
		}
		return d, nil
	case <-c.closed:
		return webrtc.SessionDescription{}, errors.New("bridge: webrtc carrier closed")
	}
}

// fail takes the carrier down and remembers why (surfaced by lastError).
func (c *WebRTCCarrier) fail(err error) {
	c.up.Store(false)
	if err != nil {
		c.lastErr.Store(&errAt{msg: err.Error(), at: time.Now().Unix()})
	}
}

// lastError is the last handshake or connection error, or nil. The Transport's
// stat reads it through an optional interface to show why a carrier is down.
func (c *WebRTCCarrier) lastError() *errAt { return c.lastErr.Load() }

// Send moves one frame over the data channel, best-effort. It fails until the
// channel is open.
func (c *WebRTCCarrier) Send(frame []byte) error {
	c.mu.Lock()
	dc := c.dc
	c.mu.Unlock()
	if dc == nil || !c.up.Load() {
		return errNoPeer
	}
	return dc.Send(frame)
}

// Close stops the carrier, the signaler and the peer connection.
func (c *WebRTCCarrier) Close() error {
	c.once.Do(func() {
		c.up.Store(false)
		close(c.closed)
		c.sig.Close()
		c.mu.Lock()
		pc := c.pc
		c.mu.Unlock()
		if pc != nil {
			pc.Close()
		}
	})
	return nil
}
