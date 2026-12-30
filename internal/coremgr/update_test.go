package coremgr

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/ghtest"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// here is this system, for which the test's releases are made.
var here = runtime.GOOS + "/" + runtime.GOARCH

// github is a GitHub of the test's own, for a program of the version given.
// It returns the path of a running program that the test may replace.
func github(t *testing.T, running string) (*ghtest.Hub, string) {
	t.Helper()
	hub := ghtest.New(t)
	was, wasRunning, wasHome := Direct, Running, Home
	Direct, Running, Home = hub, running, folder(t)
	t.Cleanup(func() { Direct, Running, Home = was, wasRunning, wasHome })
	exe := filepath.Join(folder(t), exe("dunvex"))
	if err := os.WriteFile(exe, []byte("the running one"), 0o755); err != nil {
		t.Fatal(err)
	}
	return hub, exe
}

// program is the test's own program, which says what DUNVEX_TEST_SAYS has.
func program(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSignedReleaseTakesThePlace(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	bin := program(t)
	hub.Publish("v1.48.0", bin, []string{here}, nil)
	hub.Sign("v1.48.0")
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")

	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "the running one" {
		t.Fatal("the running program was replaced while the new one was only being fetched")
	}
	if err := r.swap(exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != string(bin) || read(t, exe+".previous") != "the running one" {
		t.Error("the new program is not in its place, or the old one was not kept")
	}
	if l, err := release.Kept(lists(), "v1.48.0"); err != nil || l.Version != "v1.48.0" {
		t.Errorf("the signed list was not kept for the other servers: %v", err)
	}
}

// What was fetched in the evening is not fetched again at night.
func TestFetchedOnce(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	for i, want := range []bool{true, false} {
		r, err := Newest()
		if err != nil {
			t.Fatal(err)
		}
		hub.Asked()
		if err := r.fetch(exe); err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(hub.Asked(), func(u string) bool { return strings.HasSuffix(u, ".tar.gz") }); got != want {
			t.Errorf("time %d: the archive was fetched: %v, want %v", i+1, got, want)
		}
	}
}

// Nobody can switch the nightly update off, so nothing but a signed release
// may come in through it.
func TestNothingUnsignedComesIn(t *testing.T) {
	_, foreign, _ := ed25519.GenerateKey(nil)
	for name, c := range map[string]struct {
		do   func(*ghtest.Hub)
		want error // nil: any
	}{
		"not signed yet": {func(h *ghtest.Hub) {}, release.ErrUnsigned},
		"signature gone": {func(h *ghtest.Hub) { h.Sign("v1.48.0"); h.Unsign("v1.48.0") }, release.ErrUnsigned},
		"a foreign key":  {func(h *ghtest.Hub) { l := h.List("v1.48.0"); h.Put("v1.48.0", l, ed25519.Sign(foreign, l)) }, release.ErrForged},
		"another version's": {func(h *ghtest.Hub) {
			h.Publish("v1.40.0", []byte("old"), []string{here}, nil)
			l := h.List("v1.40.0")
			h.Publish("v1.48.0", []byte("x"), []string{here}, nil)
			h.Put("v1.48.0", l, nil)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			hub, _ := github(t, "v1.47.0")
			hub.Publish("v1.48.0", []byte("x"), []string{here}, nil)
			c.do(hub)
			r, err := Newest()
			if err == nil || c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("offered %v, %v; want %v", r, err, c.want)
			}
			if tag, err := LatestDunvex(); err == nil {
				t.Errorf("%s was announced", tag)
			}
		})
	}
}

// Whoever holds the GitHub account can change the archive, its digest and its
// .sha256 together. The signed list still knows better.
func TestReplacedFileIsRefused(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	name := release.Archive(runtime.GOOS, runtime.GOARCH)
	forged := ghtest.Archive("dunvex", append(program(t), " and more"...))
	hub.Replace("v1.48.0", name, forged)
	hub.Replace("v1.48.0", name+".sha256", []byte(ghtest.Sum(forged)+"  "+name+"\n"))
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err == nil || !strings.Contains(err.Error(), "signed") {
		t.Errorf("a replaced archive: %v", err)
	}
	if _, err := os.Stat(nextTo(exe)); err == nil {
		t.Error("the replaced program lies ready")
	}
}

// What lay beside the running program for hours is looked at again before it
// takes its place.
func TestSwapLooksAgain(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nextTo(exe), []byte("something else"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.swap(exe); err == nil {
		t.Error("a program that changed on the disk took the place")
	}
	if read(t, exe) != "the running one" {
		t.Error("the running program is gone")
	}
}

func TestNeverOlderThanTheRunningOne(t *testing.T) {
	hub, exe := github(t, "v1.49.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err == nil || !strings.Contains(err.Error(), "older") {
		t.Errorf("fetch: %v", err)
	}
	if err := r.swap(exe); err == nil || !strings.Contains(err.Error(), "older") {
		t.Errorf("swap: %v", err)
	}
}

// A program that is signed and does not run here, or says another version,
// stays out as well.
func TestProgramMustSayItsVersion(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	for _, says := range []string{"Dunvex v1.48.01 by Pedram\n", "Dunvex dev\n", ""} {
		t.Setenv("DUNVEX_TEST_SAYS", says)
		r, err := Newest()
		if err != nil {
			t.Fatal(err)
		}
		if err := r.fetch(exe); err == nil {
			t.Errorf("a program that says %q lies ready", says)
		}
		if _, err := os.Stat(nextTo(exe)); err == nil {
			t.Errorf("a program that says %q was left there", says)
		}
	}
}

// A development build takes what it took before: any release with a digest.
func TestDevelopmentBuildNeedsNoSignature(t *testing.T) {
	hub, exe := github(t, "dev")
	hub.Publish("v1.40.0", program(t), []string{here}, nil)
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.40.0 by Pedram\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.fetch(exe); err != nil {
		t.Fatal(err)
	}
	if err := r.swap(exe); err != nil {
		t.Fatal(err)
	}
	if tag, err := LatestDunvex(); err != nil || tag != "v1.40.0" {
		t.Errorf("announced %q, %v", tag, err)
	}
}

// The panel also fetches the program for servers of another system, and the
// list of the version it runs itself.
func TestProgramForAnotherSystem(t *testing.T) {
	hub, _ := github(t, "v1.48.0")
	hub.Publish("v1.48.0", []byte("the program"), []string{"linux/amd64", "linux/arm64"}, nil)
	hub.Sign("v1.48.0")
	hub.Publish("v1.49.0", []byte("the next one"), []string{"linux/amd64"}, nil)
	r, err := Tagged("v1.48.0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Program("linux", "arm64")
	if err != nil || string(b) != "the program" {
		t.Errorf("for arm64: %q %v", b, err)
	}
	if _, err := r.Program("linux", "riscv64"); err == nil {
		t.Error("a system without a file has a program")
	}
	hub.Down(true)
	if r, err := Tagged("v1.48.0"); err != nil || r.List == nil {
		t.Errorf("the list was here already, and GitHub is asked again: %v", err)
	}
}

// "dunvex update" while the version that it brought is still on trial changes
// nothing: the program from before it stays the one that comes back.
func TestUpdateWhileOnTrial(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	bin := program(t)
	hub.Publish("v1.48.0", bin, []string{here}, nil)
	hub.Sign("v1.48.0")
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	selfupdate.Program = exe
	t.Cleanup(func() { selfupdate.Program = "" })
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	if v, err := UpdateSelf(); err != nil || v != "v1.48.0" {
		t.Fatalf("%s %v", v, err)
	}
	// somebody else had fetched it as well, before the change
	if err := os.WriteFile(nextTo(exe), bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.swap(exe); err != nil {
		t.Errorf("it is there already: %v", err)
	}
	if got := read(t, exe+".previous"); got != "the running one" {
		t.Fatal("the program from before the update is lost")
	}
	Running = "v1.48.0"
	if v, err := UpdateSelf(); err == nil || !strings.Contains(err.Error(), "on trial") {
		t.Errorf("the second time: %s %v", v, err)
	}
	if err := selfupdate.Revert("xray does not run", func(string) {}); err != nil || read(t, exe) != "the running one" {
		t.Errorf("the version from before is not back: %v", err)
	}

	// and once it has proved itself, there is nothing to do
	os.WriteFile(exe, bin, 0o755)
	os.WriteFile(exe+".previous", []byte("the one before"), 0o755)
	if v, err := UpdateSelf(); v != "v1.48.0" || !errors.Is(err, ErrHere) {
		t.Errorf("the newest runs here already: %s %v", v, err)
	}
	if read(t, exe+".previous") != "the one before" {
		t.Error("the kept program was replaced by the running one")
	}
}

// Where there is no room for all that an update writes, nothing is written.
// And what was fetched for a change that fails does not stay on the disk.
func TestNoRoomForAnUpdate(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	given := filepath.Join(folder(t), "given")
	t.Setenv("DUNVEX_TEST_GIVEN", given)
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\n")
	free, was := int64(150<<20), selfupdate.Disk
	selfupdate.Disk = func(string) (string, int64, bool) { return "one", free, true }
	selfupdate.Program = exe
	t.Cleanup(func() { selfupdate.Program, selfupdate.Disk = "", was })
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	r.Beside = map[string]int64{"backups": 60 << 20}
	hub.Asked()
	if _, err := r.prepare(exe); !errors.Is(err, selfupdate.ErrFull) || len(hub.Asked()) != 0 {
		t.Errorf("no room for the backup: %v", err)
	}
	r.Beside = nil
	if _, err := r.prepare(exe); err != nil || read(t, nextTo(exe)) == "" {
		t.Errorf("there is room without it: %v", err)
	}
	if got := strings.Split(strings.TrimSpace(read(t, given)), "\n"); !strings.HasSuffix(got[len(got)-1], " core prepare 15") {
		t.Errorf("the new program was told %q: its cores have to leave room for a copy of the running one", got)
	}
	free = 50 << 20 // meanwhile somebody else filled the disk
	if _, err := UpdateSelf(); !errors.Is(err, selfupdate.ErrFull) {
		t.Errorf("no room for the kept program: %v", err)
	}
	if _, err := os.Stat(nextTo(exe)); err == nil {
		t.Error("the new program stays on the full disk")
	}

	free = 1 << 30
	os.MkdirAll(filepath.Join(exe+".previous", "full"), 0o755) // the change fails
	if _, err := UpdateSelf(); err == nil || read(t, exe) != "the running one" {
		t.Errorf("the change: %v", err)
	}
	if _, err := os.Stat(nextTo(exe)); err == nil {
		t.Error("the new program stays after a change that failed")
	}
}

// Everything that takes time is done before: the new program is fetched and
// gets its own cores ready, while the running one goes on. Only the change of
// place is left for the night.
func TestPreparedBefore(t *testing.T) {
	hub, exe := github(t, "v1.47.0")
	hub.Publish("v1.48.0", program(t), []string{here}, nil)
	hub.Sign("v1.48.0")
	given := filepath.Join(folder(t), "given")
	t.Setenv("DUNVEX_TEST_GIVEN", given)
	t.Setenv("DUNVEX_TEST_SAYS", "Dunvex v1.48.0 by Pedram\nready xray 26.11.9\nleft mtg no way to GitHub: timeout\n")
	r, err := Newest()
	if err != nil {
		t.Fatal(err)
	}
	left, err := r.prepare(exe)
	if err != nil || len(left) != 1 || left["mtg"] != "no way to GitHub: timeout" {
		t.Errorf("left behind: %v %v", left, err)
	}
	if got := strings.Split(strings.TrimSpace(read(t, given)), "\n"); got[len(got)-1] != "--home "+Home+" core prepare 15" { // as many bytes as the running one has
		t.Errorf("the new program was told %q", got)
	}
	if read(t, exe) != "the running one" {
		t.Error("the running program was touched")
	}
	// one that cannot do it is not fit to take over
	t.Setenv("DUNVEX_TEST_EXIT", "core prepare 15")
	if _, err := r.prepare(exe); err == nil {
		t.Error("a program that fails at it counts as ready")
	}
}
