package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
)

// An update of a core stopped it first and downloaded afterwards, so everybody on
// it was offline for as long as GitHub took, also when nothing came of it. What
// runs goes on until the new version is there, and a failed download changes nothing.
// One that does not run on this server gives way to the one before it.
func TestACoreRunsWhileItsNewVersionComes(t *testing.T) {
	was := coremgr.Running
	coremgr.Running = "v1.48.0"
	t.Cleanup(func() { coremgr.Running = was })
	srv, _, owner, _ := safetyServer(t)
	core := srv.Mgr.Xray
	coretest.Put(t, core.BinDir, "xray", "1.0.0", "")
	os.MkdirAll(filepath.Dir(core.ConfigPath), 0o755)
	t.Cleanup(core.Stop)
	if code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "vless-reality-xhttp", "port": 24443, "params": map[string]any{"sni": "www.example.org"}}); code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := owner.do("POST", "/users", map[string]any{"name": "ali"}); code != 200 { // a core without users stays off
		t.Fatalf("user: %d %v", code, out)
	}
	if err := srv.Mgr.Apply(); err != nil {
		t.Fatal(err)
	}
	began := core.StartedAt()
	if !core.Running() || core.Version() != "1.0.0" {
		t.Fatalf("before: %+v", core.Status())
	}

	download := coreInstallers["xray"]
	t.Cleanup(func() { coreInstallers["xray"] = download })
	ran := false
	coreInstallers["xray"] = func(string) (string, error) {
		ran = core.Running()
		return "", errors.New("download Xray-linux-64.zip: 504 Gateway Timeout")
	}
	if code, _ := owner.do("POST", "/cores/xray/install", map[string]any{}); code != 500 {
		t.Errorf("a failed download: %d, want 500", code)
	}
	if !ran || !core.Running() || !core.StartedAt().Equal(began) {
		t.Errorf("a failed download: it ran meanwhile %v, runs after it %v, was started again %v", ran, core.Running(), !core.StartedAt().Equal(began))
	}

	ran = false
	coreInstallers["xray"] = func(bin string) (string, error) {
		ran = core.Running()
		coretest.Lay(t, bin, coremgr.Running, "xray", "2.0.0", "")
		return "2.0.0", took(coremgr.TakeCores(bin, coremgr.Running))
	}
	if code, out := owner.do("POST", "/cores/xray/install", map[string]any{}); code != 200 || out["version"] != "2.0.0" {
		t.Errorf("the update: %d %v", code, out)
	}
	if !ran || !core.Running() || core.StartedAt().Equal(began) || core.Version() != "2.0.0" {
		t.Errorf("the update: it ran meanwhile %v, runs after it %v, is the new one %v, version %q", ran, core.Running(), !core.StartedAt().Equal(began), core.Version())
	}

	// the version is there already: nobody is cut off for nothing
	began = core.StartedAt()
	coreInstallers["xray"] = func(string) (string, error) { return "2.0.0", nil }
	if code, out := owner.do("POST", "/cores/xray/install", map[string]any{}); code != 200 || out["version"] != "2.0.0" {
		t.Errorf("nothing newer: %d %v", code, out)
	}
	if !core.Running() || !core.StartedAt().Equal(began) {
		t.Errorf("nothing newer: it runs %v, was started again %v", core.Running(), !core.StartedAt().Equal(began))
	}

	// one that does not run here: people go on with the one before it, and the owner reads why
	coremgr.Running = "v1.49.0" // a Dunvex has one version of a core: this is the next one
	coreInstallers["xray"] = func(bin string) (string, error) {
		coretest.Lay(t, bin, coremgr.Running, "xray", "3.0.0", coretest.Dies)
		return "3.0.0", took(coremgr.TakeCores(bin, coremgr.Running))
	}
	code, out := owner.do("POST", "/cores/xray/install", map[string]any{})
	if why, _ := out["error"].(string); code != 500 || !strings.Contains(why, "invalid memory address") {
		t.Errorf("a core that does not run here: %d %v", code, out)
	}
	if !core.Running() || core.Version() != "2.0.0" {
		t.Errorf("a core that does not run here: %+v", core.Status())
	}
}

func took(cores []string) error {
	if len(cores) != 1 {
		return errors.New("the test's core was not taken")
	}
	return nil
}
