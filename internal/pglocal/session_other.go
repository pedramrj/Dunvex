//go:build !linux

package pglocal

import "os/exec"

func ownSession(*exec.Cmd) {}
func endNow(int)           {}
