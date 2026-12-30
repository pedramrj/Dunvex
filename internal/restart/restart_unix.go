//go:build unix

// Package restart starts this program again in its own process.
package restart

import (
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// args are the program's own, as it was started: main takes its flags out of os.Args.
var args = slices.Clone(os.Args)

// Here starts the program again in the same process; after an update that is
// the new one. systemd would start it as well, but only after the seconds of
// its RestartSec, in which nobody is served. What this program has left
// running (a tunnel to Cloudflare, a core that is being checked) ends first, as
// systemd would end it. Here returns only when it did not work.
func Here() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	endChildren()
	return syscall.Exec(exe, args, os.Environ())
}

// endChildren ends what this program started and waits until it is gone, for a
// second at most.
func endChildren() {
	me, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		return
	}
	children, _ := me.Children()
	for _, c := range children {
		c.Kill()
	}
	for i := 0; i < 50; i++ {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		if err != nil { // none is left
			return
		}
		if pid == 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
}
