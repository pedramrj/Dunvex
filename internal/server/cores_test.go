package server

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// An update of a core stopped it first and downloaded afterwards, so everybody on
// it was offline for as long as GitHub took, also when nothing came of it. What
// runs goes on until the new version is there, and a failed download changes nothing.
func TestACoreRunsWhileItsNewVersionComes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps the file of a running program locked: there it is stopped first")
	}
	srv, _, owner, _ := safetyServer(t)
	core := srv.Mgr.Xray
	program := func(version string) { // a program that says it is Xray, and runs until it is stopped
		script := "#!/bin/sh\ncase \"$*\" in version) echo Xray " + version + ";; *-test*) ;; *) exec sleep 600;; esac\n"
		tmp := core.Bin() + ".new"
		if err := errors.Join(os.MkdirAll(core.BinDir, 0o755), os.MkdirAll(filepath.Dir(core.ConfigPath), 0o755), os.WriteFile(tmp, []byte(script), 0o755), os.Rename(tmp, core.Bin())); err != nil {
			t.Fatal(err)
		}
	}
	program("1.0.0")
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
	coreInstallers["xray"] = func(string) (string, error) {
		ran = core.Running()
		program("2.0.0")
		return "2.0.0", nil
	}
	if code, out := owner.do("POST", "/cores/xray/install", map[string]any{}); code != 200 || out["version"] != "2.0.0" {
		t.Errorf("the update: %d %v", code, out)
	}
	if !ran || !core.Running() || core.StartedAt().Equal(began) || core.Version() != "2.0.0" {
		t.Errorf("the update: it ran meanwhile %v, runs after it %v, is the new one %v, version %q", ran, core.Running(), !core.StartedAt().Equal(began), core.Version())
	}
}
