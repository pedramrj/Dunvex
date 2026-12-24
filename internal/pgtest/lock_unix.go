//go:build !windows

package pgtest

import (
	"os"

	"golang.org/x/sys/unix"
)

// tryLock takes the lock of f, or fails when another process holds it.
func tryLock(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
