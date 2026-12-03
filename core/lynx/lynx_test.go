// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package lynx

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core/dvx"
)

func TestClassifyFromEvidence(t *testing.T) {
	cases := []struct {
		name string
		sig  Signal
		want Tier
	}{
		{"velox delivers", Signal{VeloxUp: true, DetectorTier: NoDetector}, Normal},
		{"velox burning", Signal{VeloxUp: true, VeloxBurning: true, DetectorTier: NoDetector}, Volume},
		{"only nox tls", Signal{NoxWhitelist: true, DetectorTier: NoDetector}, Whitelist},
		{"only ping", Signal{NoxPing: true, DetectorTier: NoDetector}, PingOnly},
		{"only dns", Signal{NoxDNS: true, DetectorTier: NoDetector}, DNSOnly},
		{"nothing", Signal{DetectorTier: NoDetector}, Cut},
		{"detector worse wins", Signal{VeloxUp: true, DetectorTier: Whitelist}, Whitelist},
		{"detector better ignored", Signal{NoxDNS: true, DetectorTier: Normal}, DNSOnly},
	}
	for _, c := range cases {
		if got := classify(c.sig); got != c.want {
			t.Errorf("%s: classify = %s, want %s", c.name, got, c.want)
		}
	}
}

// TierFromDetector maps the relay detector's frozen state names (internal/relay
// NetState.String()) to the tier they floor Lynx at. "filtered" is still an
// open Velox day (Normal); Volume and DNSOnly are never produced here.
func TestTierFromDetector(t *testing.T) {
	cases := []struct {
		state string
		want  Tier
		ok    bool
	}{
		{"normal", Normal, true},
		{"filtered", Normal, true}, // Velox defeats filtering: still an open day
		{"whitelist", Whitelist, true},
		{"ping", PingOnly, true},
		{"shutdown", Cut, true},
		{"volume", Normal, false},   // not a detector state (engine evidence only)
		{"dns-only", Normal, false}, // not a detector state (engine evidence only)
		{"", Normal, false},
		{"off", Normal, false}, // "auto"/"off" are watch modes, not states
	}
	for _, c := range cases {
		got, ok := TierFromDetector(c.state)
		if got != c.want || ok != c.ok {
			t.Errorf("TierFromDetector(%q) = %s,%v; want %s,%v", c.state, got, ok, c.want, c.ok)
		}
	}
}

// A worse tier commits after two confirmations and not before.
func TestWorseNeedsTwoConfirmations(t *testing.T) {
	clk := &clock{t: time.Unix(1_700_000_000, 0)}
	p := newPolicy(Timing{Round: 5 * time.Second, WorseChecks: 2, MinDwell: 30 * time.Second, BetterHold: 60 * time.Second}, Normal, clk.now)
	clk.add(31 * time.Second) // past the first dwell
	if got := p.observe(Whitelist); got != Normal {
		t.Fatalf("committed on the first worse reading: %s", got)
	}
	clk.add(5 * time.Second)
	if got := p.observe(Whitelist); got != Whitelist {
		t.Fatalf("did not commit on the second worse reading: %s", got)
	}
}

// A better tier must hold for the full BetterHold before it commits.
func TestBetterNeedsToHold(t *testing.T) {
	clk := &clock{t: time.Unix(1_700_000_000, 0)}
	p := newPolicy(Timing{Round: 5 * time.Second, WorseChecks: 2, MinDwell: 30 * time.Second, BetterHold: 60 * time.Second}, Whitelist, clk.now)
	clk.add(31 * time.Second)
	if got := p.observe(Normal); got != Whitelist {
		t.Fatalf("committed to better at once: %s", got)
	}
	clk.add(30 * time.Second) // not yet a full minute
	if got := p.observe(Normal); got != Whitelist {
		t.Fatalf("committed to better before the hold: %s", got)
	}
	clk.add(31 * time.Second) // now past 60 s of good evidence
	if got := p.observe(Normal); got != Normal {
		t.Fatalf("did not commit to better after the hold: %s", got)
	}
}

// A flapping signal does not move the committed tier (min dwell + confirms).
func TestNoFlap(t *testing.T) {
	clk := &clock{t: time.Unix(1_700_000_000, 0)}
	p := newPolicy(Timing{}, Normal, clk.now)
	for i := 0; i < 20; i++ {
		clk.add(5 * time.Second)
		v := Normal
		if i%2 == 0 {
			v = Whitelist
		}
		p.observe(v)
	}
	// Alternating readings never give a worse tier two in a row, so it holds.
	if got := p.committed; got != Normal {
		t.Fatalf("flapped to %s", got)
	}
}

// The router keeps the carrying engine active and the other in standby, and
// switches both when the tier changes.
func TestRouterDrivesStandby(t *testing.T) {
	velox := newFakeLink("velox", true)
	nox := newFakeLink("nox", true)
	var sig atomic.Pointer[Signal]
	s := Signal{VeloxUp: true, DetectorTier: NoDetector}
	sig.Store(&s)
	r := NewRouter(Engines{Velox: velox, Nox: nox}, func() Signal { return *sig.Load() }, Timing{Round: 20 * time.Millisecond, MinDwell: 20 * time.Millisecond, WorseChecks: 2, BetterHold: 20 * time.Millisecond})
	defer r.Close()

	// Normal: Velox active, Nox in standby.
	waitFor(t, func() bool { return !velox.standby.Load() && nox.standby.Load() }, "velox active, nox standby")

	// Border closes to whitelist: after two confirmations Nox takes over.
	ns := Signal{NoxWhitelist: true, DetectorTier: Whitelist}
	sig.Store(&ns)
	waitFor(t, func() bool { return r.Tier() == Whitelist }, "tier → whitelist")
	waitFor(t, func() bool { return velox.standby.Load() && !nox.standby.Load() }, "nox active, velox standby")
}

// Open uses the engine for the tier, and falls back when it is down.
func TestRouterOpenFallback(t *testing.T) {
	velox := newFakeLink("velox", false) // down
	nox := newFakeLink("nox", true)
	s := Signal{VeloxUp: true, DetectorTier: NoDetector}
	r := NewRouter(Engines{Velox: velox, Nox: nox}, func() Signal { return s }, Timing{Round: time.Hour})
	defer r.Close()
	// Tier is Normal → prefers Velox, but Velox is down, so it opens on Nox.
	c, err := r.Open()
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	c.Close()
	if nox.opens.Load() != 1 {
		t.Fatalf("fallback did not open on nox (opens=%d)", nox.opens.Load())
	}
	// Both down: ErrNoEngine.
	nox.up.Store(false)
	if _, err := r.Open(); err == nil {
		t.Fatal("expected ErrNoEngine when both are down")
	}
}

func TestSignalFromHealth(t *testing.T) {
	velox := dvx.Health{Up: true, DeliveredBps: 1000}
	nox := dvx.Health{Up: true, DeliveredBps: 500}
	sig := SignalFrom(velox, nox, false, NoxKinds{Whitelist: true}, NoDetector)
	if !sig.VeloxUp || !sig.NoxWhitelist {
		t.Fatalf("bad signal: %+v", sig)
	}
	if classify(sig) != Normal {
		t.Fatalf("velox up should be Normal, got %s", classify(sig))
	}
}

func TestNoxKindsFromStats(t *testing.T) {
	st := dvx.Stats{Carriers: []dvx.CarrierStat{
		{Kind: "icmp", Up: true, DeliveredBps: 100},
		{Kind: "dns", Up: true, DeliveredBps: 50},
		{Kind: "tls-cdn", Up: false, DeliveredBps: 0},
	}}
	k := NoxKindsFrom(st)
	if !k.Ping || !k.DNS || k.Whitelist {
		t.Fatalf("kinds: %+v", k)
	}
}

// ---------------------------------------------------------------- helpers

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type fakeLink struct {
	name    string
	up      atomic.Bool
	standby atomic.Bool
	opens   atomic.Int64
}

func newFakeLink(name string, up bool) *fakeLink {
	l := &fakeLink{name: name}
	l.up.Store(up)
	return l
}

func (l *fakeLink) Name() string       { return l.name }
func (l *fakeLink) Up() bool           { return l.up.Load() }
func (l *fakeLink) SetStandby(on bool) { l.standby.Store(on) }
func (l *fakeLink) Open() (net.Conn, error) {
	l.opens.Add(1)
	c, _ := net.Pipe()
	return c, nil
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}
