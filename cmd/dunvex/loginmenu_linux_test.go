//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The login hook is written, removed and remembered as asked, survives a
// service start only while it is on, and is valid POSIX shell.
func TestLoginMenu(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o700)
	old := loginMenuScript
	loginMenuScript = filepath.Join(dir, "profile.d", "dunvex.sh")
	defer func() { loginMenuScript = old }()
	os.MkdirAll(filepath.Dir(loginMenuScript), 0o755)

	if err := loginMenuCmd(home, []string{"on"}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(loginMenuScript)
	if err != nil || !loginMenuIsOn() {
		t.Fatalf("on: %v", err)
	}
	if !strings.Contains(string(body), "--home '"+home+"' menu") || !strings.Contains(string(body), "SSH_TTY") {
		t.Fatalf("script:\n%s", body)
	}
	if out, err := exec.Command("sh", "-n", loginMenuScript).CombinedOutput(); err != nil {
		t.Fatalf("not valid shell: %v %s", err, out)
	}

	// the shell of every user reads it at login, also when a strict one wrote it
	os.Chmod(loginMenuScript, 0o600)
	if err := loginMenuCmd(home, []string{"on"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(loginMenuScript); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("the script is closed to other users: %v %v", fi.Mode(), err)
	}

	if err := loginMenuCmd(home, []string{"off"}); err != nil {
		t.Fatal(err)
	}
	if loginMenuIsOn() {
		t.Fatal("still on after off")
	}
	if _, err := os.Stat(loginMenuOffMarker(home)); err != nil {
		t.Fatal("off was not remembered")
	}
	if os.Geteuid() == 0 { // the service start puts it back only when it is not turned off
		ensureLoginMenu(home)
		if loginMenuIsOn() {
			t.Fatal("the service start turned it back on")
		}
		os.Remove(loginMenuOffMarker(home))
		ensureLoginMenu(home)
		if !loginMenuIsOn() {
			t.Fatal("the service start did not put it in place")
		}
	}
	if err := loginMenuCmd(home, []string{"sideways"}); err == nil {
		t.Fatal("a wrong word was accepted")
	}
}

// A home with a quote in its path still makes valid shell.
func TestLoginMenuQuoting(t *testing.T) {
	b := loginMenuBody("/usr/local/bin/dunvex", "/srv/it's here")
	f := filepath.Join(t.TempDir(), "x.sh")
	os.WriteFile(f, b, 0o644)
	if out, err := exec.Command("sh", "-n", f).CombinedOutput(); err != nil {
		t.Fatalf("%v %s\n%s", err, out, b)
	}
}
