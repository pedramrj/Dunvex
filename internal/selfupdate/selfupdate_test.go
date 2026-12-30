package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A new version that does not come up in MaxStarts starts gives way to the
// previous one; one that comes up is kept.
func TestRollbackAfterFailedStarts(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "dunvex")
	os.WriteFile(exe, []byte("v1.0"), 0o755)
	if err := Prepare(exe, "v1.0", "v1.1"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, []byte("v1.1 (broken)"), 0o755) // the update swaps the binary in
	undone := ""
	guard := func(exe string) bool { return guard(exe, func(version string) { undone += version }) }
	for i := 1; i <= MaxStarts; i++ {
		if guard(exe) {
			t.Fatalf("rolled back at start %d", i)
		}
	}
	if !guard(exe) || undone != "v1.1" {
		t.Fatalf("after the failed starts: what the version changed was undone for %q", undone)
	}
	if b, _ := os.ReadFile(exe); string(b) != "v1.0" {
		t.Errorf("the binary is %q, want the previous one", b)
	}
	if _, err := os.Stat(exe + ".rollback"); err == nil {
		t.Error("the marker should be gone")
	}
	Program = exe
	t.Cleanup(func() { Program = "" })
	if b := RolledBack(); b == nil || b.Version != "v1.1" || !strings.Contains(b.Why, "3 starts") {
		t.Errorf("the rollback should be noted for the next start: %+v", b)
	}
	if guard(exe) {
		t.Error("the previous version must not roll back again")
	}

	// a good update: two starts, then it runs long enough and is kept
	if err := Prepare(exe, "v1.0", "v1.2"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, []byte("v1.2"), 0o755)
	guard(exe)
	guard(exe)
	os.Remove(exe + ".rollback") // MarkGood, for this path
	for i := 0; i < MaxStarts+2; i++ {
		if guard(exe) {
			t.Fatal("a kept version was rolled back")
		}
	}
	if b, _ := os.ReadFile(exe); string(b) != "v1.2" {
		t.Errorf("the good update was not kept: %q", b)
	}
}

// A new version that comes up and does not do its work here goes back at
// once, and the previous one knows which it was and why.
func TestRevert(t *testing.T) {
	Program = filepath.Join(t.TempDir(), "dunvex")
	t.Cleanup(func() { Program = "" })
	os.WriteFile(Program, []byte("v1.0"), 0o755)
	if Pending() != nil {
		t.Error("nothing was updated yet")
	}
	if err := Prepare(Program, "v1.0", "v1.1"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(Program, []byte("v1.1"), 0o755)
	if m := Pending(); m == nil || m.From != "v1.0" || m.To != "v1.1" {
		t.Errorf("waiting for its proof: %+v", m)
	}
	undone := ""
	if err := Revert("two configs do not answer: a, b", func(v string) { undone = v }); err != nil || undone != "v1.1" {
		t.Fatalf("%v, undone %q", err, undone)
	}
	if b, _ := os.ReadFile(Program); string(b) != "v1.0" {
		t.Errorf("in place: %q", b)
	}
	if Pending() != nil {
		t.Error("the previous version has nothing to prove")
	}
	if b := RolledBack(); b == nil || b.Version != "v1.1" || b.Why != "two configs do not answer: a, b" || time.Since(time.Unix(b.At, 0)) > time.Minute {
		t.Errorf("noted: %+v", b)
	}
	if RolledBack() != nil {
		t.Error("it is told twice")
	}

	// a version that was kept can still go back: the panel may find out later
	// that the configs of a server do not answer
	Prepare(Program, "v1.0", "v1.2")
	os.WriteFile(Program, []byte("v1.2"), 0o755)
	MarkGood()
	if err := Revert("late", func(string) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(Program); string(b) != "v1.0" {
		t.Errorf("in place: %q", b)
	}
	// and only once: there is nothing before the one before it
	if err := Revert("again", func(string) {}); err == nil {
		t.Error("it went back twice")
	}

	// what has long been in use stays
	os.WriteFile(Program+".updated", []byte(`{"from":"v1.0","to":"v1.2","at":`+strconv.FormatInt(time.Now().Add(-3*time.Hour).Unix(), 10)+`}`), 0o600)
	if err := Revert("much too late", func(string) {}); err == nil {
		t.Error("a version went back that was in use for hours")
	}
}

// onTrial is a server whose new version has yet to prove itself: v1.0 was
// there, and v1.1 is in its place.
func onTrial(t *testing.T) string {
	t.Helper()
	Program, Running = filepath.Join(t.TempDir(), "dunvex"), "v1.1"
	t.Cleanup(func() { Program, Running = "", "" })
	os.WriteFile(Program, []byte("v1.0"), 0o755)
	if err := Prepare(Program, "v1.0", "v1.1"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(Program, []byte("v1.1"), 0o755)
	return Program
}

func has(t *testing.T, path, want string) {
	t.Helper()
	if b, _ := os.ReadFile(path); string(b) != want {
		t.Errorf("in place: %q, want %q", b, want)
	}
}

// fails starts a version that does not come up until it gives way (at most as
// often as said).
func fails(exe string, most int) (back bool) {
	for i := 0; i < most && !back; i++ {
		back = guard(exe, func(string) {})
	}
	return back
}

// While a version is on trial, the program from before it stays the one that
// is kept, whoever installs something meanwhile.
func TestTheKeptProgramIsTheOldOne(t *testing.T) {
	exe := onTrial(t)
	if err := Unproved(); err == nil || !strings.Contains(err.Error(), "v1.1 ") {
		t.Errorf("nobody hears that it is on trial: %v", err)
	}
	Prepare(exe, "v1.1", "v1.1") // the same update once more
	if err := Revert("x", func(string) {}); err != nil {
		t.Fatal(err)
	}
	has(t, exe, "v1.0")

	exe = onTrial(t)
	Prepare(exe, "v1.0", "v1.1") // by a program that began before the change
	Revert("x", func(string) {})
	has(t, exe, "v1.0")

	exe = onTrial(t)
	Prepare(exe, "v1.1", "v1.2") // the version after it
	os.WriteFile(exe, []byte("v1.2"), 0o755)
	Running = "v1.2"
	if m := Pending(); m == nil || m.From != "v1.0" || m.To != "v1.2" {
		t.Errorf("waiting for its proof: %+v", m)
	}
	Revert("x", func(string) {})
	has(t, exe, "v1.0")

	exe = onTrial(t)
	MarkGood()
	if err := Unproved(); err != nil {
		t.Errorf("it has proved itself: %v", err)
	}
	Prepare(exe, "v1.1", "v1.2")
	has(t, exe+".previous", "v1.1")

	// a proof that never ends keeps no update away for ever
	exe = onTrial(t)
	os.WriteFile(exe+".rollback", []byte(`{"from":"v1.0","to":"v1.1","at":`+strconv.FormatInt(time.Now().Add(-3*time.Hour).Unix(), 10)+`}`), 0o600)
	if err := Unproved(); err != nil {
		t.Errorf("three hours later: %v", err)
	}
}

// Whoever restarts the service, or the server, while a version is on trial says
// nothing about it. Only a start that ends by itself counts.
func TestAStopThatWasAskedFor(t *testing.T) {
	exe := onTrial(t)
	for i := 0; i < 5*MaxStarts; i++ {
		if fails(exe, 1) {
			t.Fatalf("it went back after %d restarts by its owner", i)
		}
		Stopped()
		Stopped() // the signal and the way out both say so
	}
	if m := Pending(); m == nil || m.Starts != 0 {
		t.Errorf("counted: %+v", m)
	}
	if fails(exe, MaxStarts) || !fails(exe, 1) {
		t.Error("starts that end by themselves count as before")
	}

	exe = onTrial(t) // a program that counted no start takes none back
	counted.Store(false)
	os.WriteFile(exe+".rollback", []byte(`{"from":"v1.0","to":"v1.1","starts":2}`), 0o600)
	if Stopped(); Pending().Starts != 2 {
		t.Errorf("counted: %+v", Pending())
	}
}

// The power fails after the note about an update and before the change: the
// version that still runs is on no trial, and none is marked as failed.
func TestCutBeforeTheChange(t *testing.T) {
	exe := onTrial(t)
	os.WriteFile(exe, []byte("v1.0"), 0o755)
	Running = "v1.0"
	if Pending() != nil || Unproved() != nil {
		t.Error("the old version has something to prove")
	}
	if fails(exe, 20) || RolledBack() != nil {
		t.Error("a version is marked as failed that never ran here")
	}
	if _, err := os.Stat(exe + ".rollback"); err == nil {
		t.Error("the note stays")
	}
}

// Going back needs no room on the disk, and neither does counting the starts.
func TestNoRoomToGoBack(t *testing.T) {
	exe := onTrial(t)
	for _, name := range []string{".restore", ".restore.tmp", ".rollback.tmp"} { // nothing new can be written
		os.Mkdir(exe+name, 0o755)
	}
	if !fails(exe, MaxStarts+1) {
		t.Error("it stays, although it does not come up")
	}
	has(t, exe, "v1.0")
	if b := RolledBack(); b == nil || b.Version != "v1.1" || b.To != "v1.0" {
		t.Errorf("noted: %+v", b)
	}
}

// A note that a power cut left empty, or cut short, does not switch the way
// back off.
func TestTheNoteIsCutShort(t *testing.T) {
	for _, left := range []string{"", `{"from":"v1.0","to`} {
		exe := onTrial(t)
		os.WriteFile(exe+".rollback", []byte(left), 0o600)
		if !fails(exe, MaxStarts+1) {
			t.Errorf("%q: it stays, although it does not come up", left)
		}
		has(t, exe, "v1.0")
		Running = "v1.0" // it is back, and says so
		if b := RolledBack(); b == nil || b.Version != "v1.1" || b.To != "v1.0" {
			t.Errorf("noted: %+v", b)
		}

		exe = onTrial(t) // without an old program there is nothing to go back to
		os.WriteFile(exe+".rollback", []byte(left), 0o600)
		os.Remove(exe + ".previous")
		if fails(exe, 20) || Pending() != nil {
			t.Error("it goes back to nothing")
		}
	}
}

// The new program takes the place of the running one, and that one is there
// again when the change fails.
func TestPut(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "dunvex")
	os.WriteFile(exe, []byte("v1.0"), 0o755)
	if err := Put(exe+".next", exe); err == nil {
		t.Error("there is no new program")
	}
	has(t, exe, "v1.0")
	os.WriteFile(exe+".next", []byte("v1.1"), 0o755)
	if err := Put(exe+".next", exe); err != nil {
		t.Fatal(err)
	}
	has(t, exe, "v1.1")
}

// A new version is kept once everything works again that worked before it, and
// not before it has run for a while. One that does not get there goes back.
func TestProve(t *testing.T) {
	try := func(t *testing.T, works func(lived time.Duration) (string, bool)) (back bool, lived time.Duration) {
		t.Helper()
		Program = filepath.Join(t.TempDir(), "dunvex")
		t.Cleanup(func() { Program = "" })
		os.WriteFile(Program, []byte("v1.0"), 0o755)
		if err := Prepare(Program, "v1.0", "v1.1"); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(Program, []byte("v1.1"), 0o755)
		start := time.Unix(1_800_000_000, 0)
		at := start
		back = Prove(context.Background(), Trial{
			Works: func(_ context.Context, lived time.Duration) (string, bool) { return works(lived) },
			Undo:  func(string) {},
			Now:   func() time.Time { return at },
			Wait:  func(_ context.Context, d time.Duration) bool { at = at.Add(d); return true },
		})
		want := "v1.1"
		if back {
			want = "v1.0"
		}
		if b, _ := os.ReadFile(Program); string(b) != want || Pending() != nil {
			t.Errorf("back: %v, in place: %q, still waiting: %v", back, b, Pending())
		}
		return back, at.Sub(start)
	}
	if back, lived := try(t, func(time.Duration) (string, bool) { return "", true }); back || lived < HealthyAfter || lived > HealthyAfter+10*time.Second {
		t.Errorf("everything works: back %v after %s", back, lived)
	}
	slow := func(lived time.Duration) (string, bool) {
		if lived < 3*time.Minute {
			return "xray does not run", true
		}
		return "", true
	}
	if back, lived := try(t, slow); back || lived < 3*time.Minute || lived > 4*time.Minute {
		t.Errorf("it needs three minutes: back %v after %s", back, lived)
	}
	if back, lived := try(t, func(time.Duration) (string, bool) { return "xray does not run", true }); !back || lived < ProveWithin || lived > ProveWithin+time.Minute {
		t.Errorf("it never works: back %v after %s", back, lived)
	}
	if b := RolledBack(); b == nil || b.Version != "v1.1" || b.Why != "xray does not run" {
		t.Errorf("noted: %+v", b)
	}
	fades := func(lived time.Duration) (string, bool) {
		if lived > time.Minute {
			return "xray does not run", true
		}
		return "", true
	}
	if back, _ := try(t, fades); !back {
		t.Error("it stopped working after a minute, and was kept")
	}
	if back, _ := try(t, func(time.Duration) (string, bool) { return "this server has no internet", false }); back {
		t.Error("it went back although nobody could tell whether it works")
	}

	// the service is stopped meanwhile: the next start goes on with it
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	os.WriteFile(Program, []byte("v1.0"), 0o755)
	Prepare(Program, "v1.0", "v1.1")
	if Prove(ctx, Trial{Works: func(context.Context, time.Duration) (string, bool) { return "x", true }, Now: time.Now,
		Wait: func(context.Context, time.Duration) bool { return false }}) || Pending() == nil {
		t.Error("a stopped service decided about the version")
	}
}

// After five starts within ten seconds systemd starts a service no more, and a
// version that goes back may need all of them. The first one that is kept takes
// that limit off a server from before, once, and leaves alone what somebody
// has set himself.
func TestSystemdNeverRefusesAStart(t *testing.T) {
	wasUnit, wasReload := unit, reload
	t.Cleanup(func() { unit, reload = wasUnit, wasReload })
	const old, mine = "[Unit]\nDescription=Dunvex\n\n[Service]\nRestart=always\n", "[Unit]\nStartLimitIntervalSec=0\n"
	for _, c := range []struct {
		name, unit, own string
		lifted          bool
	}{
		{"from before", old, "", true},
		{"beside an owner's own settings", old, "[Service]\nLimitNOFILE=99\n", true},
		{"the limit is off already", mine + old, "", false},
		{"an owner has a limit of his own", old, "[Unit]\n StartLimitIntervalSec = 60\n", false},
		{"no service", "", "", false},
	} {
		dir, reloads := t.TempDir(), 0
		unit, reload = filepath.Join(dir, "dunvex.service"), func() error { reloads++; return nil }
		if c.unit != "" {
			os.WriteFile(unit, []byte(c.unit), 0o644)
		}
		if c.own != "" {
			os.Mkdir(unit+".d", 0o755)
			os.WriteFile(filepath.Join(unit+".d", "override.conf"), []byte(c.own), 0o644)
		}
		lifted := func() bool {
			b, _ := os.ReadFile(filepath.Join(unit+".d", "starts.conf"))
			return strings.HasSuffix(string(b), "\n"+mine)
		}
		if fails(onTrial(t), 9); lifted() || reloads != 0 {
			t.Errorf("%s: a version that went back changed the service", c.name)
		}
		want := 0
		if c.lifted {
			want = 1
		}
		for range 2 { // the version after it has nothing left to do
			if onTrial(t); Pending() == nil {
				t.Fatal("nothing is on trial")
			}
			if MarkGood(); lifted() != c.lifted || reloads != want {
				t.Errorf("%s: lifted %v, and systemd was told %d times", c.name, lifted(), reloads)
			}
		}
		if es, _ := os.ReadDir(dir); c.unit == "" && len(es) != 0 {
			t.Errorf("%s: it left %v", c.name, es)
		}
	}
}

// A new version that hangs before it can say anything goes back as well.
func TestOverdue(t *testing.T) {
	Program = filepath.Join(t.TempDir(), "dunvex")
	left := make(chan int, 1)
	exit = func(code int) { left <- code }
	t.Cleanup(func() { Program, exit = "", os.Exit })
	os.WriteFile(Program, []byte("v1.0"), 0o755)
	Prepare(Program, "v1.0", "v1.1")
	os.WriteFile(Program, []byte("v1.1"), 0o755)
	var busy atomic.Int32
	busy.Store(3) // a restore that must not be cut off
	Overdue(5*time.Millisecond, func() bool { return busy.Add(-1) >= 0 }, func(string) {})
	select {
	case <-left:
	case <-time.After(10 * time.Second):
		t.Fatal("it hangs on")
	}
	if b, _ := os.ReadFile(Program); string(b) != "v1.0" || busy.Load() >= 0 {
		t.Errorf("in place: %q, busy %d", b, busy.Load())
	}

	// a version that was kept is left alone
	Prepare(Program, "v1.0", "v1.1")
	MarkGood()
	Overdue(5*time.Millisecond, func() bool { return false }, func(string) {})
	select {
	case <-left:
		t.Error("a version that was kept went back")
	case <-time.After(200 * time.Millisecond):
	}

	// one that still looks whether everything works is not cut off
	os.WriteFile(Program, []byte("v1.0"), 0o755)
	Prepare(Program, "v1.0", "v1.1")
	ctx, cancel := context.WithCancel(context.Background())
	proved, at := make(chan bool, 1), time.Now()
	go func() {
		proved <- Prove(ctx, Trial{Works: func(context.Context, time.Duration) (string, bool) { return "not yet", true },
			Now: func() time.Time { return at }, Wait: func(ctx context.Context, _ time.Duration) bool { return Wait(ctx, 10*time.Millisecond) }})
	}()
	Overdue(500*time.Millisecond, func() bool { return false }, func(string) {})
	select {
	case <-left:
		t.Error("it went back in the middle of its proof")
	case <-time.After(1500 * time.Millisecond):
	}
	cancel()
	if <-proved || Pending() == nil {
		t.Fatal("the proof did not just stop")
	}
	select {
	case <-left:
	case <-time.After(10 * time.Second):
		t.Error("its proof stopped, and it hangs on")
	}
}
