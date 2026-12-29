// Package coretest is a core of the test's own: the test's program itself,
// under the name of Xray, sing-box or another, with a version and a fault.
package coretest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/guard"
)

// The end of a core's file says what it is: mark, version, fault.
const mark = "\n|a core of the test|"

// What can be wrong with a core.
const (
	Refuses = "refuses" // it takes no config
	Dies    = "dies"    // it takes the config and dies when it starts
	NoPort  = "no port" // another program holds its port
)

// Main answers as a core when the program was started as one (first thing in TestMain).
func Main() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	if version, fault, ok := read(self); ok {
		os.Exit(run(strings.TrimSuffix(filepath.Base(self), ".exe"), version, fault, os.Args[1:]))
	}
}

func read(path string) (version, fault string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	end := make([]byte, 200)
	if st, err := f.Stat(); err == nil {
		f.ReadAt(end, max(0, st.Size()-int64(len(end))))
	}
	_, said, ok := strings.Cut(string(end), mark)
	version, fault, _ = strings.Cut(strings.TrimRight(said, "\x00"), "|")
	return version, fault, ok
}

// run says the core's version, or takes a config and runs until it is stopped.
// It refuses a config with a field "bad", and one that needs a list which does
// not lie beside its own data.
func run(name, version, fault string, args []string) int {
	last := ""
	if len(args) > 0 {
		last = args[len(args)-1]
	}
	if last == "version" || last == "--version" {
		switch name {
		case "xray":
			fmt.Printf("Xray %s (Xray, Penetrates Everything.)\n", version)
		case "sing-box":
			fmt.Printf("sing-box version %s\n\nTags: with_quic,with_v2ray_api\n", version)
		case "cloudflared":
			fmt.Printf("cloudflared version %s (built 2026-11-20)\n", version)
		default:
			fmt.Println(version)
		}
		return 0
	}
	cfg, err := os.ReadFile(last)
	switch {
	case err != nil && (name == "xray" || name == "sing-box"):
		fmt.Println(err)
		return 1
	case strings.Contains(string(cfg), `"bad":`), fault == Refuses:
		fmt.Println("Failed to start: main: failed to load config files")
		return 1
	case strings.Contains(string(cfg), "ext:"+guard.DatName):
		if _, err := os.Stat(filepath.Join(os.Getenv("XRAY_LOCATION_ASSET"), guard.DatName)); err != nil {
			fmt.Println(err)
			return 1
		}
	}
	if slices.Contains(args, "check") || slices.Contains(args, "-test") {
		return 0
	}
	switch fault {
	case Dies:
		fmt.Println("panic: runtime error: invalid memory address")
		return 2
	case NoPort:
		fmt.Println("Failed to start: listen tcp 0.0.0.0:443: bind: address already in use")
		return 23
	}
	time.Sleep(10 * time.Minute)
	return 0
}

// Put lays a core into dir, with a fault ("": none).
func Put(t testing.TB, dir, name, version, fault string) string {
	t.Helper()
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Remove(path) // never into a file that runs
	for i := 0; ; i++ {
		if err = os.WriteFile(path, append(b, mark+version+"|"+fault...), 0o755); err == nil {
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

// Version is the version of the core that lies there ("": none).
func Version(path string) string {
	v, _, _ := read(path)
	return v
}
