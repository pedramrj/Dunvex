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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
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

// revertWithin is how long after an update the previous version may still come
// back: later, the new one has long been in use.
const revertWithin = 2 * time.Hour

// Revert puts the previous binary back at once, because the new one came up
// and does not do its work here. The caller restarts. It works also after
// MarkGood, for a while.
func Revert(why string, undo func(version string)) error {
	exe, err := Exe()
	if err != nil {
		return err
	}
	m := read(exe + ".rollback")
	if m == nil {
		if m = read(exe + ".updated"); m != nil && time.Since(time.Unix(m.At, 0)).Abs() > revertWithin {
			return fmt.Errorf("%s has been in use for too long to go back to %s", m.To, m.From)
		}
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

// ProveWithin is how long a new version has to do again what worked before it.
const ProveWithin = 6 * time.Minute

// Trial is how a new version finds out whether it does its work here.
type Trial struct {
	// Works says what does not work, now that the version has lived for a while
	// ("": everything does). It is asked again and again. sure is false when
	// nobody can tell, as without internet.
	Works func(ctx context.Context, lived time.Duration) (why string, sure bool)
	Undo  func(version string) // takes back what the version changed beside the program

	// tests have a clock of their own; Wait returns false when ctx is over
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) bool
}

// heard is when a proof under way said something last.
var heard atomic.Int64

// Wait returns false when ctx is over before the time is.
func Wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Prove asks until everything works, and then keeps the running version. When
// it does not in the end, the previous one is put in its place again, and the
// caller restarts into it (back).
func Prove(ctx context.Context, t Trial) (back bool) {
	if t.Now == nil {
		t.Now = time.Now
	}
	if t.Wait == nil {
		t.Wait = Wait
	}
	for start := t.Now(); ; {
		lived := t.Now().Sub(start)
		why, sure := t.Works(ctx, lived)
		heard.Store(time.Now().UnixNano())
		if ctx.Err() != nil {
			return false // the service stops; its next start goes on with this
		}
		if why == "" && lived >= HealthyAfter || !sure && lived >= ProveWithin {
			MarkGood()
			return false
		}
		if lived >= ProveWithin {
			if err := Revert(why, t.Undo); err != nil {
				log.Printf("update: %s; it stays all the same: %v", why, err)
				MarkGood()
				return false
			}
			return true
		}
		if !t.Wait(ctx, 5*time.Second) {
			return false
		}
	}
}

var exit = os.Exit // tests go on

// Overdue watches a version that has yet to prove itself: one that hangs and
// says nothing for that long goes back, unless busy says that it does something
// which must not be cut off.
func Overdue(after time.Duration, busy func() bool, undo func(version string)) {
	if Pending() == nil {
		return
	}
	var look func()
	look = func() {
		if Pending() == nil {
			return
		}
		if quiet := time.Since(time.Unix(0, heard.Load())); quiet < after {
			time.AfterFunc(after-quiet, look)
			return
		}
		if busy() {
			time.AfterFunc(after, look)
			return
		}
		if err := Revert("it said nothing for "+after.String(), undo); err != nil {
			log.Printf("update: %v", err)
			return
		}
		exit(1)
	}
	time.AfterFunc(after, look)
}

// Back is a version that gave way to the one before it.
type Back struct {
	Version string `json:"version"` // the one that went
	To      string `json:"to"`      // the one that is back
	Why     string `json:"why"`
	At      int64  `json:"at,omitempty"` // when it went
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
	at, why, _ := strings.Cut(rest, ": ")
	if t, err := time.Parse(time.RFC3339, at); err == nil {
		r.At = t.Unix()
	}
	r.Why = why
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
