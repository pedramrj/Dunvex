// Package pgtest gives tests a PostgreSQL database without any setup: each
// test package runs one PostgreSQL server for its tests, and each test gets an
// empty database of its own.
//
// The server is the one at DUNVEX_TEST_POSTGRES when that is set (an address
// whose user may create databases, e.g. postgres://postgres:pw@127.0.0.1:5432/postgres),
// else an embedded PostgreSQL 17 (github.com/fergusstrange/embedded-postgres:
// its binaries are downloaded once, from Maven Central, into
// ~/.embedded-postgres-go). It ends with the tests; one that a killed run left
// behind is stopped by the next run (leftover.go). Set DUNVEX_TEST_PG_LOG=1 to
// see the server's log.
//
// A package's tests start it with
//
//	func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }
package pgtest

import (
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" driver for the admin connection
)

// Version is the embedded server's version.
const Version = embeddedpostgres.V17

var (
	server string // the server's address, database "postgres"
	admin  *sql.DB
	mu     sync.Mutex
	seq    atomic.Int64
)

// Main starts the server, runs the tests and stops it.
func Main(m *testing.M) int {
	stop, err := Start()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgtest:", err)
		return 1
	}
	defer stop()
	return m.Run()
}

// Start starts the tests' server (for code that is not a test package's
// TestMain: the dev demo). stop ends it.
func Start() (stop func(), err error) {
	if v := os.Getenv("DUNVEX_TEST_POSTGRES"); v != "" {
		return func() {}, connect(v)
	}
	sweep(os.TempDir())
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return nil, err
	}
	owner, err := own(dir)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		remove(dir, owner)
		return nil, err
	}
	var logw io.Writer = io.Discard
	if os.Getenv("DUNVEX_TEST_PG_LOG") != "" {
		logw = os.Stderr
	}
	cfg := embeddedpostgres.DefaultConfig().Version(Version).Port(uint32(port)).
		RuntimePath(filepath.Join(dir, "run")).DataPath(filepath.Join(dir, "data")).BinariesPath(filepath.Join(dir, "bin")).
		Username("postgres").Password("postgres").Encoding("UTF8").Logger(logw).StartTimeout(2 * time.Minute).
		StartParameters(map[string]string{ // a test server: speed over durability
			"fsync": "off", "synchronous_commit": "off", "full_page_writes": "off", "max_connections": "400",
		})
	pg := embeddedpostgres.NewDatabase(cfg)
	unlock := lockDownload()
	err = pg.Start()
	unlock()
	if err != nil {
		remove(dir, owner)
		return nil, fmt.Errorf("starting an embedded PostgreSQL: %w", err)
	}
	if err := connect(fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/postgres?sslmode=disable", port)); err != nil {
		pg.Stop()
		remove(dir, owner)
		return nil, err
	}
	return func() {
		admin.Close()
		pg.Stop()
		remove(dir, owner)
	}, nil
}

func connect(addr string) error {
	db, err := sql.Open("pgx", addr)
	if err != nil {
		return err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return fmt.Errorf("the test PostgreSQL at %s: %w", redact(addr), err)
	}
	db.SetMaxOpenConns(4)
	server, admin = addr, db
	return nil
}

// DSN makes an empty UTF-8 database for one test and returns its address; it
// is dropped when the test ends.
func DSN(t testing.TB) string {
	t.Helper()
	if admin == nil {
		t.Fatal("pgtest: no server: the package needs func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }")
	}
	u, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("dunvex_t%d_%d", os.Getpid(), seq.Add(1))
	mu.Lock()
	_, err = admin.Exec(`CREATE DATABASE ` + name + ` TEMPLATE template0 ENCODING 'UTF8'`)
	mu.Unlock()
	if err != nil {
		t.Fatalf("pgtest: create the test database: %v", err)
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		// FORCE (PostgreSQL 13+) closes the connections a test left open
		if _, err := admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`); err != nil {
			admin.Exec(`DROP DATABASE IF EXISTS ` + name)
		}
	})
	u.Path = "/" + name
	return u.String()
}

// Damage breaks a table of the database at dsn on the disk, as a bad sector or a
// power cut does: PostgreSQL cannot read its last page (SQLSTATE XX001). It is one
// more than the table had, which PostgreSQL has not in its memory. The file is sound
// again when it is cut back to its size.
func Damage(t testing.TB, dsn, table string) (file string, size int64) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT current_setting('data_directory') || '/' || pg_relation_filepath('` + table + `')`).Scan(&file); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Skip("the test server keeps its files elsewhere: ", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err == nil {
		size = fi.Size()
		_, err = f.WriteString(strings.Repeat("damaged ", 1024))
	}
	if err != nil {
		t.Fatal(err)
	}
	return file, size
}

// Server is the server's address (database "postgres").
func Server() string { return server }

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// lockDownload keeps test processes from downloading the binaries at the same
// moment: until the archive is in the cache, one process at a time starts.
func lockDownload() (unlock func()) {
	home, _ := os.UserHomeDir()
	cache := filepath.Join(home, ".embedded-postgres-go")
	if m, _ := filepath.Glob(filepath.Join(cache, "embedded-postgres-binaries-"+runtime.GOOS+"-*-"+string(Version)+".txz")); len(m) > 0 {
		return func() {}
	}
	os.MkdirAll(cache, 0o755)
	lock := filepath.Join(cache, "dunvex-download.lock")
	for i := 0; i < 3000; i++ {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(lock) }
		}
		if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > 10*time.Minute {
			os.Remove(lock) // left by a process that died
		}
		time.Sleep(100 * time.Millisecond)
	}
	return func() {}
}

func redact(addr string) string {
	if u, err := url.Parse(addr); err == nil && u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "xxxxx")
		}
		return u.String()
	}
	return strings.SplitN(addr, "@", 2)[len(strings.SplitN(addr, "@", 2))-1]
}
