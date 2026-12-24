package pgtest

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A run that is killed leaves its server running. The next run stops it and
// removes its folder, and leaves the server of a run that is still going alone.
func TestLeftoversOfAKilledRun(t *testing.T) {
	if os.Getenv("DUNVEX_PGTEST_CHILD") != "" { // the run that gets killed
		if _, err := Start(); err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		runtime.GC() // must not give the lock back: nothing here keeps what Start returned
		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		fmt.Println("server:", Server())
		time.Sleep(5 * time.Minute)
		os.Exit(1)
	}
	if os.Geteuid() == 0 {
		t.Skip("PostgreSQL does not run as root")
	}
	root := t.TempDir()
	run := exec.Command(os.Args[0], "-test.run=^TestLeftoversOfAKilledRun$")
	run.Env = append(os.Environ(), "DUNVEX_PGTEST_CHILD=1", "DUNVEX_TEST_POSTGRES=", "TMPDIR="+root, "TMP="+root, "TEMP="+root)
	out, err := run.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer run.Process.Kill()
	line, _ := bufio.NewReader(out).ReadString('\n')
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), "server: ")
	if !ok {
		t.Fatalf("the run did not start its server: %q", line)
	}
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	up := func() bool {
		c, err := net.DialTimeout("tcp", u.Host, 5*time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	dirs, _ := filepath.Glob(filepath.Join(root, prefix+"*"))
	if len(dirs) != 1 {
		t.Fatalf("folders of the run: %q", dirs)
	}
	dir := dirs[0]
	age := func(d time.Duration) {
		t.Helper()
		at := time.Now().Add(-d)
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}

	age(2 * unmarked)
	sweep(root)
	if _, err := os.Stat(filepath.Join(dir, "data", "PG_VERSION")); err != nil || !up() {
		t.Fatalf("the server of a run that is still going was taken away: %v", err)
	}

	run.Process.Kill()
	run.Wait()
	if !up() {
		t.Fatal("the server ended with its run: there is nothing to clear away")
	}
	age(2 * settling)
	sweep(root)
	if up() {
		t.Error("the server of the killed run still runs")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder of the killed run is still there: %v", err)
	}
}

// A folder without an owner file is an older version's, which may be using it;
// one that was just made may not have its lock yet.
func TestLeftoversThatMayBeInUse(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		name  string
		owner bool
		age   time.Duration
		stays bool
	}{
		{"unmarked", false, 2 * time.Hour, true},
		{"unmarked-old", false, 2 * unmarked, false},
		{"new", true, 0, true},
		{"nobodys", true, 2 * settling, false},
	} {
		dir := filepath.Join(root, prefix+c.name)
		if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
			t.Fatal(err)
		}
		if c.owner {
			if err := os.WriteFile(filepath.Join(dir, ownerFile), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		at := time.Now().Add(-c.age)
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
		sweep(root)
		if _, err := os.Stat(dir); (err == nil) != c.stays {
			t.Errorf("%s: stays = %v, want %v", c.name, err == nil, c.stays)
		}
	}
}
