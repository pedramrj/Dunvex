// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package lynx is Dunvex Lynx, the brain. It does not probe the network
// itself: the relay already has a shutdown detector (shutdown-relays' work)
// and the engines already measure every carrier. Lynx fuses the two, names
// the censorship tier the evidence shows, and decides which engine carries
// traffic — Velox on open days, Nox when the border closes — moving between
// them with hysteresis so it never flaps, and keeping the idle engine in
// standby so a switch is instant.
//
// Lynx imports no Dunvex internal package. The relay wires its detector's
// state in through Observe, and gives Lynx its engines as Links.
package lynx

import (
	"errors"
	"net"
	"time"
)

// Tier is how bad the network is, from open to cut. Higher is worse. The names
// match the relay detector's states so the adapter is a straight map.
type Tier int

const (
	Normal    Tier = iota // Velox endpoints deliver
	Volume                // Velox delivers, but IPs are being burnt or rested fast
	Whitelist             // Velox down; Nox TLS/UDP on allowed ports delivers
	PingOnly              // only ICMP delivers
	DNSOnly               // only DNS delivers
	Cut                   // nothing delivers
)

var tierNames = []string{"normal", "volume", "whitelist", "ping-only", "dns-only", "cut"}

func (t Tier) String() string {
	if t >= 0 && int(t) < len(tierNames) {
		return tierNames[t]
	}
	return "normal"
}

// ParseTier reads a tier name; ok is false for anything else.
func ParseTier(name string) (Tier, bool) {
	for i, n := range tierNames {
		if n == name {
			return Tier(i), true
		}
	}
	return Normal, false
}

// Signal is what Lynx reads each round. The engine fields come from the
// engines' own carrier reports; DetectorTier, when set (>= 0), is the relay
// detector's own verdict, which overrides the engine evidence when it is worse
// (the detector sees the whole network; the engines see only their carriers).
type Signal struct {
	VeloxUp      bool // a Velox endpoint delivers
	VeloxBurning bool // Velox delivers but IPs are resting / burning fast → Volume
	NoxWhitelist bool // a Nox TLS-CDN or UDP-on-allowed-ports carrier delivers
	NoxPing      bool // a Nox ICMP carrier delivers
	NoxDNS       bool // a Nox DNS carrier delivers
	DetectorTier Tier // the relay detector's verdict, or NoDetector
}

// NoDetector means the signal carries no detector verdict.
const NoDetector Tier = -1

// classify names the tier one signal shows, from the engine evidence, then
// taking the detector's verdict if it is worse.
func classify(s Signal) Tier {
	t := Cut
	switch {
	case s.VeloxUp && s.VeloxBurning:
		t = Volume
	case s.VeloxUp:
		t = Normal
	case s.NoxWhitelist:
		t = Whitelist
	case s.NoxPing:
		t = PingOnly
	case s.NoxDNS:
		t = DNSOnly
	}
	if s.DetectorTier >= 0 && s.DetectorTier > t {
		t = s.DetectorTier
	}
	return t
}

// Timing of the hysteresis. A worse tier is committed after two confirmations
// (~10 s at a 5 s round); a better tier must hold a full minute; no switch
// happens within 30 s of the last; a failed engine is retried with back-off up
// to five minutes.
type Timing struct {
	Round       time.Duration // how often Observe is expected (default 5 s)
	WorseChecks int           // consecutive worse readings before committing (default 2)
	BetterHold  time.Duration // a better tier must hold this long (default 60 s)
	MinDwell    time.Duration // minimum time between switches (default 30 s)
}

func (t Timing) withDefaults() Timing {
	if t.Round <= 0 {
		t.Round = 5 * time.Second
	}
	if t.WorseChecks <= 0 {
		t.WorseChecks = 2
	}
	if t.BetterHold <= 0 {
		t.BetterHold = 60 * time.Second
	}
	if t.MinDwell <= 0 {
		t.MinDwell = 30 * time.Second
	}
	return t
}

// Change is one commit of a new tier, for the status page.
type Change struct {
	At   int64  `json:"at"`
	From string `json:"from"`
	To   string `json:"to"`
}

// policy turns a stream of classify results into a committed tier, applying the
// hysteresis.
type policy struct {
	t         Timing
	committed Tier
	since     time.Time
	cand      Tier
	candCount int
	candSince time.Time
	now       func() time.Time
	history   []Change
}

func newPolicy(t Timing, start Tier, now func() time.Time) *policy {
	if now == nil {
		now = time.Now
	}
	p := &policy{t: t.withDefaults(), committed: start, cand: start, now: now}
	p.since, p.candSince = p.now(), p.now()
	return p
}

// observe feeds one reading and returns the committed tier (which may change).
func (p *policy) observe(v Tier) Tier {
	now := p.now()
	if v == p.committed {
		p.cand, p.candCount, p.candSince = v, 0, now
		return p.committed
	}
	if v != p.cand {
		p.cand, p.candCount, p.candSince = v, 1, now
	} else {
		p.candCount++
	}
	if now.Sub(p.since) < p.t.MinDwell {
		return p.committed // too soon since the last switch
	}
	worse := v > p.committed
	ready := false
	if worse {
		ready = p.candCount >= p.t.WorseChecks
	} else {
		ready = now.Sub(p.candSince) >= p.t.BetterHold
	}
	if ready {
		p.history = append(p.history, Change{At: now.Unix(), From: p.committed.String(), To: v.String()})
		if len(p.history) > 50 {
			p.history = p.history[len(p.history)-50:]
		}
		p.committed, p.since = v, now
		p.cand, p.candCount, p.candSince = v, 0, now
	}
	return p.committed
}

// ---------------------------------------------------------------- links

// Link is one engine as Lynx uses it: open a stream, say whether it can carry
// traffic now, and go in or out of standby.
type Link interface {
	Name() string
	Open() (net.Conn, error)
	Up() bool
	SetStandby(on bool)
}

// ErrNoEngine is returned by Open when no engine can carry a stream.
var ErrNoEngine = errors.New("lynx: no engine is up")
