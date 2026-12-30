package node

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// updated is a server right after its restart into v1.48.0, and what it ran before.
func updated(t *testing.T) (a *Agent, tok Token, exe string, restarts *atomic.Int32) {
	t.Helper()
	was := coremgr.Running
	coremgr.Running = "v1.47.0"
	exe = coretest.Put(t, t.TempDir(), "dunvex", "v1.47.0", "")
	selfupdate.Program = exe
	t.Cleanup(func() { coremgr.Running, selfupdate.Program = was, "" })
	a, tok, _ = startNode(t)
	a.Version = "v1.47.0"
	if _, err := a.install(coretest.Program(t, "v1.48.0", ""), "v1.48.0"); err != nil {
		t.Fatal(err)
	}
	restarts = &atomic.Int32{}
	a.Version, a.Restart = "v1.48.0", func() { restarts.Add(1) }
	at := time.Now()
	a.now = func() time.Time { return at }
	a.wait = func(_ context.Context, d time.Duration) bool { at = at.Add(d); return true }
	return a, tok, exe, restarts
}

// A server finds out for itself whether its new version does its work there,
// and tells the panel how far it is.
func TestAServerProvesItself(t *testing.T) {
	a, _, exe, restarts := updated(t)
	if s := a.Status(); !s.Proving {
		t.Error("the panel is not told that this version has yet to prove itself")
	}
	a.Prove(make(chan struct{}), func() error { return nil })
	if s := a.Status(); s.Proving || restarts.Load() != 0 || coretest.Version(exe) != "v1.48.0" {
		t.Errorf("everything works: %d restarts, in place is %s", restarts.Load(), coretest.Version(exe))
	}

	a, _, exe, restarts = updated(t)
	a.Prove(make(chan struct{}), func() error { return errors.New("connection refused") })
	if restarts.Load() != 1 || coretest.Version(exe) != "v1.47.0" {
		t.Fatalf("its port is closed: %d restarts, in place is %s", restarts.Load(), coretest.Version(exe))
	}
	a.Back = selfupdate.RolledBack() // as the version before it does at its start
	if s := a.Status(); s.Back == nil || s.Back.Version != "v1.48.0" || !strings.Contains(s.Back.Why, "connection refused") {
		t.Errorf("the panel is told %+v", s.Back)
	}
}

// The panel looks at the configs of a server from outside. It can send the
// server back when they do not answer any more, but not long after the update.
func TestThePanelSendsAServerBack(t *testing.T) {
	a, tok, exe, restarts := updated(t)
	panel, _, err := LoadOrCreateCert(t.TempDir(), "panel", "dunvex-panel")
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(tok.Addr, tok.Fingerprint, panel)
	ctx := context.Background()
	if err := c.Back(ctx, "x"); err == nil {
		t.Fatal("anybody can send a server back")
	}
	if err := c.Pair(ctx, tok.Secret); err != nil {
		t.Fatal(err)
	}
	a.Prove(make(chan struct{}), func() error { return nil })
	if err := c.Back(ctx, "no answer any more from A"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && restarts.Load() == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if b := selfupdate.RolledBack(); restarts.Load() != 1 || coretest.Version(exe) != "v1.47.0" || b == nil || b.Why != "no answer any more from A" {
		t.Errorf("%d restarts, in place is %s, noted %+v", restarts.Load(), coretest.Version(exe), b)
	}
	if err := c.Back(ctx, "x"); err == nil {
		t.Error("it went back twice")
	}
}
