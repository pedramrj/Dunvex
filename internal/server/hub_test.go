package server

import (
	"path/filepath"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/ghtest"
)

// github is a GitHub of the test's own for a panel that runs the version given.
func github(t *testing.T, running string) *ghtest.Hub {
	t.Helper()
	hub := ghtest.New(t)
	direct, was, lists := coremgr.Direct, coremgr.Running, coremgr.Lists
	coremgr.Direct, coremgr.Running, coremgr.Lists = hub, running, filepath.Join(t.TempDir(), "releases")
	t.Cleanup(func() { coremgr.Direct, coremgr.Running, coremgr.Lists = direct, was, lists })
	return hub
}
