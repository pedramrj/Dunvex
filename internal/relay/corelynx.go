// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package relay

// corelynx is the relay-side half of the Dunvex Lynx contract that core/lynx
// documents. Each round it turns what the relay knows — the shutdown detector's
// state (NetWatch), the link's Dunvex Core engines (Velox and Nox) and their
// dvx session stats, and the link's volume budgets — into a lynx.Signal, and a
// lynx.Router moves traffic between the engines with hysteresis.
//
// It is opt-in and inert by default: a relay runs exactly as it does today
// unless a link is given Dunvex Core engines (StartCoreRouter with a non-nil
// engine). The Bridge path never reaches this file. Nothing here has had a live
// test, so the only way it runs is an admin choosing a Dunvex Core engine for a
// link.

import (
	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/lynx"
	"github.com/pedramrj/dunvex/internal/bridge"
)

// CoreEngine is one Dunvex Core engine (Velox or Nox) as Lynx drives it on the
// relay: a lynx.Link (open a stream, report up, go on standby) that also hands
// out its dvx session stats. The running engine satisfies it; a nil CoreEngine
// means that engine is not configured for the link.
type CoreEngine interface {
	lynx.Link
	Stats() dvx.Stats
}

// coreSense returns the lynx.Sense that builds one Signal per round:
//   - Velox and Nox health, each from that engine's dvx stats;
//   - the Nox carrier kinds (which of whitelist / ping / DNS deliver now);
//   - burning, true when any of the link's volume budgets is spent and resting,
//     which is how Lynx learns Velox is burning its foreign IPs (→ Volume);
//   - the detector's verdict mapped through lynx.TierFromDetector, used only as
//     a floor, or lynx.NoDetector when the watch is off or has no verdict.
func coreSense(w *NetWatch, velox, nox CoreEngine, budgets []*bridge.Budget) lynx.Sense {
	return func() lynx.Signal {
		var vh, nh dvx.Health
		var nk lynx.NoxKinds
		if velox != nil {
			vh = velox.Stats().Health()
		}
		if nox != nil {
			st := nox.Stats()
			nh = st.Health()
			nk = lynx.NoxKindsFrom(st)
		}
		return lynx.SignalFrom(vh, nh, budgetsBurning(budgets), nk, detectorTier(w))
	}
}

// detectorTier maps the relay's network state to the tier Lynx floors at, or
// NoDetector when the watch is not running — then there is no relay-wide
// verdict and Lynx decides from the engines' evidence alone.
func detectorTier(w *NetWatch) lynx.Tier {
	if w == nil || !w.Enabled() {
		return lynx.NoDetector
	}
	t, ok := lynx.TierFromDetector(w.State().String())
	if !ok {
		return lynx.NoDetector
	}
	return t
}

// budgetsBurning reports whether any active volume budget is spent (the address
// used its whole allowance and is resting). Budget.Spent is nil-safe.
func budgetsBurning(budgets []*bridge.Budget) bool {
	for _, b := range budgets {
		if b.Spent() {
			return true
		}
	}
	return false
}

// StartCoreRouter starts Lynx for a relay link that uses Dunvex Core engines.
// It is opt-in: pass engines only when the admin selects a Dunvex Core engine
// for the link. With both engines nil it starts nothing and returns nil, so the
// relay behaves exactly as it does today. Close the returned router when the
// link goes away. A zero Timing takes Lynx's defaults.
func StartCoreRouter(w *NetWatch, velox, nox CoreEngine, budgets []*bridge.Budget, t lynx.Timing) *lynx.Router {
	eng := lynx.Engines{}
	if velox != nil {
		eng.Velox = velox
	}
	if nox != nil {
		eng.Nox = nox
	}
	if eng.Velox == nil && eng.Nox == nil {
		return nil
	}
	return lynx.NewRouter(eng, coreSense(w, velox, nox, budgets), t)
}
