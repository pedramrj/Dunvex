package store

// Backups are pg_dump's custom format (compressed; pg_restore reads it). A
// backup from before PostgreSQL (a SQLite file) restores through the importer.
// A restore is all or nothing: the file is checked before anything changes,
// and a database that turns out not to be usable gives way to the old one.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

// ErrDamaged is a database that PostgreSQL cannot read any more, or not all of it (a
// bad sector, a power cut): no copy of it can be made, and a restore is what repairs it.
var ErrDamaged = errors.New("the database is damaged")

// Backup writes the panel's tables to path (which must not exist) with
// pg_dump. The panel keeps writing meanwhile: pg_dump reads one consistent
// snapshot. The analytics series (they can be large; point-in-time recovery
// keeps them), the job queue and the live events' table are left out.
func (s *Store) Backup(path string) error { return s.dumpTables(path, Tables()) }

func (s *Store) dumpTables(path string, tables []string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	bin, err := s.pgTool("pg_dump")
	if err != nil {
		return err
	}
	tmp := path + ".part"
	os.Remove(tmp)
	// pg_dump would open a new file to every user of the server, and every key is in it
	if err := os.WriteFile(tmp, nil, 0o600); err != nil {
		return err
	}
	args := []string{"--format=custom", "--no-owner", "--no-privileges", "--file=" + tmp}
	for _, t := range tables {
		args = append(args, "--table=public."+t)
	}
	cmd := exec.Command(bin, args...)
	if cmd.Env, err = s.pgEnv(); err != nil {
		return err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		if damage := s.damaged(tables); damage != nil {
			return damage
		}
		return fmt.Errorf("pg_dump: %v: %s", err, toolError(out))
	}
	return os.Rename(tmp, path)
}

// Damaged is what PostgreSQL says where it cannot read what a backup holds, as
// ErrDamaged (nil: it reads it all).
func (s *Store) Damaged() error { return s.damaged(Tables()) }

// damaged reads what pg_dump reads of the tables. pg_dump's own words do not tell damage
// from any other failure: they have no code in them, and may be in the server's language.
func (s *Store) damaged(tables []string) error {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, s.dsn)
	if err == nil {
		defer conn.Close(ctx)
		var names []string // the catalogs, these tables, and the counters of their ids
		rows, _ := conn.Query(ctx, `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE (n.nspname = 'pg_catalog' AND c.relkind = 'r' OR n.nspname = 'public' AND (c.relkind = 'S' OR c.relname = ANY($1)))
			AND has_table_privilege(c.oid, 'SELECT')`, tables)
		names, err = pgx.CollectRows(rows, pgx.RowTo[string])
		for i := 0; err == nil && i < len(names); i++ {
			_, err = conn.PgConn().CopyTo(ctx, io.Discard, `COPY (SELECT * FROM `+names[i]+`) TO STDOUT`)
		}
	}
	return damage(err)
}

// damage is err as ErrDamaged, where PostgreSQL says with it that it cannot use its data
// or cannot read it, or that a file is gone (nil: it says something else; a library that
// is not installed has that last code too, and is no data).
func damage(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && (strings.HasPrefix(pe.Code, "XX") || pe.Code == "58030" || pe.Code == "58P01" && pe.File != "dfmgr.c") {
		return fmt.Errorf("%w: %w", ErrDamaged, pe)
	}
	return nil
}

// Unusable is what PostgreSQL says where a database does not open because of the database
// itself (nil: its data is there, and something else is wrong: the password, too many
// connections, a full disk).
func Unusable(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && !strings.HasPrefix(pe.Code, "28") && !strings.HasPrefix(pe.Code, "53") && pe.Code != "42501" {
		return pe
	}
	return nil
}

// Passing says whether what is wrong with a database holds for now only, and says nothing about the
// database itself: it does not answer, or PostgreSQL just starts or stops, has no room on its disk, too
// many connections, or somebody's lock in the way.
func Passing(err error) bool {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return true
	}
	switch pe.Code {
	case "57014", "57P01", "57P02", "57P03", "55P03":
		return true
	}
	return strings.HasPrefix(pe.Code, "53") || strings.HasPrefix(pe.Code, "08") || strings.HasPrefix(pe.Code, "40")
}

// Release is the running Dunvex ("v1.46.0"), set by main. The service also notes
// it in its database (KeyRelease): so every backup says which release made it.
var Release string

// KeyRelease is the setting with the release that runs this database.
const KeyRelease = "release"

// Newer says whether a release is of a later version than the running one. Later
// fixes of the same version (v1.46.3 on v1.46.1) are not. known is false where one
// of the two is no release: a development build, a backup that does not say.
func Newer(release string) (newer, known bool) {
	var a, b, x, y int
	if _, err := fmt.Sscanf(release, "v%d.%d.", &a, &b); err != nil {
		return false, false
	}
	if _, err := fmt.Sscanf(Release, "v%d.%d.", &x, &y); err != nil {
		return false, false
	}
	return a > x || a == x && b > y, true
}

// What a restore refuses, before it changes anything.
var (
	// ErrNotDunvex is a file that is not a Dunvex database: another program's,
	// another panel's, or no database at all.
	ErrNotDunvex = errors.New("this is not a Dunvex backup")
	// ErrNoOwner is the backup of a panel nobody had set up yet. In place of a
	// working one it would empty the panel, which then asks for a new owner.
	ErrNoOwner = errors.New("this backup has no owner account in it (it was made before the panel was set up): restoring it would leave the panel empty and ask for a new owner")
	// ErrNewer is a backup with things in it that this version does not know.
	ErrNewer = errors.New("this backup was made by a newer Dunvex: update this one first")
)

// RestoreTemp begins the names of the temporary folders that a restore into this
// database works in. They hold copies of the database; one that is killed leaves
// them behind, and the start that tries again removes them. Everything on the
// server shares the place they are in: with a name of its own for each database,
// a retry leaves alone what another panel is at work on.
func (s *Store) RestoreTemp() string {
	sum := sha256.Sum256([]byte(s.Where()))
	return fmt.Sprintf("dunvex-restore-%x-", sum[:4])
}

// CheckTemp begins the name of the temporary folder in which a backup is only
// checked: that waits for no other restore, so a retry leaves it alone too.
const CheckTemp = "dunvex-check-"

// ErrNotPutBack is the one failure a restore cannot undo: the backup was in,
// could not be used, and the database from before did not go back either (the
// error says where it is kept).
var ErrNotPutBack = errors.New("the database from before could not be put back")

// CheckBackup says whether a file could replace this database, without
// changing anything: it must be a Dunvex database (a pg_dump file, or a SQLite
// file from before PostgreSQL), undamaged, and have an owner in it when there
// is one here.
func (s *Store) CheckBackup(path string) error {
	lite, err := isSQLite(path)
	if err != nil {
		return err
	}
	if lite {
		db, done, err := openSQLiteCopy(path, CheckTemp)
		if err != nil {
			return err
		}
		defer done()
		return s.mayLackOwner(checkSQLite(db), false)
	}
	_, err = s.checkDump(path)
	return s.mayLackOwner(err, false)
}

// mayLackOwner lets a backup without an owner through where there is none to
// lose: on a node, and on a panel nobody has set up yet. own is the copy of this
// database that a restore made first.
func (s *Store) mayLackOwner(err error, own bool) error {
	if errors.Is(err, ErrNoOwner) && (own || s.NoAdmin()) {
		return nil
	}
	return err
}

// isSQLite tells a backup's two kinds apart; any other file is ErrNotDunvex.
func isSQLite(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, len(SQLiteMagic))
	n, _ := io.ReadFull(f, head)
	switch head = head[:n]; {
	case bytes.HasPrefix(head, SQLiteMagic):
		return true, nil
	case bytes.HasPrefix(head, DumpMagic):
		return false, nil
	}
	return false, ErrNotDunvex
}

// mustHave are the tables and columns no Dunvex database is without (other
// panels have tables of the same names, with other columns).
var mustHave = map[string][]string{
	"admins":   {"username", "password_hash"},
	"users":    {"name", "uuid", "sub_token"},
	"inbounds": {"preset"},
	"settings": {"key", "value"},
}

// reTableData finds the tables whose rows a pg_dump file holds, in the list
// pg_restore gives of it.
var reTableData = regexp.MustCompile(`(?m)^\d+; \d+ \d+ TABLE DATA public (\S+) `)

// reRelease finds the release among the settings as pg_restore writes them (COPY:
// a line for each row, its values between tabs).
var reRelease = regexp.MustCompile(`(?m)^` + KeyRelease + `\t(.*)$`)

// A CREATE TABLE of the schema: without its comments and what is in brackets
// (PRIMARY KEY (a, b)), each column is the first word after a comma.
var (
	reNotColumns = regexp.MustCompile(`--[^\n]*|\([^()]*\)`)
	reFirstWord  = regexp.MustCompile(`(?:^|,)\s*"?(\w+)`)
)

// knownColumns are the columns of this version, by table.
var knownColumns = sync.OnceValue(func() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, stmt := range schema() {
		if m := reCreateTable.FindStringSubmatch(stmt); m != nil {
			out[m[1]] = map[string]bool{}
			for _, c := range reFirstWord.FindAllStringSubmatch(reNotColumns.ReplaceAllString(m[2], ""), -1) {
				if c[1] != "PRIMARY" && c[1] != "UNIQUE" {
					out[m[1]][c[1]] = true
				}
			}
		}
	}
	for _, c := range addedColumns {
		out[c.table][c.column] = true
	}
	return out
})

// checkDump checks a pg_dump file and returns the tables in it, also with
// ErrNoOwner and ErrNewer: those are sound databases of Dunvex.
func (s *Store) checkDump(path string) (map[string]bool, error) {
	list, err := s.readDump(path, "--list")
	if err != nil {
		return nil, err
	}
	tables := map[string]bool{}
	for _, m := range reTableData.FindAllSubmatch(list, -1) {
		tables[string(m[1])] = true
	}
	schema, err := s.readDump(path, "--schema-only", "--file=-")
	if err != nil {
		return nil, err
	}
	columns := dumpColumns(schema)
	for t, want := range mustHave {
		if !tables[t] {
			return nil, ErrNotDunvex
		}
		for _, c := range want {
			if !columns[t][c] {
				return nil, ErrNotDunvex
			}
		}
	}
	rows, err := s.readDump(path, "--data-only", "--table=admins", "--file=-")
	if err != nil {
		return nil, err
	}
	// a file that is cut off or damaged further on has its list and its admins
	// all the same: read it to its end
	if _, err := s.readDump(path, "--file="+os.DevNull); err != nil {
		return nil, err
	}
	newer, err := s.newerDump(path, columns)
	if err != nil {
		return nil, err
	}
	if newer {
		return tables, ErrNewer
	}
	if !dumpHasOwner(rows) {
		return tables, ErrNoOwner
	}
	return tables, nil
}

// newerDump says whether a later version made the dump. The release in it decides.
// Where it does not say, a column does that neither this version nor this database
// has: an update that was taken back leaves its columns here.
func (s *Store) newerDump(path string, columns map[string]map[string]bool) (bool, error) {
	rows, err := s.readDump(path, "--data-only", "--table=settings", "--file=-")
	if err != nil {
		return false, err
	}
	if m := reRelease.FindSubmatch(rows); m != nil {
		if newer, known := Newer(string(m[1])); known {
			return newer, nil
		}
	}
	for t, known := range knownColumns() {
		here, err := s.columns(t)
		if err != nil {
			return false, err
		}
		for c := range columns[t] {
			if !known[c] && !slices.ContainsFunc(here, func(h column) bool { return h.name == c }) {
				return true, nil
			}
		}
	}
	return false, nil
}

// dumpColumns are the columns of every table in the SQL pg_restore writes: a
// line for each between "CREATE TABLE public.name (" and ");".
func dumpColumns(sql []byte) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	var in map[string]bool
	for line := range strings.Lines(string(sql)) {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "CREATE TABLE public."); ok {
			in = map[string]bool{}
			out[strings.Trim(strings.TrimSuffix(name, " ("), `"`)] = in
		} else if strings.HasPrefix(line, ")") {
			in = nil
		} else if in != nil {
			name, _, _ := strings.Cut(line, " ")
			in[strings.Trim(name, `"`)] = true
		}
	}
	return out
}

// readDump reads from a pg_dump file with pg_restore; no database is touched.
func (s *Store) readDump(path string, args ...string) ([]byte, error) {
	bin, err := s.pgTool("pg_restore")
	if err != nil {
		return nil, err
	}
	var out, errs bytes.Buffer
	cmd := exec.Command(bin, append(args, path)...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("the backup cannot be read: %v: %s", err, toolError(errs.Bytes()))
	}
	return out.Bytes(), nil
}

// dumpHasOwner looks for an owner among the rows of admins as pg_restore
// writes them: COPY … (columns) FROM stdin;, a line for each row with its
// values between tabs, and a last line of "\.".
func dumpHasOwner(rows []byte) bool {
	role, in := -1, false
	for _, line := range strings.Split(string(rows), "\n") {
		switch {
		case !in && strings.HasPrefix(line, "COPY "):
			in = true
			if i, j := strings.Index(line, "("), strings.LastIndex(line, ")"); i >= 0 && j > i {
				for n, c := range strings.Split(line[i+1:j], ",") {
					if strings.Trim(strings.TrimSpace(c), `"`) == "role" {
						role = n
					}
				}
			}
		case !in && strings.HasPrefix(line, "INSERT INTO "): // a dump made by hand with --inserts
			return true
		case in && line == `\.`:
			return false
		case in:
			vals := strings.Split(line, "\t")
			// before there were roles, every admin was an owner
			if role < 0 || role < len(vals) && (vals[role] == RoleOwner || vals[role] == "" || vals[role] == `\N`) {
				return true
			}
		}
	}
	return false
}

// hasOwner says whether the admins table has an owner (asked inside a restore's
// transaction, or after it).
func hasOwner(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) error {
	var n int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM admins WHERE role IN ('owner', '')`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNoOwner
	}
	return nil
}

// HasOwner says whether the panel has an owner (ErrNoOwner: nobody has set it up).
func (s *Store) HasOwner() error { return hasOwner(context.Background(), s.DB) }

// RestoreFile replaces the database with a backup: a pg_dump file (from
// Backup), or a SQLite file from before PostgreSQL. It either gives the whole
// backup or leaves the database exactly as it was: a file that is not a usable
// backup is refused first (CheckBackup), what does not load is rolled back, and
// a database that loads but cannot be used is replaced by the old one again
// (ErrNotPutBack: not even that worked).
func (s *Store) RestoreFile(path string) ([]TableCount, error) {
	return s.RestoreFileThen(path, nil)
}

// RestoreFileThen is RestoreFile with a last step that belongs to it (putting
// the backup's other files in place): it runs when the new database is there
// and usable, and its failure brings the old one back.
func (s *Store) RestoreFileThen(path string, then func() error) ([]TableCount, error) {
	return s.restoreFile(path, then, true)
}

// RestoreWithoutCopy is RestoreFileThen for a damaged database, of which no copy can be
// made first. What does not load still changes nothing, but a failure after that cannot
// be undone (ErrNotPutBack).
func (s *Store) RestoreWithoutCopy(path string, then func() error) ([]TableCount, error) {
	return s.restoreFile(path, then, false)
}

func (s *Store) restoreFile(path string, then func() error, copied bool) ([]TableCount, error) {
	if then == nil {
		then = func() error { return nil }
	}
	lite, err := isSQLite(path)
	if err != nil {
		return nil, err
	}
	if lite { // one transaction, with the same checks in it
		res, err := s.importSQLite(path, true, false, then)
		return res.Tables, err
	}
	tables, err := s.checkDump(path)
	owned := err == nil
	if err := s.mayLackOwner(err, false); err != nil {
		return nil, err
	}
	// pg_restore commits before the tables are brought up to this version:
	// this copy is the way back from there
	dir, err := os.MkdirTemp("", s.RestoreTemp())
	if err != nil {
		return nil, err
	}
	old := filepath.Join(dir, "before.dump")
	if copied {
		if err := s.Backup(old); err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("no restore: the safety copy of the current database failed: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	loaded, err := s.loadDump(path, tables)
	if err == nil && owned {
		err = hasOwner(context.Background(), s.DB)
	}
	if err == nil {
		var counts []TableCount
		if counts, err = s.Rows(); err == nil {
			if err = then(); err == nil {
				os.RemoveAll(dir)
				return counts, nil
			}
		}
	}
	if loaded && !copied {
		err = fmt.Errorf("%w; and %w: there is no copy of it", err, ErrNotPutBack)
	} else if loaded {
		all := map[string]bool{}
		for _, t := range Tables() {
			all[t] = true
		}
		if _, back := s.loadDump(old, all); back != nil {
			return nil, fmt.Errorf("%w; and %w (%v): it is in %s", err, ErrNotPutBack, back, old)
		}
	}
	os.RemoveAll(dir)
	return nil, err
}

// PutBack puts the copy of this database that a restore made first in place of
// whatever the restore left here when it was cut off. Nothing is copied before
// that: the copy is the way back itself, and a full disk may be what ended the
// restore.
func (s *Store) PutBack(path string) error {
	lite, err := isSQLite(path)
	if err != nil {
		return err
	}
	if lite {
		_, err := s.importSQLite(path, true, true, func() error { return nil })
		return err
	}
	tables, err := s.checkDump(path)
	if tables == nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.loadDump(path, tables)
	return err
}

// loadDump puts a pg_dump file in place of the tables and brings them up to
// this version. loaded says whether the old tables are gone: until then a
// failure leaves them as they were. tables are those the file holds; the
// others are emptied, so nothing of the replaced panel stays (a key of an old
// link would open another user).
func (s *Store) loadDump(path string, tables map[string]bool) (loaded bool, err error) {
	bin, err := s.pgTool("pg_restore")
	if err != nil {
		return false, err
	}
	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		return false, err
	}
	// the database by name (pg_restore needs it); the rest of the connection in PG* variables
	cmd := exec.Command(bin, "--clean", "--if-exists", "--no-owner", "--no-privileges", "--single-transaction", "--exit-on-error",
		"--dbname="+cfg.Database, path)
	if cmd.Env, err = s.pgEnv(); err != nil {
		return false, err
	}
	cmd.Env = append(cmd.Env, "PGOPTIONS=-c client_min_messages=warning")
	// a `dunvex` command started meanwhile waits, instead of making tables
	// under pg_restore's hands
	_, done, err := s.lock(context.Background(), migrateLock)
	if err != nil {
		return false, err
	}
	out, err := cmd.CombinedOutput()
	done()
	if err != nil {
		return false, fmt.Errorf("pg_restore: %v: %s", err, toolError(out))
	}
	s.newConns()
	if err := s.migrate(); err != nil { // a backup from an older Dunvex gets the newer tables and columns
		return true, err
	}
	for _, t := range Tables() {
		if !tables[t] {
			if _, err := s.DB.Exec(`TRUNCATE ` + t); err != nil {
				return true, err
			}
		}
	}
	return true, nil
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

// toolError is what pg_dump or pg_restore says went wrong: its error, without
// the command or the details it prints after that; else its last line.
func toolError(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], ": error: ") {
			return strings.TrimSpace(lines[i])
		}
	}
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
