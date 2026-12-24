package pgtest

import (
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A test that is killed, or that runs out of its -timeout, never reaches the
// function that stops its server: PostgreSQL is a process of its own and runs
// on, with its folder in the temporary directory. So every run first clears
// away what such runs left behind.
//
// The process a folder belongs to holds a lock on the folder's owner file for
// as long as it lives, however it ends. A folder whose lock is free is nobody's.

const (
	prefix    = "dunvex-pg-"
	ownerFile = "owner"

	// settling is how long a new folder is left alone: its owner may not have
	// taken the lock yet.
	settling = time.Minute
	// unmarked is how long a folder with no owner file is left alone: an older
	// version of this package, which made none, may be using it.
	unmarked = 24 * time.Hour
)

// held keeps the owner files of this process open to its end: Go closes a file
// that nothing refers to, and that would give its lock back.
var held []*os.File

// own marks dir as this process's.
func own(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	mu.Lock()
	held = append(held, f)
	mu.Unlock()
	return f, nil
}

// sweep stops the servers in root that belong to no process any more, and
// removes their folders. What it cannot remove, the next run tries again.
func sweep(root string) {
	dirs, _ := filepath.Glob(filepath.Join(root, prefix+"*"))
	for _, dir := range dirs {
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || time.Since(fi.ModTime()) < settling {
			continue
		}
		owner, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_RDWR, 0)
		if err != nil {
			if !os.IsNotExist(err) || time.Since(fi.ModTime()) < unmarked {
				continue
			}
		} else if tryLock(owner) != nil {
			owner.Close() // its tests are running
			continue
		}
		if stopLeftover(dir) {
			remove(dir, owner)
		} else if owner != nil {
			owner.Close()
		}
	}
}

// stopLeftover stops the server of a folder that is nobody's, and says whether
// it is down. The process id in postmaster.pid may be another program's by now,
// so it is only used when the server that answers says this is its folder.
func stopLeftover(dir string) bool {
	data := filepath.Join(dir, "data")
	b, err := os.ReadFile(filepath.Join(data, "postmaster.pid"))
	if err != nil {
		return os.IsNotExist(err)
	}
	lines := strings.Split(string(b), "\n") // process id, folder, start time, port, …
	if len(lines) < 4 {
		return true // it ended while it started
	}
	addr := net.JoinHostPort("127.0.0.1", strings.TrimSpace(lines[3]))
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		ne, ok := err.(net.Error)
		return !ok || !ne.Timeout() // nothing listens: it is down
	}
	c.Close()
	u := url.URL{Scheme: "postgres", User: url.UserPassword("postgres", "postgres"), Host: addr, Path: "/postgres",
		RawQuery: "sslmode=disable&connect_timeout=5"}
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		return false
	}
	var at string
	err = db.QueryRow(`SELECT current_setting('data_directory')`).Scan(&at)
	db.Close()
	if err != nil {
		return false
	}
	theirs, err1 := os.Stat(at)
	ours, err2 := os.Stat(data)
	if err1 != nil || err2 != nil {
		return false
	}
	if !os.SameFile(theirs, ours) {
		return true // another server has the port now
	}
	return exec.Command(filepath.Join(dir, "bin", "bin", "pg_ctl"), "stop", "-w", "-t", "30", "-m", "immediate", "-D", data).Run() == nil
}

// remove removes a folder whose server is down. The owner file goes last, so
// that a folder that could not be removed whole is still known as nobody's.
func remove(dir string, owner *os.File) error {
	var err error
	for i := 0; i < 20; i++ { // Windows lets go of a program's files a moment after it ended
		if err = removeAllBut(dir, ownerFile); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if owner != nil {
		owner.Close()
	}
	if err != nil {
		return fmt.Errorf("removing %s: %w", dir, err)
	}
	return os.RemoveAll(dir)
}

func removeAllBut(dir, keep string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == keep {
			continue
		}
		if err1 := os.RemoveAll(filepath.Join(dir, e.Name())); err1 != nil {
			err = err1
		}
	}
	return err
}
