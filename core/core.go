// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package core holds what every Dunvex Core engine shares: the product's name,
// its version, and the list of engines. The engines themselves live in the
// sub-packages: dvx (the shared session layer), nox (the border tunnel), velox
// (the normal-day engine), lynx (the brain) and selftest (detection checks).
//
// Nothing under core/ imports Dunvex's internal packages, so the engines can be
// embedded by the relay and the node agent and could stand as their own module.
package core

import "fmt"

// Name is the product name. "Dunvex Core", "Dunvex Nox", "Dunvex Velox" and
// "Dunvex Lynx" are names belonging to Pedram and are not licensed under the
// AGPL (see NOTICE); the code is AGPL-3.0-or-later.
const Name = "Dunvex Core"

// Version is the engine version, set at build time with
// -ldflags "-X github.com/pedramrj/dunvex/core.Version=v1.2.3".
var Version = "dev"

// Copyright is the copyright line every binary prints.
const Copyright = "© 2026 Pedram"

// License is the code's licence.
const License = "AGPL-3.0-or-later"

// Banner is the one line `dunvex-core version` prints.
func Banner() string {
	return fmt.Sprintf("%s %s — %s — %s", Name, Version, Copyright, License)
}

// Engine describes one member of the family, for the panel's Cores page and
// the CLI.
type Engine struct {
	ID      string `json:"id"`      // "nox", "velox", "lynx"
	Name    string `json:"name"`    // "Dunvex Nox"
	Meaning string `json:"meaning"` // the Latin word's meaning
	Role    string `json:"role"`    // one line on what it does
}

// Engines lists the family in the order the panel shows them.
func Engines() []Engine {
	return []Engine{
		{ID: "velox", Name: "Dunvex Velox", Meaning: "swift", Role: "normal days: several paths and foreign IPs at once, loss recovery, a real site for probers, per-IP volume budgets"},
		{ID: "nox", Name: "Dunvex Nox", Meaning: "night", Role: "the border tunnel for shutdowns: ICMP, DNS, CDN, fake TCP and UDP carriers bonded under one session"},
		{ID: "lynx", Name: "Dunvex Lynx", Meaning: "keen-eyed", Role: "the brain: reads the measurements, names the censorship tier and moves traffic between Velox and Nox"},
	}
}
