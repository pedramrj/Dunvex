// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dvx is the session layer Dunvex Nox and Dunvex Velox share (wire
// version 2). It runs under kcp and smux exactly like the Bridge, and replaces
// everything between kcp and the carriers:
//
//   - a forward-secret handshake in which no byte is in clear (the ephemeral key
//     is masked, so the whole Init is uniform);
//   - protected records with per-direction keys and a replay window;
//   - an earliest-delivery scheduler that bonds carriers instead of using one at
//     a time, with per-carrier pacing from the delivery rate the peer reports;
//   - a receive-side reorder buffer so kcp only retransmits real losses;
//   - adaptive Reed–Solomon FEC that turns on only when the peer reports loss;
//   - per-install padding sizes and random probe timing (no shared fingerprint);
//   - hot standby: a session that idles cheaply and is ready instantly.
//
// Carriers implement the same six methods as the Bridge's carriers, so every
// Bridge carrier (ICMP, fake TCP, UDP, TLS-CDN, DNS) works under dvx unchanged.
package dvx

import (
	"errors"
	"net"
	"time"
)

// Carrier moves opaque frames between the two ends. The method set is
// identical to the Bridge's carrier contract: a carrier delivers every frame it
// receives to recv with an opaque source handle, and binds its send target only
// when SetPeer is called — which the session does only after a frame from that
// source authenticates.
type Carrier interface {
	Name() string
	Send(frame []byte) error
	Start(recv func(frame []byte, src any)) error
	SetPeer(src any)
	Up() bool
	Close() error
}

// PeerSender is implemented by carriers that serve many peers at once (a
// responder's UDP socket shared by several initiators): the session sends to
// the source it last authenticated instead of calling SetPeer.
type PeerSender interface {
	SendTo(frame []byte, dst any) error
}

// PeerHinter is implemented by carriers that must be told where the peer is
// (the Bridge's ICMP requester on the relay learns the target's IP from the
// other carriers).
type PeerHinter interface {
	HintPeer(ip net.IP)
}

// PeerIPer is implemented by source handles that can tell their IP.
type PeerIPer interface {
	PeerIP() net.IP
}

// Meter is a volume budget. dvx.Budget implements it, and so does the relay's
// own budget type, so the relay's accounting can be passed straight in.
type Meter interface {
	Add(n int)
	Used() int64
	Limit() int64
	Spent() bool
}

// Role says which side of the handshake this end plays.
type Role int

const (
	// Initiator dials the carriers and sends the Init (Nox: the server abroad;
	// Velox: the relay in Iran).
	Initiator Role = iota
	// Responder binds the carriers and answers (Nox: the relay; Velox: the
	// server abroad). A responder serves any number of initiators.
	Responder
)

// CarrierOpt is one carrier with its scheduling options.
type CarrierOpt struct {
	Carrier  Carrier
	Kind     string // "icmp", "udp", "faketcp", "tls-cdn", "dns", "vudp", "vtls"…; defaults to Carrier.Name()
	Group    string // endpoint label (a foreign IP for Velox) for stats and budgets
	Priority int    // tie-breaker between carriers that would deliver equally soon (higher first)
	CapBps   int64  // hard ceiling in bytes/s (0 = none), e.g. the ICMP reroute threshold
	CapPPS   int    // hard ceiling in packets/s (0 = none)
	Budget   Meter  // optional volume budget shared by the carriers of one endpoint
}

// FECMode turns the adaptive FEC on or off.
type FECMode int

const (
	FECAuto FECMode = iota // parity only while the peer reports loss
	FECOff
)

// Config configures one end.
type Config struct {
	PSK       []byte   // pre-shared key, at least 16 bytes
	Static    KeyPair  // responder: its static X25519 key pair
	ServerPub [32]byte // initiator: the responder's static public key
	Carriers  []CarrierOpt

	FEC        FECMode       // default FECAuto
	MaxFrame   int           // kcp MTU (largest payload per frame); default 1277
	ReorderMax time.Duration // upper bound of the reorder wait; default 100 ms; <0 disables the buffer
	InitRate   int64         // starting pacing rate per carrier in bytes/s; default 1 MB/s
	Window     int           // kcp send/receive window in segments; default 4096
	Standby    bool          // start in standby (probes every 5–60 s)
	Logf       func(format string, args ...any)

	// starveFastFor bounds how long a starved session re-probes every down
	// carrier on the fast failover cadence (see probeLoop) before falling back
	// to the normal interval. Unexported: copied into each session at
	// construction, and shortened by tests. 0 => defaultStarveFastFor.
	starveFastFor time.Duration
}

const (
	defaultMaxFrame = 1277
	defaultInitRate = 1 << 20
	defaultWindow   = 4096
	defaultReorder  = 100 * time.Millisecond
	// defaultStarveFastFor is how long, once a session has no sendable carrier,
	// every down carrier stays on the fast 250–500 ms re-probe cadence before
	// falling back to the normal per-install interval; past the first seconds of
	// a blackout the fast cadence only burns per-address budget and battery for
	// no gain, so it is bounded.
	defaultStarveFastFor = 30 * time.Second
)

func (c *Config) fill() error {
	if len(c.PSK) < 16 {
		return errors.New("dvx: the pre-shared key must be at least 16 bytes")
	}
	if len(c.Carriers) == 0 {
		return errors.New("dvx: no carriers configured")
	}
	if c.MaxFrame <= 0 {
		c.MaxFrame = defaultMaxFrame
	}
	if c.MaxFrame > 1400 {
		c.MaxFrame = 1400
	}
	if c.MaxFrame < 256 {
		c.MaxFrame = 256
	}
	if c.InitRate <= 0 {
		c.InitRate = defaultInitRate
	}
	if c.Window <= 0 {
		c.Window = defaultWindow
	}
	if c.ReorderMax == 0 {
		c.ReorderMax = defaultReorder
	}
	if c.starveFastFor <= 0 {
		c.starveFastFor = defaultStarveFastFor
	}
	for i := range c.Carriers {
		if c.Carriers[i].Carrier == nil {
			return errors.New("dvx: a carrier option has no carrier")
		}
		if c.Carriers[i].Kind == "" {
			c.Carriers[i].Kind = c.Carriers[i].Carrier.Name()
		}
	}
	if len(c.Carriers) > 255 {
		return errors.New("dvx: at most 255 carriers")
	}
	return nil
}

func (c *Config) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

var (
	errSilent  = errors.New("dvx: frame not for this session") // dropped with no reply, ever
	errReplay  = errors.New("dvx: replayed frame")
	errNoPeer  = errors.New("dvx: no peer bound on this carrier yet")
	errTimeout = errors.New("dvx: handshake timed out")
)
