// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import "github.com/pedramrj/dunvex/core"

// Dunvex Core is part of Dunvex itself, so it shows on the Cores page as a
// built-in that needs no install or update, first in the list. Its live state
// comes from the engine registry in package core: a relay or node that has
// started a Nox, Velox or Lynx instance reports "running", otherwise it is a
// ready built-in with nothing to serve yet.

// SetCoreVersion ties the core engines' reported version to the app version.
// main calls it at startup so `Settings › Cores` shows the right number.
func SetCoreVersion(v string) {
	if v != "" {
		core.Version = v
	}
}

// dunvexCoreStatus is the built-in Cores entry for the Dunvex Core family.
func dunvexCoreStatus() Status {
	running := len(core.Running())
	return Status{
		Name:      "dunvex-core",
		Installed: true,
		Running:   running > 0,
		Idle:      running == 0,
		Version:   core.Version,
		BuiltIn:   true,
	}
}

// dunvexCoreLogs is the panel's handle on the Dunvex Core engine log.
type dunvexCoreLogs struct{}

func (dunvexCoreLogs) Logs() []string { return core.Logs() }

// DunvexCoreLogger gives the Dunvex Core engine log lines to the panel.
var DunvexCoreLogger = dunvexCoreLogs{}
