package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/guard"
)

// A new core is tried with the config the server runs, from the folder it
// waits in, and nothing of the server is touched by that.
func TestTry(t *testing.T) {
	bin, run := t.TempDir(), t.TempDir()
	next := filepath.Join(bin, "next")
	coretest.Put(t, next, "xray", "26.11.9", "")
	coretest.Put(t, next, "mtg", "2.3.0", "")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names := func(dir string) string {
		es, _ := os.ReadDir(dir)
		return fmt.Sprint(es)
	}
	before := names(next)
	if err := Try("xray", next, bin, run); err != nil {
		t.Errorf("a server that has no config yet: %v", err)
	}
	write(filepath.Join(bin, guard.DatName), "lists")
	write(filepath.Join(run, "xray.json"), `{"routing": "ext:`+guard.DatName+`:ADS"}`)
	if err := Try("xray", next, bin, run); err != nil {
		t.Errorf("a config that is fine: %v", err)
	}
	write(filepath.Join(run, "xray.json"), `{"bad": 1}`)
	if err := Try("xray", next, bin, run); err == nil || !strings.Contains(err.Error(), "failed to load config") {
		t.Errorf("a config that the new core refuses: %v", err)
	}
	if after := names(next); after != before || names(run) != "[- xray.json]" {
		t.Errorf("trying left something: %s, %s", after, names(run))
	}
	if err := Try("mtg", next, bin, run); err != nil {
		t.Errorf("a core without a check of its own: %v", err)
	}
	if err := os.WriteFile(filepath.Join(next, filepath.Base(coretest.Put(t, t.TempDir(), "xray", "26.11.9", ""))), []byte("not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Try("xray", next, bin, run); err == nil || !strings.Contains(err.Error(), "does not run") {
		t.Errorf("a file that is no program: %v", err)
	}
}

// A server may run a core that is newer than the one of this release. It is
// left alone until it does not get along: then the release's own one, which
// waits beside it, takes over by itself.
func TestTheReserveTakesOver(t *testing.T) {
	core := func(fault string) (*Core, *atomic.Int32) {
		bin, run := t.TempDir(), t.TempDir()
		c := &Core{Name: "xray", BinDir: bin, ConfigPath: filepath.Join(run, "xray.json")}
		coretest.Put(t, bin, "xray", "26.12.22", fault)
		t.Cleanup(c.Stop)
		return c, new(atomic.Int32)
	}

	c, asked := core(coretest.Refuses)
	if err := c.Apply([]byte("{}")); err == nil {
		t.Fatal("a refused config was applied")
	}
	c.Reserve = func() bool { asked.Add(1); coretest.Put(t, c.BinDir, "xray", "26.11.9", ""); return true }
	if err := c.Apply([]byte("{}")); err != nil || !c.Running() || asked.Load() != 1 {
		t.Errorf("a core that refuses the config: %v, runs %v, asked %d times", err, c.Running(), asked.Load())
	}
	if err := c.Apply([]byte(`{"log": 1}`)); err != nil || asked.Load() != 1 {
		t.Errorf("one that takes it: %v, asked %d times", err, asked.Load())
	}

	c, asked = core(coretest.Dies)
	c.Reserve = func() bool { asked.Add(1); coretest.Put(t, c.BinDir, "xray", "26.11.9", ""); return true }
	if err := c.Apply([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	for i := 0; i < 80 && !c.Running(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !c.Running() || asked.Load() != 1 {
		t.Errorf("a core that dies at its start: runs %v, asked %d times", c.Running(), asked.Load())
	}

	c, asked = core(coretest.NoPort)
	c.Reserve = func() bool { asked.Add(1); return false }
	c.Apply([]byte("{}"))
	time.Sleep(2 * time.Second)
	if asked.Load() != 0 {
		t.Error("another program holds the port: no other core would help")
	}
}
