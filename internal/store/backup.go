package store

// Backups are pg_dump's custom format (compressed; pg_restore reads it). A
// restore replaces the database's tables in one transaction. A backup from
// before PostgreSQL (a SQLite file) restores through the importer.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Magic bytes of the files a restore takes.
var (
	DumpMagic   = []byte("PGDMP")               // pg_dump --format=custom
	SQLiteMagic = []byte("SQLite format 3\x00") // a backup from before PostgreSQL
)

// TableCount is how many rows a table holds.
type TableCount struct {
	Table string `json:"table"`
	Rows  int64  `json:"rows"`
}

// Rows counts the rows of every table.
func (s *Store) Rows() ([]TableCount, error) {
	var out []TableCount
	for _, t := range Tables() {
		var n int64
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM ` + t).Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, TableCount{t, n})
	}
	return out, nil
}

// Empty says whether no table holds a row.
func (s *Store) Empty() (bool, error) {
	counts, err := s.Rows()
	if err != nil {
		return false, err
	}
	for _, c := range counts {
		if c.Rows > 0 {
			return false, nil
		}
	}
	return true, nil
}

// Backup writes the panel's tables to path (which must not exist) with
// pg_dump. The panel keeps writing meanwhile: pg_dump reads one consistent
// snapshot. The analytics series (they can be large; point-in-time recovery
// keeps them), the job queue and the live events' table are left out.
func (s *Store) Backup(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	bin, err := s.pgTool("pg_dump")
	if err != nil {
		return err
	}
	tmp := path + ".part"
	os.Remove(tmp)
	args := []string{"--format=custom", "--no-owner", "--no-privileges", "--file=" + tmp}
	for _, t := range Tables() {
		args = append(args, "--table=public."+t)
	}
	cmd := exec.Command(bin, args...)
	if cmd.Env, err = s.pgEnv(); err != nil {
		return err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("pg_dump: %v: %s", err, lastLine(out))
	}
	return os.Rename(tmp, path)
}

// RestoreFile replaces the database with a backup: a pg_dump file (from
// Backup), or a SQLite file from before PostgreSQL. It runs in one
// transaction: a backup that does not load changes nothing.
func (s *Store) RestoreFile(path string) ([]TableCount, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	head := make([]byte, len(SQLiteMagic))
	n, _ := f.Read(head)
	f.Close()
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, SQLiteMagic):
		res, err := s.ImportSQLite(path, true)
		return res.Tables, err
	case !bytes.HasPrefix(head, DumpMagic):
		return nil, fmt.Errorf("%s is not a Dunvex backup (a pg_dump file, or a SQLite file from before)", filepath.Base(path))
	}
	bin, err := s.pgTool("pg_restore")
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		return nil, err
	}
	// the database by name (pg_restore needs it); the rest of the connection in PG* variables
	cmd := exec.Command(bin, "--clean", "--if-exists", "--no-owner", "--no-privileges", "--single-transaction", "--exit-on-error",
		"--dbname="+cfg.Database, path)
	if cmd.Env, err = s.pgEnv(); err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Env, "PGOPTIONS=-c client_min_messages=warning")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pg_restore: %v: %s", err, lastLine(out))
	}
	// the tables were made anew: connections that cached statements for the old ones go
	s.DB.SetMaxIdleConns(0)
	s.DB.SetMaxIdleConns(5)
	if err := s.migrate(); err != nil { // a backup from an older Dunvex gets the newer columns
		return nil, err
	}
	return s.Rows()
}

// pgEnv is the environment for pg_dump and pg_restore: the connection goes
// through PG* variables, so the password never shows in the process list.
func (s *Store) pgEnv() ([]string, error) {
	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		return nil, err
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PG") {
			env = append(env, kv)
		}
	}
	env = append(env,
		"PGHOST="+cfg.Host, "PGPORT="+strconv.Itoa(int(cfg.Port)), "PGUSER="+cfg.User,
		"PGPASSWORD="+cfg.Password, "PGDATABASE="+cfg.Database, "PGAPPNAME=dunvex-backup", "PGCONNECT_TIMEOUT=15")
	mode := "prefer"
	if m := sslmode(s.dsn); m != "" {
		mode = m
	} else if cfg.TLSConfig == nil {
		mode = "disable"
	}
	return append(env, "PGSSLMODE="+mode), nil
}

func sslmode(dsn string) string {
	if i := strings.Index(dsn, "sslmode="); i >= 0 {
		v := dsn[i+len("sslmode="):]
		if j := strings.IndexAny(v, "&# "); j >= 0 {
			v = v[:j]
		}
		return v
	}
	return ""
}

// pgTool finds pg_dump or pg_restore no older than the server: the one of the
// server's version where Debian, Ubuntu and RHEL keep it, else the newest
// there, else PATH. DUNVEX_PG_BIN (a folder) comes first.
func (s *Store) pgTool(name string) (string, error) {
	exe := name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	major := strings.SplitN(s.version, ".", 2)[0]
	var dirs []string
	if d := os.Getenv("DUNVEX_PG_BIN"); d != "" {
		dirs = append(dirs, d)
	}
	dirs = append(dirs, "/usr/lib/postgresql/"+major+"/bin", "/usr/pgsql-"+major+"/bin")
	newest, _ := filepath.Glob("/usr/lib/postgresql/*/bin")
	sort.Slice(newest, func(i, j int) bool { return versionOfDir(newest[i]) > versionOfDir(newest[j]) })
	dirs = append(dirs, newest...)
	for _, d := range dirs {
		if p := filepath.Join(d, exe); fileExists(p) {
			return p, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s is not installed on this server (it comes with PostgreSQL's client: apt install postgresql-client-%s)", name, major)
}

func versionOfDir(d string) int {
	n, _ := strconv.Atoi(filepath.Base(filepath.Dir(d)))
	return n
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// CheckTools says whether this server can back the database up and restore it.
func (s *Store) CheckTools() error {
	for _, t := range []string{"pg_dump", "pg_restore"} {
		if _, err := s.pgTool(t); err != nil {
			return err
		}
	}
	return nil
}
