// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package relay

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/lynx"
	"github.com/pedramrj/dunvex/internal/bridge"
)

// fakeCore is a stand-in Dunvex Core engine for the sense tests.
type fakeCore struct {
	name string
	st   dvx.Stats
}

func (f *fakeCore) Name() string            { return f.name }
func (f *fakeCore) Open() (net.Conn, error) { return nil, errors.New("fake") }
func (f *fakeCore) Up() bool                { return f.st.Health().Up }
func (f *fakeCore) SetStandby(bool)         {}
func (f *fakeCore) Stats() dvx.Stats        { return f.st }

// upStats is a session with one up carrier of a kind, delivering bps.
func upStats(kind string, bps int64) dvx.Stats {
	return dvx.Stats{Established: true, Carriers: []dvx.CarrierStat{{Kind: kind, Up: true, DeliveredBps: bps}}}
}

// heldWatch is a NetWatch forced to a state the admin holds.
func heldWatch(t *testing.T, mode string) *NetWatch {
	t.Helper()
	w := NewNetWatch(func(NetState) {})
	w.Apply(NetConfig{Mode: mode})
	return w
}

func TestCoreSenseVeloxOpenDay(t *testing.T) {
	velox := &fakeCore{name: "velox", st: upStats("vudp", 1_000_000)}
	sig := coreSense(nil, velox, nil, nil)()
	if !sig.VeloxUp {
		t.Fatal("velox delivering should set VeloxUp")
	}
	if sig.VeloxBurning {
		t.Fatal("no budgets: VeloxBurning should be false")
	}
	if sig.DetectorTier != lynx.NoDetector {
		t.Fatalf("no watch: DetectorTier = %v, want NoDetector", sig.DetectorTier)
	}
	if sig.NoxWhitelist || sig.NoxPing || sig.NoxDNS {
		t.Fatal("no nox engine: Nox* should all be false")
	}
}

func TestCoreSenseBurningFromBudget(t *testing.T) {
	spent := bridge.NewBudget("203.0.113.7", 100, time.Hour)
	spent.Add(200) // over its limit → resting
	velox := &fakeCore{name: "velox", st: upStats("vtls", 500_000)}
	sig := coreSense(nil, velox, nil, []*bridge.Budget{spent})()
	if !sig.VeloxBurning {
		t.Fatal("a spent budget should set VeloxBurning")
	}
}

func TestCoreSenseNoxKindsAndDetector(t *testing.T) {
	// Nox carrying only ICMP, the detector held at whitelist.
	nox := &fakeCore{name: "nox", st: upStats("icmp", 400_000)}
	w := heldWatch(t, "whitelist")
	sig := coreSense(w, nil, nox, nil)()
	if !sig.NoxPing {
		t.Fatal("an up icmp carrier should set NoxPing")
	}
	if sig.NoxWhitelist {
		t.Fatal("icmp is not a whitelist-kind carrier")
	}
	if sig.DetectorTier != lynx.Whitelist {
		t.Fatalf("held whitelist: DetectorTier = %v, want Whitelist", sig.DetectorTier)
	}
}

func TestCoreSenseNoxTLSIsWhitelist(t *testing.T) {
	nox := &fakeCore{name: "nox", st: upStats("tls-cdn", 2_000_000)}
	sig := coreSense(nil, nil, nox, nil)()
	if !sig.NoxWhitelist {
		t.Fatal("an up tls-cdn carrier should set NoxWhitelist")
	}
	if sig.NoxPing || sig.NoxDNS {
		t.Fatal("tls-cdn is neither ping nor dns")
	}
}

func TestDetectorTier(t *testing.T) {
	if got := detectorTier(nil); got != lynx.NoDetector {
		t.Fatalf("nil watch: %v, want NoDetector", got)
	}
	if got := detectorTier(NewNetWatch(func(NetState) {})); got != lynx.NoDetector {
		t.Fatalf("disabled watch: %v, want NoDetector", got)
	}
	if got := detectorTier(heldWatch(t, "ping")); got != lynx.PingOnly {
		t.Fatalf("held ping: %v, want PingOnly", got)
	}
	if got := detectorTier(heldWatch(t, "shutdown")); got != lynx.Cut {
		t.Fatalf("held shutdown: %v, want Cut", got)
	}
}

func TestStartCoreRouterOptIn(t *testing.T) {
	// No engines: nothing starts, the relay is unchanged.
	if r := StartCoreRouter(nil, nil, nil, nil, lynx.Timing{}); r != nil {
		t.Fatal("no engines should start no router")
		r.Close()
	}
	// One engine: a router starts and is closable.
	velox := &fakeCore{name: "velox", st: upStats("vudp", 1_000_000)}
	r := StartCoreRouter(nil, velox, nil, nil, lynx.Timing{})
	if r == nil {
		t.Fatal("an engine should start a router")
	}
	if got := r.Tier(); got != lynx.Normal {
		t.Fatalf("new router tier = %v, want normal", got)
	}
	r.Close()
}
