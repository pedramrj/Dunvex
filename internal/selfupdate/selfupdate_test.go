package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if b := RolledBack(); b == nil || b.Version != "v1.1" || b.Why != "two configs do not answer: a, b" {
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
}
