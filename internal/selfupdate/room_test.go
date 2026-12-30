package selfupdate

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// What goes onto one disk counts together, and some of it stays free: a
// database may live there. Where nobody can tell, the update goes on.
func TestRoom(t *testing.T) {
	was := Disk
	t.Cleanup(func() { Disk = was })
	free := map[string]int64{"one": 300 << 20, "two": 150 << 20}
	Disk = func(dir string) (string, int64, bool) {
		disk, _, _ := strings.Cut(dir, "/")
		left, ok := free[disk]
		return disk, left, ok
	}
	for _, c := range []struct {
		need map[string]int64
		full bool
	}{
		{map[string]int64{"one/bin": 100 << 20, "one/backups": 90 << 20}, false},
		{map[string]int64{"one/bin": 150 << 20, "one/backups": 60 << 20}, true},
		{map[string]int64{"one/bin": 100 << 20, "two/backups": 60 << 20}, true},
		{map[string]int64{"nobody/knows": 1 << 40}, false},
	} {
		if err := Room(c.need); errors.Is(err, ErrFull) != c.full {
			t.Errorf("%v: %v", c.need, err)
		}
	}

	Disk = was
	dir := t.TempDir()
	here, left, ok := Disk(dir)
	if ok != (runtime.GOOS == "linux") || ok && left <= 0 {
		t.Errorf("%s is on %q with %d bytes free, %v", dir, here, left, ok)
	}
	if disk, _, _ := Disk(filepath.Join(dir, "not", "there", "yet")); disk != here {
		t.Errorf("a folder that is still to come is on %q, not on %q", disk, here)
	}
}

// A full disk is one sentence, whoever says it and with whatever file.
func TestFull(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("keeping the current binary: %w", syscall.ENOSPC),
		errors.New("cannot write the new binary: write /usr/local/bin/dunvex.update: no space left on device"), // a server on v1.46.2
		errors.New("the backup before it failed: pg_dump: error: could not write to file: No space left on device"),
		fmt.Errorf("Dunvex v1.48.0 was not installed: %w", ErrFull),
	} {
		if !errors.Is(Full(err), ErrFull) {
			t.Errorf("%v is %v", err, Full(err))
		}
	}
	other := errors.New("it is not offered any more")
	if Full(other) != other || Full(nil) != nil {
		t.Errorf("%v, %v", Full(other), Full(nil))
	}
}
