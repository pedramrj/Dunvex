// Package coretest puts a stand-in in the place of a core, or of a new Dunvex:
// a small program with a version and a fault.
package coretest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const mark = "\n|a program of the test|" // as in standin

// What can be wrong with a core.
const (
	Refuses = "refuses" // it takes no config
	Dies    = "dies"    // it takes the config and dies when it starts
	NoPort  = "no port" // another program holds its port
	Slow    = "slow"    // a Dunvex that does not come to an end with its cores
)

var standin = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "dunvex-standin")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "standin")
	out, err := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", path, "github.com/pedramrj/dunvex/internal/coretest/standin").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, out)
	}
	return os.ReadFile(path)
})

// Program is a stand-in of a version, with a fault ("": none).
func Program(t testing.TB, version, fault string) []byte {
	t.Helper()
	b, err := standin()
	if err != nil {
		t.Fatal(err)
	}
	return append(bytes.Clone(b), mark+version+"|"+fault...)
}

// Put lays a stand-in into dir as the program of that name.
func Put(t testing.TB, dir, name, version, fault string) string {
	t.Helper()
	b := Program(t, version, fault)
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		os.Remove(path) // never into a file that runs
		err := os.WriteFile(path, b, 0o755)
		if err == nil {
			return path
		}
		if i == 30 { // Windows holds on to a program for a moment after it ran
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Lay lays a core down as coremgr.MakeReady does: fetched and tried, for the
// Dunvex of the version given.
func Lay(t testing.TB, bin, dunvex, name, version, fault string) {
	t.Helper()
	next := filepath.Join(bin, "next")
	path := Put(t, next, name, version, fault)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := struct {
		Dunvex string         `json:"dunvex"`
		Cores  map[string]any `json:"cores"`
	}{Cores: map[string]any{}}
	if had, err := os.ReadFile(filepath.Join(next, "cores.json")); err == nil {
		json.Unmarshal(had, &m)
	}
	m.Dunvex = dunvex
	m.Cores[name] = map[string]any{"version": version, "files": map[string]string{filepath.Base(path): fmt.Sprintf("%x", sha256.Sum256(b))}}
	b, _ = json.Marshal(m)
	if err := os.WriteFile(filepath.Join(next, "cores.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Version is the version of the stand-in that lies there ("": none).
func Version(path string) string {
	b, _ := os.ReadFile(path)
	_, said, _ := strings.Cut(string(b[bytes.LastIndex(b, []byte("\n"))+1:]), strings.TrimPrefix(mark, "\n"))
	v, _, _ := strings.Cut(said, "|")
	return v
}
