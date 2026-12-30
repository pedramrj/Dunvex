package server

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/ghtest"
)

// github is a GitHub of the test's own for a panel that runs the version given.
func github(t *testing.T, running string) *ghtest.Hub {
	t.Helper()
	hub := ghtest.New(t)
	direct, was, home := coremgr.Direct, coremgr.Running, coremgr.Home
	coremgr.Direct, coremgr.Running, coremgr.Home = hub, running, t.TempDir()
	t.Cleanup(func() { coremgr.Direct, coremgr.Running, coremgr.Home = direct, was, home })
	return hub
}
