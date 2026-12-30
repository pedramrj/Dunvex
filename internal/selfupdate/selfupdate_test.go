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
