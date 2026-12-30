package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// saying is what a command says.
func saying(t *testing.T, do func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = w
	err = do()
	os.Stdout = was
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out), err
}

// A Dunvex that is going to take over gets its cores ready while the running
// one goes on: it opens nothing of that one, and a core that it cannot get
// holds nothing up.
func TestPrepareCores(t *testing.T) {
	hub, home := ghtest.New(t), t.TempDir()
	direct, running := coremgr.Direct, coremgr.Running
	coremgr.Direct, coremgr.Running = hub, "v1.48.0"
	t.Cleanup(func() { coremgr.Direct, coremgr.Running = direct, running })
	hub.Down(true)
	_, bin, _ := paths(home)
	coretest.Put(t, bin, "xray", "1.0.0", "")
	out, err := saying(t, func() error { return core(home, []string{"prepare"}) })
	if err != nil || !strings.HasPrefix(out, "left xray ") || strings.Count(out, "\n") != 1 {
		t.Errorf("it says %q, %v", out, err)
	}
	if es, _ := os.ReadDir(home); len(es) != 1 {
		t.Errorf("it made something beside the cores: %v", es)
	}
}

// The cores that were made ready are in use before the first one starts, and a
// version that goes back takes them with it.
func TestCoresComeAndGoWithTheirVersion(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bin, was := filepath.Join(t.TempDir(), "bin"), Version
	Version = "v1.48.0"
	t.Cleanup(func() { Version = was })
	xray := coretest.Put(t, bin, "xray", "26.9.30", "")
	coretest.Lay(t, bin, "v1.48.0", "xray", "26.11.9", "")
	takeCores(st, bin)
	if v := coretest.Version(xray); v != "26.11.9" {
		t.Errorf("in use: %s", v)
	}
	if !slices.ContainsFunc(st.Events(5), func(e store.Event) bool { return e.Kind == "update" && e.Message == "new cores here: xray 26.11.9" }) {
		t.Errorf("the events: %+v", st.Events(5))
	}
	if back := coremgr.PutCoresBack(bin, "v1.48.0"); len(back) != 1 || coretest.Version(xray) != "26.9.30" {
		t.Errorf("back: %v, in use: %s", back, coretest.Version(xray))
	}
}
