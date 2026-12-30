// Package selfupdate makes Dunvex's own updates safe to take back on their
// own: before a new binary replaces the running one, the old one is kept as
// <exe>.previous and a marker (<exe>.rollback) is written. Each start of the
// service counts in the marker; once the new version has proved itself it
// removes the marker. A version that keeps failing to come up (crashes,
// cannot open its database, cannot listen) is replaced by the previous one
// after a few starts, and one that comes up and does not do its work here goes
// back at once, so a bad update repairs itself without SSH.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// Program is the file that updates replace ("": the running binary; tests put
// one of their own here).
var Program string

// Exe is the running binary's real path.
func Exe() (string, error) {
	if Program != "" {
		return Program, nil
	}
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
	m := read(exe + ".rollback")
	if m == nil {
		os.Remove(exe + ".rollback")
		return false // no update waiting to prove itself
	}
	m.Starts++
	if m.Starts <= MaxStarts {
		b, _ := json.Marshal(m)
		os.WriteFile(exe+".rollback", b, 0o600)
		return false
	}
	if err := m.putBack(exe, fmt.Sprintf("it did not come up in %d starts", MaxStarts), undo); err != nil {
		log.Printf("update: could not put %s back (%v); staying on %s", m.From, err, m.To)
		os.Remove(exe + ".rollback")
		return false
	}
	return true
}

func read(path string) *Marker {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	m := &Marker{}
	if json.Unmarshal(b, m) != nil {
		return nil
	}
	return m
}

// putBack puts the binary from before the update m in its place again.
func (m *Marker) putBack(exe, why string, undo func(version string)) error {
	log.Printf("update: %s goes back to %s: %s", m.To, m.From, why)
	if err := copyFile(exe+".previous", exe+".restore", 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		os.Remove(exe + ".failed")
		os.Rename(exe, exe+".failed")
	}
	if err := os.Rename(exe+".restore", exe); err != nil {
		return err
	}
	undo(m.To)
	os.Remove(exe + ".rollback")
	os.Remove(exe + ".updated")
	os.WriteFile(exe+".rolled-back", []byte(fmt.Sprintf("%s → %s at %s: %s\n", m.To, m.From, time.Now().UTC().Format(time.RFC3339), why)), 0o600)
	return nil
}

// Pending is the update after which this version has not proved itself yet
// (nil: there is none).
func Pending() *Marker {
	exe, err := Exe()
	if err != nil {
		return nil
	}
	return read(exe + ".rollback")
}

// Revert puts the previous binary back at once, because the new one came up
// and does not do its work here. The caller restarts. It works until the next
// update, also after MarkGood.
func Revert(why string, undo func(version string)) error {
	exe, err := Exe()
	if err != nil {
		return err
	}
	m := read(exe + ".rollback")
	if m == nil {
		m = read(exe + ".updated")
	}
	if m == nil {
		return errors.New("there is no version to go back to")
	}
	return m.putBack(exe, why, undo)
}

// MarkGood keeps the running version: call it once it has proved itself.
func MarkGood() {
	if exe, err := Exe(); err == nil {
		os.Rename(exe+".rollback", exe+".updated")
	}
}

// Back is a version that gave way to the one before it.
type Back struct {
	Version string // the one that went
	To      string // the one that is back
	Why     string
}

// RolledBack reports (and forgets) a rollback that happened at the last start.
func RolledBack() *Back {
	exe, err := Exe()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(exe + ".rolled-back")
	if err != nil {
		return nil
	}
	os.Remove(exe + ".rolled-back")
	r := &Back{}
	var rest string
	r.Version, rest, _ = strings.Cut(strings.TrimSpace(string(b)), " → ")
	r.To, rest, _ = strings.Cut(rest, " at ")
	_, r.Why, _ = strings.Cut(rest, ": ")
	return r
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
