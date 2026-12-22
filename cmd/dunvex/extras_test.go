package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A panel gets TimescaleDB and point-in-time recovery once. A node or a relay
// never does, whichever command opens its database: it holds a small copy, on a
// small server.
func TestOnlyAPanelWantsTheExtras(t *testing.T) {
	unit, role := unitFile, dbRole
	t.Cleanup(func() { unitFile, dbRole = unit, role })
	unitFile = filepath.Join(t.TempDir(), "dunvex.service")
	for _, c := range []struct {
		name, role, unit string
		done, want       bool
	}{
		{"a new panel, before its service", "panel", "", false, true},
		{"a panel from an earlier version", "panel", "ExecStart=/usr/local/bin/dunvex serve", false, true},
		{"a panel that has them", "panel", "ExecStart=/usr/local/bin/dunvex serve", true, false},
		{"a node as it is installed", "node", "", false, false},
		{"the service of a node", "node", "ExecStart=/usr/local/bin/dunvex node serve", false, false},
		{"another command on a node", "panel", "ExecStart=/usr/local/bin/dunvex node serve", false, false},
	} {
		home := t.TempDir()
		os.Remove(unitFile)
		if c.unit != "" {
			os.WriteFile(unitFile, []byte("[Service]\n"+c.unit+"\n"), 0o600)
		}
		if c.done {
			os.WriteFile(extrasMark(home), nil, 0o600)
		}
		dbRole = c.role
		if got := wantsExtras(home); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
