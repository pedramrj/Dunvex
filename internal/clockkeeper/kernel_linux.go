//go:build linux

package clockkeeper

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// unsyncedBound is the kernel's error bound for a clock no time daemon
// keeps: it grows by 0.5 ms a second from the last update up to 16 s, where
// the kernel marks the clock unsynchronized. It is the test systemd's
// timedatectl makes too, which ignores the STA_UNSYNC flag (chrony keeps it
// set unless it also syncs the hardware clock).
const unsyncedBound = 16 * time.Second

// systemKernel is the kernel's clock, through adjtimex.
type systemKernel struct{}

func (systemKernel) Status() (KernelStatus, error) {
	var tx unix.Timex // no modes: only reads
	if _, err := unix.Adjtimex(&tx); err != nil {
		return KernelStatus{}, err
	}
	ks := KernelStatus{
		MaxError: time.Duration(tx.Maxerror) * time.Microsecond,
		EstError: time.Duration(tx.Esterror) * time.Microsecond,
		Offset:   time.Duration(tx.Offset) * time.Microsecond,
	}
	if tx.Status&unix.STA_NANO != 0 {
		ks.Offset = time.Duration(tx.Offset)
	}
	ks.Synced = ks.MaxError < unsyncedBound
	var ss unix.Timex
	ss.Modes = unix.ADJ_OFFSET_SS_READ // what an adjtime slew still has to move the clock (µs)
	if _, err := unix.Adjtimex(&ss); err == nil {
		ks.Slewing = time.Duration(ss.Offset) * time.Microsecond
	}
	return ks, nil
}

// Slew has the kernel move the clock by d at 0.5 ms a second (adjtime):
// the clock never jumps, and never runs backwards.
func (systemKernel) Slew(d time.Duration) error {
	var tx unix.Timex
	tx.Modes = unix.ADJ_OFFSET_SINGLESHOT
	setInt(&tx.Offset, d.Microseconds())
	_, err := unix.Adjtimex(&tx)
	return err
}

// Step moves the clock by d at once. ADJ_SETOFFSET adds d inside the
// kernel, so no time passes between reading the clock and setting it.
func (systemKernel) Step(d time.Duration) error {
	us := d.Microseconds()
	sec, usec := us/1e6, us%1e6
	if usec < 0 { // the kernel wants the microseconds 0 or more
		sec, usec = sec-1, usec+1e6
	}
	var tx unix.Timex
	tx.Modes = unix.ADJ_SETOFFSET
	setInt(&tx.Time.Sec, sec)
	setInt(&tx.Time.Usec, usec)
	_, err := unix.Adjtimex(&tx)
	return err
}

// setInt sets a field that is 32 bits on some machines and 64 on others.
func setInt[T ~int32 | ~int64](p *T, v int64) { *p = T(v) }

func systemUptime() time.Duration {
	var si unix.Sysinfo_t
	if unix.Sysinfo(&si) != nil {
		return 0
	}
	return time.Duration(si.Uptime) * time.Second
}

// ---------------------------------------------------------------- one per machine

const (
	lockPath  = "/run/dunvex-clock.lock"
	statePath = "/run/dunvex-clock.json"
)

type fileLock struct {
	mu   sync.Mutex
	f    *os.File // kept open: the lock lasts as long as the process
	held bool
}

func newHostLock() hostLock { return &fileLock{} }

func (l *fileLock) Hold() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		return true
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return true // no lock to take (not root): go on; setting the clock will say what is missing
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return !errors.Is(err, unix.EWOULDBLOCK)
	}
	l.f, l.held = f, true
	return true
}

func (l *fileLock) Held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held
}

type sharedState struct {
	At    int64 `json:"at"` // unix ms
	State State `json:"state"`
}

func (l *fileLock) Publish(st State) {
	b, err := json.Marshal(sharedState{At: time.Now().UnixMilli(), State: st})
	if err != nil {
		return
	}
	tmp := statePath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, statePath)
	}
}

func (l *fileLock) Peek() (State, bool) {
	b, err := os.ReadFile(statePath)
	if err != nil {
		return State{}, false
	}
	var sh sharedState
	if json.Unmarshal(b, &sh) != nil || time.Since(time.UnixMilli(sh.At)) > 3*Tick {
		return State{}, false
	}
	return sh.State, true
}
