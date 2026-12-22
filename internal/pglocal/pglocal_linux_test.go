package pglocal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Where there is no pg_lsclusters (RHEL and the like), the one PostgreSQL is
// found also when it does not answer: a restore to a moment that was cut off
// leaves it like that, and has to be finished.
func TestClustersWithoutAnAnswer(t *testing.T) {
	bin, data := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin) // none of this machine's PostgreSQL commands
	was := rhelData
	rhelData = data
	t.Cleanup(func() { rhelData = was })
	says := func(psql, systemctl string) {
		for name, body := range map[string]string{"runuser": psql, "systemctl": systemctl} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	says("exit 2", "exit 3")
	if list, err := Clusters(); err == nil {
		t.Errorf("no PostgreSQL here: %+v", list)
	}
	os.WriteFile(filepath.Join(data, "PG_VERSION"), []byte("16\n"), 0o600)
	for _, c := range []struct {
		what, psql, systemctl string
		online                bool
	}{
		{"it is down", "exit 2", "exit 3", false},
		{"it is starting", "exit 2", "exit 0", true},
		{"it answers", "echo 160004", "exit 0", true},
	} {
		says(c.psql, c.systemctl)
		got, ok := ForDSN("postgres://dunvex:x@127.0.0.1:5432/dunvex")
		if want := (Cluster{Version: "16", Name: "main", Port: 5432, Data: data, Online: c.online}); !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", c.what, got, ok, want)
		}
	}
}

// A PostgreSQL in a container works in a folder of the same name, and seen from here it is
// the same: it is not this server's own, which would never seem to have stopped.
func TestProcessesOfAContainer(t *testing.T) {
	dir := t.TempDir()
	data, inside := filepath.Join(dir, "data"), filepath.Join(dir, "container")
	os.Mkdir(data, 0o700)
	os.Mkdir(inside, 0o700)
	os.WriteFile(filepath.Join(dir, "postgres"), []byte("#!/bin/sh\nwhile :; do sleep 0.1; done\n"), 0o755)
	start := func(c *exec.Cmd) int {
		if err := c.Start(); err != nil {
			t.Skip("no namespaces here: ", err)
		}
		ended := make(chan bool)
		go func() { c.Wait(); close(ended) }()
		t.Cleanup(func() { c.Process.Kill(); <-ended })
		for range 100 {
			at, _ := os.Readlink(filepath.Join("/proc", strconv.Itoa(c.Process.Pid), "cwd"))
			name, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(c.Process.Pid), "comm"))
			if at == data && string(name) == "postgres\n" {
				return c.Process.Pid
			}
			select {
			case <-ended:
				t.Skip("no namespaces here")
			case <-time.After(50 * time.Millisecond):
			}
		}
		t.Fatal("it did not start")
		return 0
	}
	own := exec.Command(filepath.Join(dir, "postgres"))
	own.Dir = data
	want := []int{start(own)}
	container := exec.Command("/bin/sh", "-c", `mount --bind "$1/container" "$1/data" && cd "$1/data" && exec "$1/postgres"`, "sh", dir)
	container.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}},
	}
	start(container)
	if got := (Cluster{Data: data}).processes(); !slices.Equal(got, want) {
		t.Errorf("processes %v, want %v", got, want)
	}
}

// A new server fetches its lists of packages itself at the first start, and
// apt-get update fails at once meanwhile: Apt asks again until it is through,
// but not when something else is wrong.
func TestAptWaitsForTheLists(t *testing.T) {
	bin, was, patience := t.TempDir(), aptPause, Patience
	aptPause = time.Millisecond
	t.Cleanup(func() { aptPause, Patience = was, patience })
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, c := range []struct {
		what, says string
		times      int // that it fails
		calls      int
		ok         bool
	}{
		{"the lists are taken", "E: Could not get lock /var/lib/apt/lists/lock. It is held by process 412 (apt-get)", 3, 4, true},
		{"no internet", "E: Failed to fetch http://deb.debian.org/debian", 3, 1, false},
		{"all is well", "", 0, 1, true},
		{"apt has waited for another one, in vain", "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 412 (apt-get)", 3, 1, false},
	} {
		count := filepath.Join(t.TempDir(), "calls")
		script := fmt.Sprintf("#!/bin/sh\necho x >> %s\n[ $(wc -l < %s) -gt %d ] && exit 0\necho '%s'\nexit 100\n", count, count, c.times, c.says)
		if err := os.WriteFile(filepath.Join(bin, "apt-get"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		err := Apt("update")
		b, _ := os.ReadFile(count)
		if calls := strings.Count(string(b), "x"); calls != c.calls || (err == nil) != c.ok {
			t.Errorf("%s: %d calls (%v), want %d", c.what, calls, err, c.calls)
		}
		if busy := strings.Contains(c.says, "/dpkg/lock"); errors.Is(err, ErrBusy) != busy {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	// the lists are taken for longer than anybody waits
	Patience = 200 * time.Millisecond
	os.WriteFile(filepath.Join(bin, "apt-get"), []byte("#!/bin/sh\necho 'E: Could not get lock /var/lib/apt/lists/lock. It is held by process 412 (apt-get)'\nexit 100\n"), 0o755)
	if err := Apt("update"); !errors.Is(err, ErrBusy) {
		t.Errorf("the lists stay taken: %v", err)
	}
}
