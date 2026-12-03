// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package lynx

import (
	"net"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
)

// Engines is the set of engines Lynx moves between. Velox carries the open
// tiers (Normal, Volume); Nox carries the closed ones (Whitelist, PingOnly,
// DNSOnly). Either may be nil (a relay with only one).
type Engines struct {
	Velox Link
	Nox   Link
}

// engineFor is the engine that should carry a tier.
func (e Engines) engineFor(t Tier) Link {
	switch t {
	case Normal, Volume:
		if e.Velox != nil {
			return e.Velox
		}
		return e.Nox
	default:
		if e.Nox != nil {
			return e.Nox
		}
		return e.Velox
	}
}

// Sense is what the relay must give Lynx each round: the engine evidence and,
// when it has one, the detector's verdict. The relay fills it from the engines'
// Health and its own NetWatch; Lynx stays free of internal packages.
type Sense func() Signal

// Router is Lynx running: it reads the Sense each round, commits a tier with
// hysteresis, puts the carrying engine active and the other in standby, and
// opens streams on the engine for the current tier (falling back to any engine
// that is up, so a stream never waits for the next decision).
type Router struct {
	eng    Engines
	sense  Sense
	pol    *policy
	timing Timing

	mu    sync.Mutex
	tier  Tier
	last  Signal
	unreg func()
	stop  chan struct{}
	once  sync.Once
}

// NewRouter starts Lynx. sense is read every Timing.Round.
func NewRouter(eng Engines, sense Sense, t Timing) *Router {
	t = t.withDefaults()
	r := &Router{eng: eng, sense: sense, pol: newPolicy(t, Normal, nil), timing: t, tier: Normal, stop: make(chan struct{})}
	r.apply(Normal)
	r.unreg = core.Register("lynx", "brain", "", func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.tier.String()
	})
	go r.run()
	core.Logf("lynx: watching; starting in %s", Normal)
	return r
}

func (r *Router) run() {
	t := time.NewTicker(r.timing.Round)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-t.C:
			r.tick()
		}
	}
}

func (r *Router) tick() {
	sig := r.sense()
	tier := r.pol.observe(classify(sig))
	r.mu.Lock()
	changed := tier != r.tier
	r.tier, r.last = tier, sig
	r.mu.Unlock()
	if changed {
		core.Logf("lynx: tier is now %s", tier)
		r.apply(tier)
	}
}

// apply puts the carrying engine active and the other in standby.
func (r *Router) apply(tier Tier) {
	carry := r.eng.engineFor(tier)
	for _, l := range []Link{r.eng.Velox, r.eng.Nox} {
		if l == nil {
			continue
		}
		l.SetStandby(l != carry)
	}
}

// Tier is the committed tier now.
func (r *Router) Tier() Tier {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tier
}

// Open opens a stream on the engine for the current tier, falling back to any
// other engine that is up.
func (r *Router) Open() (net.Conn, error) {
	r.mu.Lock()
	tier := r.tier
	r.mu.Unlock()
	order := r.openOrder(tier)
	var lastErr error = ErrNoEngine
	for _, l := range order {
		if l == nil || !l.Up() {
			continue
		}
		c, err := l.Open()
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// openOrder is the engine for the tier first, then the other.
func (r *Router) openOrder(tier Tier) []Link {
	carry := r.eng.engineFor(tier)
	other := r.eng.Velox
	if carry == r.eng.Velox {
		other = r.eng.Nox
	}
	return []Link{carry, other}
}

// Report is Lynx's state for the panel.
type Report struct {
	Tier    string   `json:"tier"`
	Since   int64    `json:"since"`
	Signal  Signal   `json:"signal"`
	History []Change `json:"history,omitempty"`
}

// Report returns the current state.
func (r *Router) Report() Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Report{
		Tier:    r.tier.String(),
		Since:   r.pol.since.Unix(),
		Signal:  r.last,
		History: append([]Change(nil), r.pol.history...),
	}
}

// Close stops Lynx.
func (r *Router) Close() {
	r.once.Do(func() {
		close(r.stop)
		r.unreg()
	})
}

// ---------------------------------------------------------------- health → signal

// SignalFrom builds the engine part of a Signal from the two engines' health.
// The relay adds the detector verdict (DetectorTier) before handing it to the
// Sense. burning says Velox is delivering but its IPs are resting or burning
// fast (the relay knows this from the budgets).
func SignalFrom(velox, nox dvx.Health, burning bool, noxKinds NoxKinds, detector Tier) Signal {
	return Signal{
		VeloxUp:      velox.Up && velox.DeliveredBps > 0,
		VeloxBurning: burning,
		NoxWhitelist: nox.Up && noxKinds.Whitelist,
		NoxPing:      noxKinds.Ping,
		NoxDNS:       noxKinds.DNS,
		DetectorTier: detector,
	}
}

// NoxKinds says which kinds of Nox carrier are delivering now, from the Nox
// carrier stats (the relay reads dvx.Stats.Carriers and fills this).
type NoxKinds struct {
	Whitelist bool // a tls-cdn, udp, faketcp or similar allowed-port carrier delivers
	Ping      bool // an icmp carrier delivers
	DNS       bool // a dns/rdns carrier delivers
}

// NoxKindsFrom reads which carrier kinds are delivering from a Nox Stats.
func NoxKindsFrom(st dvx.Stats) NoxKinds {
	var k NoxKinds
	for _, c := range st.Carriers {
		if !c.Up || c.DeliveredBps <= 0 {
			continue
		}
		switch c.Kind {
		case "icmp":
			k.Ping = true
		case "dns", "rdns":
			k.DNS = true
		default:
			k.Whitelist = true
		}
	}
	return k
}
