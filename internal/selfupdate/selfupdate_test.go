package selfupdate

import (
	"os"
	"path/filepath"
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
	if b, _ := os.ReadFile(exe + ".rolled-back"); len(b) == 0 {
		t.Error("the rollback should be noted for the next start")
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
