package server

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/warp"
)

// A panel that is cut off from GitHub is updated all the same: a server abroad
// fetches the files. The relays, which stand inside the country, are left alone.
func TestNightWithoutGitHub(t *testing.T) {
	n := newNight(t)
	was := coremgr.Ways
	coremgr.Ways = n.WaysToGitHub
	t.Cleanup(func() { coremgr.Ways = was })
	for _, name := range []string{"Tehran", "Vienna", "Frankfurt", "Helsinki"} {
		role := store.RoleServer
		if name == "Tehran" {
			role = store.RoleRelay
		}
		x := n.server(t, name, role, "v1.47.0")
		x.gone, x.blocked = name == "Vienna", name == "Frankfurt"
	}
	n.Server.hub().round()
	n.out(t, "v1.48.0", "")
	n.hub.Down(true)
	n.until(4, 0)
	if n.restarts.Load() != 1 || coretest.Version(n.exe) != "v1.48.0" {
		t.Errorf("%d restarts, the program is %s; %s", n.restarts.Load(), coretest.Version(n.exe), n.said("update"))
	}
	if !slices.Contains(n.fetched, "Helsinki") || slices.Contains(n.fetched, "Tehran") || slices.Contains(n.fetched, "Vienna") {
		t.Errorf("asked: %v", n.fetched)
	}
}

// Its own way out comes before its servers, where it has one.
func TestWaysToGitHub(t *testing.T) {
	n := newNight(t)
	names := func() string {
		var out []string
		for _, w := range n.WaysToGitHub() {
			out = append(out, w.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names(); got != "" {
		t.Errorf("a panel with nothing but itself: %s", got)
	}
	for _, name := range []string{"Frankfurt", "Helsinki", "Paris", "Vienna"} {
		n.server(t, name, store.RoleServer, "v1.47.0")
	}
	n.Server.hub().round()
	routing.SaveAccount(n.St, &warp.Account{PrivateKey: "x", PeerKey: "y"})
	if got := names(); got != "WARP Frankfurt Helsinki Paris" { // GitHub itself may be down: not all of them wait for it
		t.Errorf("ways: %s", got)
	}
}

// A server that runs on another system than this panel fetches the program for
// it itself. Where it cannot reach GitHub, the panel does that and sends it.
func TestAnotherSystemWithoutGitHub(t *testing.T) {
	n := newNight(t)
	n.Version = "v1.48.0"
	other := "arm64"
	if runtime.GOARCH == other {
		other = "amd64"
	}
	n.hub.Publish("v1.48.0", []byte("the program for "+other), []string{runtime.GOOS + "/" + other}, nil)
	n.hub.Sign("v1.48.0")
	for name, blocked := range map[string]bool{"Helsinki": false, "Tehran": true} {
		x := n.server(t, name, store.RoleRelay, "v1.47.0")
		x.arch, x.blocked = other, blocked
		n.Server.hub().round()
		if res := n.updateOne(context.Background(), x.Node); res.Error != "" || res.Version != "v1.48.0" {
			t.Errorf("%s: %+v", name, res)
		}
		if want := map[bool]string{true: "the program for " + other}[blocked]; x.got != want {
			t.Errorf("%s got %q from the panel", name, x.got)
		}
	}

	n.hub.Down(true)
	x := n.server(t, "Ahvaz", store.RoleRelay, "v1.47.0")
	x.arch, x.blocked = other, true
	n.Server.hub().round()
	if res := n.updateOne(context.Background(), x.Node); !strings.Contains(res.Error, "i/o timeout") || !strings.Contains(res.Error, "no way to") {
		t.Errorf("neither of them reaches GitHub: %+v", res)
	}
}
