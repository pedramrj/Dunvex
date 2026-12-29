// Package selfupdate makes Dunvex's own updates safe to take back on their
// own: before a new binary replaces the running one, the old one is kept as
// <exe>.previous and a marker (<exe>.rollback) is written. Each start of the
// service counts in the marker; once the new version has run for a while it
// removes the marker. A version that keeps failing to come up (crashes,
// cannot open its database, cannot listen) is replaced by the previous one
// after a few starts, so a bad update repairs itself without SSH.
package selfupdate

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// MaxStarts is how many starts a new version gets to come up.
const MaxStarts = 3

// HealthyAfter is how long a new version must run before it is kept.
const HealthyAfter = 90 * time.Second

// Marker is what the rollback marker holds.
type Marker struct {
	From   string `json:"from"`
	To     string `json:"to"`
	At     int64  `json:"at"`
	Starts int    `json:"starts"`
}

// Exe is the running binary's real path.
func Exe() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

// Prepare keeps the running binary (exe) as exe.previous and writes the
// marker; call it right before the new binary takes exe's place.
func Prepare(exe, from, to string) error {
	if err := copyFile(exe, exe+".previous", 0o755); err != nil {
		return fmt.Errorf("keeping the current binary: %w", err)
	}
	b, _ := json.Marshal(Marker{From: from, To: to, At: time.Now().Unix()})
	if err := os.WriteFile(exe+".rollback", b, 0o600); err != nil {
		return fmt.Errorf("writing the rollback marker: %w", err)
	}
	return nil
}

// Guard runs first thing when the service starts. While a new version has
// not proved itself, it counts the start; after MaxStarts failed ones it puts
// the previous binary back and exits, so the service manager starts that one.
// undo takes back what the version that goes changed beside the program.
func Guard(undo func(version string)) {
	exe, err := Exe()
	if err != nil {
		return
	}
	if guard(exe, undo) {
		os.Exit(1) // the service manager starts the previous version
	}
}

// guard counts a start of exe and reports whether it put the previous binary back.
func guard(exe string, undo func(version string)) bool {
	b, err := os.ReadFile(exe + ".rollback")
	if err != nil {
		return false // no update waiting to prove itself
	}
	var m Marker
	if json.Unmarshal(b, &m) != nil {
		os.Remove(exe + ".rollback")
		return false
	}
	m.Starts++
	if m.Starts <= MaxStarts {
		b, _ = json.Marshal(m)
		os.WriteFile(exe+".rollback", b, 0o600)
		return false
	}
	prev := exe + ".previous"
	if _, err := os.Stat(prev); err != nil {
		os.Remove(exe + ".rollback") // nothing to go back to
		return false
	}
	log.Printf("update: %s did not come up in %d starts; going back to %s", m.To, MaxStarts, m.From)
	if err := copyFile(prev, exe+".restore", 0o755); err == nil {
		if runtime.GOOS == "windows" {
			os.Rename(exe, exe+".failed")
		}
		if err := os.Rename(exe+".restore", exe); err == nil {
			undo(m.To)
			os.Remove(exe + ".rollback")
			os.WriteFile(exe+".rolled-back", []byte(fmt.Sprintf("%s → %s at %s\n", m.To, m.From, time.Now().UTC().Format(time.RFC3339))), 0o600)
			return true
		}
	}
	log.Printf("update: could not put %s back; staying on %s", m.From, m.To)
	os.Remove(exe + ".rollback")
	return false
}

// MarkGood keeps the running version: call it once it has run healthily
// (HealthyAfter, with its database open and its port listening).
func MarkGood() {
	if exe, err := Exe(); err == nil {
		os.Remove(exe + ".rollback")
	}
}

// RolledBack reports (and forgets) a rollback that happened at the last starts.
func RolledBack() string {
	exe, err := Exe()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(exe + ".rolled-back")
	if err != nil {
		return ""
	}
	os.Remove(exe + ".rolled-back")
	return string(b)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
