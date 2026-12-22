//go:build !linux

package util

import "os"

func Flush(string) {}

// LockFile only opens the file: Dunvex's service, and what stops it, are on Linux.
func LockFile(p string) (*os.File, error) { return os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600) }
