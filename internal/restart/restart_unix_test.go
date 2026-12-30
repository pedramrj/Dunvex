//go:build unix

package restart

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// The program starts again in the same process, with its arguments, and what
// it had left running is gone.
func TestHere(t *testing.T) {
	step, child, _ := strings.Cut(os.Getenv("RESTART_TEST"), " ")
	switch step {
	case "first":
		c := exec.Command("sleep", "60")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		os.Setenv("RESTART_TEST", fmt.Sprint("second ", c.Process.Pid))
		fmt.Println("first", os.Getpid())
		os.Args[1] = "changed" // as main does with its flags
		t.Fatal(Here())
	case "second":
		pid, _ := strconv.Atoi(child)
		fmt.Println("second", os.Getpid(), "child running:", syscall.Kill(pid, 0) == nil)
	default:
		c := exec.Command(os.Args[0], "-test.run=^TestHere$")
		c.Env = append(os.Environ(), "RESTART_TEST=first")
		out, err := c.CombinedOutput()
		if want := fmt.Sprintf("first %d\nsecond %[1]d child running: false\n", c.Process.Pid); err != nil || !strings.HasPrefix(string(out), want) {
			t.Errorf("%v: %s\nwant %s", err, out, want)
		}
	}
}
