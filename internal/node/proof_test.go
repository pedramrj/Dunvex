package node

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	if _, err := a.install(coretest.Program(t, "v1.48.0", ""), "v1.48.0", time.Time{}); err != nil {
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

// While a version is on trial, a server takes no other one: the program from
// before stays the one that comes back.
func TestAServerOnTrialTakesNothing(t *testing.T) {
	a, tok, exe, _ := updated(t)
	panel, _, err := LoadOrCreateCert(t.TempDir(), "panel", "dunvex-panel")
	if err != nil {
		t.Fatal(err)
	}
	c, ctx := NewClient(tok.Addr, tok.Fingerprint, panel), context.Background()
	if err := c.Pair(ctx, tok.Secret); err != nil {
		t.Fatal(err)
	}
	next := coretest.Program(t, "v1.49.0", "")
	sum := sha256.Sum256(next)
	if v, err := c.Update(ctx, next, hex.EncodeToString(sum[:]), "v1.49.0", nil); err == nil || !strings.Contains(err.Error(), "on trial") {
		t.Errorf("it took %s: %v", v, err)
	}
	a.Prove(make(chan struct{}), func() error { return errors.New("connection refused") })
	if got := coretest.Version(exe); got != "v1.47.0" {
		t.Errorf("in place is %s", got)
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

// A version from before v1.47 gets no cores ready for the one after it, and
// GitHub can be out of reach at an update. So a server fetches what it lacks
// once its version has proved itself, and one that goes back stays as it was.
func TestAServerGetsTheCoresItLacks(t *testing.T) {
	is := coremgr.CoreVersion("xray")
	for _, c := range []struct {
		name    string
		answers error
		want    string
	}{
		{"it works", nil, is},
		{"it goes back", errors.New("connection refused"), "26.9.30"},
	} {
		a, _, _, _ := updated(t)
		coremgr.Running = a.Version
		bin := a.Mgr.Xray.BinDir
		xray := coretest.Put(t, bin, "xray", "26.9.30", "")
		coretest.Lay(t, bin, a.Version, "xray", is, "") // as if it had come from GitHub by now
		a.Prove(make(chan struct{}), func() error { return c.answers })
		if got := coretest.Version(xray); got != c.want {
			t.Errorf("%s: Xray %s is in use, want %s", c.name, got, c.want)
		}
		said := ""
		for _, e := range a.St.Events(20) {
			if e.Kind == "core" || strings.HasPrefix(e.Message, "new cores") {
				said += e.Kind + ": " + e.Message + "\n"
			}
		}
		if (said == "update: new cores here: xray "+is+"\n") != (c.want == is) {
			t.Errorf("%s: the events say %q", c.name, said)
		}
	}

	// it could not fetch one of them: its status says so, and the panel asks for it again, every night until seven
	{
		a, tok, _, _ := updated(t)
		coremgr.Running = a.Version
		panel, _, err := LoadOrCreateCert(t.TempDir(), "panel", "dunvex-panel")
		if err != nil {
			t.Fatal(err)
		}
		c, ctx := NewClient(tok.Addr, tok.Fingerprint, panel), context.Background()
		if err := c.Pair(ctx, tok.Secret); err != nil {
			t.Fatal(err)
		}
		bin := a.Mgr.Xray.BinDir
		xray := coretest.Put(t, bin, "xray", "26.9.30", "")
		old := func() bool {
			for _, x := range a.Status().Cores {
				if x.Name == "xray" {
					return x.Old
				}
			}
			return false
		}
		if !old() {
			t.Error("the panel does not hear of the old core")
		}
		if err := c.Cores(ctx, time.Hour); err == nil {
			t.Error("a version on trial changes nothing")
		}
		selfupdate.MarkGood()
		coretest.Lay(t, bin, a.Version, "xray", is, "")
		if err := c.Cores(ctx, 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if got := coretest.Version(xray); got != "26.9.30" {
			t.Errorf("the night is over, and Xray %s is in use", got)
		}
		for i := 0; i < 200 && coretest.Version(xray) != is; i++ {
			c.Cores(ctx, time.Hour)
			time.Sleep(100 * time.Millisecond)
		}
		if got := coretest.Version(xray); got != is || old() {
			t.Errorf("asked again: Xray %s is in use", got)
		}
	}

	// the service starts again later, with nothing to prove
	a, _, _, _ := updated(t)
	coremgr.Running = a.Version
	selfupdate.MarkGood()
	xray := coretest.Put(t, a.Mgr.Xray.BinDir, "xray", "26.9.30", "")
	coretest.Lay(t, a.Mgr.Xray.BinDir, a.Version, "xray", is, "")
	a.Prove(make(chan struct{}), func() error { return nil })
	if got := coretest.Version(xray); got != is {
		t.Errorf("a later start: Xray %s is in use, want %s", got, is)
	}
}
