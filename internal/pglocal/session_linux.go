package pglocal

import (
	"os/exec"
	"syscall"
)

// ownSession keeps a command away from the terminal: neither Ctrl+C nor a lost
// connection reaches it there.
func ownSession(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// endNow has a PostgreSQL server end at once, and all of its processes with it.
func endNow(pid int) { syscall.Kill(pid, syscall.SIGQUIT) }
