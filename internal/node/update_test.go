package node

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/release"
)

// Nobody can switch updates off on a server either, so a server that runs a
// release looks at the signature itself: a panel that was broken into cannot
// hand it a program.
func TestServerTakesOnlySignedReleases(t *testing.T) {
	a, tok, dir := startNode(t)
	ctx := context.Background()
	panel, _, _ := LoadOrCreateCert(filepath.Join(dir, "panel"), "panel-client", "dunvex-panel")
	c := NewClient(tok.Addr, tok.Fingerprint, panel)
	if err := c.Pair(ctx, tok.Secret); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "dunvex")
	os.WriteFile(exe, []byte("Dunvex v1.47.0"), 0o755)
	a.Version, a.Executable = "v1.47.0", exe
	a.CheckBinary = func(p string) (string, error) {
		b, _ := os.ReadFile(p)
		return strings.TrimPrefix(string(b), "Dunvex "), nil
	}
	var restarts atomic.Int32
	a.Restart = func() { restarts.Add(1) }
	content := func() string { b, _ := os.ReadFile(exe); return string(b) }

	hub := ghtest.New(t)
	here := []string{runtime.GOOS + "/" + runtime.GOARCH}
	list := func(version, program string) *release.List {
		t.Helper()
		hub.Publish(version, []byte(program), here, nil)
		raw := hub.List(version)
		l, err := release.Open(raw, ed25519.Sign(hub.Key, raw))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	good := list("v1.48.0", "Dunvex v1.48.0")
	older := list("v1.46.0", "Dunvex v1.46.0")
	send := func(bin, version string, l *release.List) error {
		s := sha256.Sum256([]byte(bin))
		_, err := c.Update(ctx, []byte(bin), hex.EncodeToString(s[:]), version, l)
		return err
	}
	for name, c := range map[string]struct {
		bin, version string
		list         *release.List
		why          string
	}{
		"no list":                     {"Dunvex v1.48.0", "v1.48.0", nil, "signed"},
		"another program":             {"Dunvex v1.48.0 forged", "v1.48.0", good, "signed"},
		"an older version":            {"Dunvex v1.46.0", "v1.46.0", older, "older"},
		"the list of another version": {"Dunvex v1.48.0", "v1.48.0", older, "v1.46.0"},
	} {
		if err := send(c.bin, c.version, c.list); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want something about %q", name, err, c.why)
		}
	}
	// signed with a key that this server does not know
	_, foreign, _ := ed25519.GenerateKey(nil)
	raw, _ := good.Raw()
	back := release.Trust(foreign.Public().(ed25519.PublicKey))
	forged, err := release.Open(raw, ed25519.Sign(foreign, raw))
	back()
	if err != nil {
		t.Fatal(err)
	}
	if err := send("Dunvex v1.48.0", "v1.48.0", forged); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("a foreign key: %v", err)
	}
	if content() != "Dunvex v1.47.0" || restarts.Load() != 0 {
		t.Fatal("a refused program changed the server")
	}
	if err := send("Dunvex v1.48.0", "v1.48.0", good); err != nil || content() != "Dunvex v1.48.0" {
		t.Errorf("the signed release: %v, %q", err, content())
	}

	// a program it fetches itself is held against the list in the same way
	a.Version = "v1.48.0"
	next := list("v1.49.0", "Dunvex v1.49.0")
	give := []byte("Dunvex v1.49.0 forged")
	a.Download = func(v string) ([]byte, *release.List, error) {
		if v != "v1.49.0" {
			return nil, nil, errors.New("no such release")
		}
		return give, next, nil
	}
	if _, err := c.Update(ctx, nil, "", "v1.49.0", nil); err == nil || !strings.Contains(err.Error(), "signed") {
		t.Errorf("a forged download: %v", err)
	}
	give = []byte("Dunvex v1.49.0")
	if _, err := c.Update(ctx, nil, "", "v1.49.0", nil); err != nil || content() != "Dunvex v1.49.0" {
		t.Errorf("the signed download: %v, %q", err, content())
	}
}

// The cores of a new version are fetched and tried by that version itself,
// before it takes over. Where it cannot do that, the running one stays.
func TestCoresComeBeforeTheProgram(t *testing.T) {
	was := coremgr.Running
	coremgr.Running = "v1.47.0"
	t.Cleanup(func() { coremgr.Running = was })
	exe := coretest.Put(t, t.TempDir(), "dunvex", "v1.47.0", "")
	a := &Agent{Version: "v1.47.0", Executable: exe}
	if _, err := a.install(coretest.Program(t, "v1.48.0", "the disk is full"), "v1.48.0"); err == nil || !strings.Contains(err.Error(), "the disk is full") {
		t.Errorf("no room for its cores: %v", err)
	}
	if v := coretest.Version(exe); v != "v1.47.0" {
		t.Errorf("and yet %s is in place", v)
	}
	if v, err := a.install(coretest.Program(t, "v1.48.0", ""), "v1.48.0"); err != nil || v != "v1.48.0" || coretest.Version(exe) != "v1.48.0" {
		t.Errorf("%s %v, in place is %s", v, err, coretest.Version(exe))
	}
}
