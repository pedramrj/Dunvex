package main

// The database: PostgreSQL, on this server (set up by Dunvex) or elsewhere.
// Its address is in <home>/db.dsn (root only), or in DUNVEX_DB. Dunvex kept
// its data in a SQLite file (data.db) before; that file is imported once, after
// a copy of it is kept, and stays as data.db.imported-<time>.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

const dbUsage = `usage: dunvex db [command]

  status                      the database, its tables and rows (default)
  install-postgres [--role panel|node]
                              install PostgreSQL on this server if it is missing, tune it
                              for the role, make the database and its user with a new
                              password (kept only in db.dsn), and move data.db into it
  migrate-to-postgres [address] [--force]
                              move the old SQLite data.db into PostgreSQL: a copy of it is
                              kept first, the rows are counted, data.db stays as
                              data.db.imported-<time>; with an address, that server is used
                              (--force replaces what the database holds)
  backup <file.dump>          a backup now (pg_dump)
  restore <file>              replace the database with a backup (.dump, or an old .db)

  address: postgres://user:password@host:5432/database   (DUNVEX_DB overrides db.dsn)
`

// dbRole is what this process runs as: "panel", or "node" (nodes and relays
// get a small PostgreSQL).
var dbRole = "panel"

func dsnFile(home string) string { return filepath.Join(home, "db.dsn") }

// dbTarget is the database address: DUNVEX_DB, else db.dsn ("" when neither).
func dbTarget(home string) string {
	if v := strings.TrimSpace(os.Getenv("DUNVEX_DB")); v != "" {
		return v
	}
	if b, err := os.ReadFile(dsnFile(home)); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

// devDatabase gives a dev build (-tags devseed) a database without setup.
var devDatabase func(home string) (string, error)

// openStore opens the database. The first time a version on PostgreSQL starts
// on a server, it sets PostgreSQL up here (when no address is configured),
// imports the old data.db, and applies a restore staged from the panel.
func openStore(home string) (*store.Store, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	dsn := dbTarget(home)
	if dsn == "" {
		var err error
		switch {
		case devDatabase != nil:
			dsn, err = devDatabase(home)
		case runtime.GOOS == "linux" && os.Geteuid() == 0:
			log.Printf("no database yet: setting PostgreSQL up on this server (%s)", dbRole)
			dsn, err = setupLocalPostgres(home, dbRole, os.Stderr)
		default:
			err = errors.New("no database: set DUNVEX_DB=postgres://user:password@host:5432/dunvex, or run dunvex db install-postgres as root on the server")
		}
		if err != nil {
			return nil, err
		}
	}
	st, err := openWait(dsn)
	if err != nil {
		return nil, err
	}
	if err := importLegacy(home, st, false, os.Stderr); err != nil {
		st.Close()
		return nil, fmt.Errorf("moving data.db into PostgreSQL: %w (data.db is unchanged)", err)
	}
	pending := filepath.Join(home, "restore.pending")
	if p, err := os.ReadFile(pending); err == nil {
		src := strings.TrimSpace(string(p))
		if util.FileExists(src) {
			if counts, err := st.RestoreFile(src); err != nil {
				log.Printf("restore failed: %v", err)
			} else {
				log.Printf("database restored from backup (%d rows)", totalRows(counts))
				os.Remove(src)
			}
		}
		os.Remove(pending)
	}
	return st, nil
}

// openWait opens the database, waiting up to a minute for a server that is
// still starting (at boot, PostgreSQL and Dunvex start together).
func openWait(dsn string) (*store.Store, error) {
	deadline := time.Now().Add(time.Minute)
	for {
		st, err := store.Open(dsn)
		if err == nil || time.Now().After(deadline) {
			return st, err
		}
		msg := err.Error()
		if !strings.Contains(msg, "connection refused") && !strings.Contains(msg, "starting up") && !strings.Contains(msg, "shutting down") {
			return nil, err
		}
		time.Sleep(2 * time.Second)
	}
}

// importLegacy moves the old data.db into PostgreSQL once: a copy goes to the
// backups first, the import is one transaction with checked counts, and the
// file is renamed data.db.imported-<time>. With PostgreSQL already holding
// data it is left alone (force replaces that data).
func importLegacy(home string, st *store.Store, force bool, out io.Writer) error {
	db, _, _ := paths(home)
	fi, err := os.Stat(db)
	if err != nil || fi.Size() == 0 {
		return nil
	}
	if empty, err := st.Empty(); err != nil {
		return err
	} else if !empty && !force {
		fmt.Fprintf(out, "• %s is still here, but PostgreSQL already holds data: not imported (to replace it: dunvex db migrate-to-postgres --force)\n", db)
		return nil
	}
	stamp := time.Now().Format("20060102-150405")
	bdir := filepath.Join(home, "backups")
	os.MkdirAll(bdir, 0o700)
	keep := filepath.Join(bdir, "dunvex-before-postgres-"+stamp+".db")
	for _, ext := range []string{"", "-wal"} {
		if util.FileExists(db + ext) {
			if err := copyFile(db+ext, keep+ext); err != nil {
				return fmt.Errorf("copying %s first: %w", db, err)
			}
		}
	}
	fmt.Fprintf(out, "• Moving %s into PostgreSQL (a copy is kept: %s) ...\n", db, keep)
	res, err := st.ImportSQLite(db, force)
	if err != nil {
		return err
	}
	var parts []string
	for _, c := range res.Tables {
		if c.Rows > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.Table, c.Rows))
		}
	}
	fmt.Fprintf(out, "  ✓ %d rows in %d tables, counts checked: %s\n", res.Rows, len(res.Tables), strings.Join(parts, " · "))
	if res.Cleaned > 0 {
		fmt.Fprintf(out, "  ! %d text values held bytes PostgreSQL does not store (NUL, broken UTF-8): they were cleaned\n", res.Cleaned)
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(out, "  ! columns this version does not have were left out: %s\n", strings.Join(res.Skipped, ", "))
	}
	done := db + ".imported-" + stamp
	for _, ext := range []string{"", "-wal", "-shm"} {
		if util.FileExists(db + ext) {
			os.Rename(db+ext, done+ext)
		}
	}
	st.Log("settings", "the SQLite database was moved into PostgreSQL: %d rows; the file is kept as %s", res.Rows, filepath.Base(done))
	fmt.Fprintf(out, "  ✓ data.db is kept as %s\n", done)
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	o, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, in); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

func totalRows(c []store.TableCount) int64 {
	var n int64
	for _, x := range c {
		n += x.Rows
	}
	return n
}

// engineLine is the database in one line, for `dunvex info`, `dunvex db` and the menu.
func engineLine(st *store.Store) string {
	return "PostgreSQL " + st.ServerVersion() + " · " + st.Where()
}

func dbCmd(home string, args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	flag := func(name string) bool {
		for i, a := range args {
			if a == name {
				args = append(args[:i:i], args[i+1:]...)
				return true
			}
		}
		return false
	}
	value := func(name string) string {
		for i, a := range args {
			if a == name && i+1 < len(args) {
				v := args[i+1]
				args = append(args[:i:i], args[i+2:]...)
				return v
			}
			if strings.HasPrefix(a, name+"=") {
				args = append(args[:i:i], args[i+1:]...)
				return strings.TrimPrefix(a, name+"=")
			}
		}
		return ""
	}
	switch sub {
	case "status", "info":
		return dbStatus(home)
	case "install-postgres", "postgres":
		setupOnly := flag("--setup-only") // the installer's update: the data moves in a step of its own
		role := value("--role")
		if role == "" {
			role = detectRole()
		}
		if setupOnly {
			if dbTarget(home) != "" {
				return nil
			}
			_, err := setupLocalPostgres(home, role, os.Stdout)
			return err
		}
		return installPostgres(home, role)
	case "migrate-to-postgres", "migrate":
		force := flag("--force")
		dsn := ""
		if len(args) > 0 {
			dsn = args[0]
		}
		return migrateToPostgres(home, dsn, force)
	case "backup":
		if len(args) != 1 {
			return errors.New("usage: dunvex db backup <file.dump>")
		}
		return dbBackup(home, args[0])
	case "restore":
		if len(args) != 1 {
			return errors.New("usage: dunvex db restore <file>")
		}
		return dbRestore(home, args[0])
	case "help", "-h", "--help":
		fmt.Print(dbUsage)
		return nil
	}
	fmt.Print(dbUsage)
	return fmt.Errorf("unknown db command %q", sub)
}

func dbStatus(home string) error {
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	fmt.Println("• Database:", engineLine(st))
	if os.Getenv("DUNVEX_DB") != "" {
		fmt.Println("  (chosen by DUNVEX_DB, which overrides", dsnFile(home)+")")
	}
	counts, err := st.Rows()
	if err != nil {
		return err
	}
	for _, c := range counts {
		if c.Rows > 0 {
			fmt.Printf("  %-18s %d\n", c.Table, c.Rows)
		}
	}
	fmt.Printf("  %-18s %d rows\n", "total", totalRows(counts))
	if err := st.CheckTools(); err != nil {
		fmt.Println("  ! backups need pg_dump and pg_restore:", err)
	}
	if old, _ := filepath.Glob(filepath.Join(home, "data.db.imported-*")); len(old) > 0 {
		fmt.Println("• The SQLite file from before PostgreSQL is kept:", old[len(old)-1])
	}
	return nil
}

// ---------------------------------------------------------------- the service

// serviceActive says whether dunvex.service runs from this home (the one to
// stop while data moves); a service of another home is left alone.
func serviceActive(home string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	out, err := exec.Command("systemctl", "is-active", "dunvex").Output()
	if err != nil || strings.TrimSpace(string(out)) != "active" {
		return false
	}
	svcHome := "/usr/local/dunvex"
	if env, err := exec.Command("systemctl", "show", "dunvex", "-p", "Environment", "--value").Output(); err == nil {
		for _, kv := range strings.Fields(string(env)) {
			if v, ok := strings.CutPrefix(kv, "DUNVEX_HOME="); ok {
				svcHome = v
			}
		}
	}
	a, _ := filepath.Abs(home)
	b, _ := filepath.Abs(svcHome)
	return a == b
}

func serviceDo(verb string) {
	if out, err := exec.Command("systemctl", verb, "dunvex").CombinedOutput(); err != nil {
		fmt.Printf("  ! systemctl %s dunvex: %v %s\n", verb, err, strings.TrimSpace(string(out)))
	}
}

// detectRole: a node's service runs `dunvex node serve`.
func detectRole() string {
	if b, err := os.ReadFile("/etc/systemd/system/dunvex.service"); err == nil && strings.Contains(string(b), " node serve") {
		return "node"
	}
	return "panel"
}

func writeDSN(home, dsn string) error {
	tmp := dsnFile(home) + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.TrimSpace(dsn)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dsnFile(home))
}

// ---------------------------------------------------------------- commands

func installPostgres(home, role string) error {
	if dsn := dbTarget(home); dsn != "" {
		fmt.Println("• This server already has its database:", store.Redact(dsn))
		return migrateToPostgres(home, "", false)
	}
	if _, err := setupLocalPostgres(home, role, os.Stdout); err != nil {
		return err
	}
	return migrateToPostgres(home, "", false)
}

// migrateToPostgres imports data.db with the service stopped (when it runs
// from this home), setting the database up first when there is none.
func migrateToPostgres(home, dsn string, force bool) error {
	if dsn != "" {
		if !store.IsPostgresTarget(dsn) {
			return errors.New("usage: dunvex db migrate-to-postgres [postgres://user:password@host:5432/database] [--force]")
		}
		if os.Getenv("DUNVEX_DB") != "" {
			return errors.New("DUNVEX_DB is set and chooses the database: change it instead")
		}
		fmt.Println("• Connecting to", store.Redact(dsn), "...")
		st, err := store.Open(dsn)
		if err != nil {
			return err
		}
		st.Close()
		if cur := dbTarget(home); cur != "" && cur != dsn {
			fmt.Println("  the database moves from", store.Redact(cur))
		}
		if err := writeDSN(home, dsn); err != nil {
			return err
		}
	}
	db, _, _ := paths(home)
	if !util.FileExists(db) && !force {
		st, err := openStore(home)
		if err != nil {
			return err
		}
		defer st.Close()
		fmt.Println("• Nothing to move: no data.db here.", engineLine(st))
		return nil
	}
	was := serviceActive(home)
	if was {
		fmt.Println("• Stopping the service while the data moves ...")
		serviceDo("stop")
	}
	st, err := openStore(home) // sets PostgreSQL up when needed; imports when it is empty
	if err == nil && force {
		err = importLegacy(home, st, true, os.Stdout)
	}
	if err == nil && util.FileExists(db) {
		// asked for a move, and none happened: the database holds data already
		err = fmt.Errorf("%s was not moved: PostgreSQL already holds Dunvex data (--force replaces it with data.db)", db)
	}
	if st != nil {
		st.Close()
	}
	if was {
		fmt.Println("• Starting the service ...")
		serviceDo("start")
	}
	return err
}

func dbBackup(home, file string) error {
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Backup(file); err != nil {
		return err
	}
	fi, err := os.Stat(file)
	if err != nil {
		return err
	}
	fmt.Printf("✓ %s · %s · %s\n", file, human(uint64(fi.Size())), engineLine(st))
	return nil
}

func dbRestore(home, file string) error {
	st, err := openStore(home)
	if err != nil {
		return err
	}
	defer st.Close()
	safety := filepath.Join(home, "backups", "before-restore-"+time.Now().Format("20060102-150405")+".dump")
	os.MkdirAll(filepath.Dir(safety), 0o700)
	if err := st.Backup(safety); err != nil {
		return fmt.Errorf("no restore: the safety copy failed: %w", err)
	}
	fmt.Println("• A copy of the database as it is now:", safety)
	was := serviceActive(home)
	if was {
		serviceDo("stop")
	}
	counts, err := st.RestoreFile(file)
	if was {
		serviceDo("start")
	}
	if err != nil {
		return err
	}
	fmt.Printf("✓ restored %s: %d rows\n", file, totalRows(counts))
	return nil
}

// ---------------------------------------------------------------- PostgreSQL on this server

// setupLocalPostgres installs PostgreSQL when it is missing (17 from the
// PostgreSQL project's own packages for a panel, the system's packages for a
// node or relay), tunes a fresh install for the role, makes the role and
// database "dunvex" with a new password, and writes the address to db.dsn.
func setupLocalPostgres(home, role string, out io.Writer) (string, error) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return "", errors.New("PostgreSQL is set up by root on a Linux server")
	}
	unlock, err := lockFile(filepath.Join(home, "db-setup.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	if dsn := dbTarget(home); dsn != "" { // another process finished it meanwhile
		return dsn, nil
	}
	fresh := false
	if !pgInstalled() {
		fmt.Fprintln(out, "• Installing PostgreSQL ...")
		if err := installPGPackages(role, out); err != nil {
			return "", err
		}
		fresh = true
	} else {
		fmt.Fprintln(out, "• PostgreSQL is already installed: using it")
	}
	ver, port, err := pgCluster()
	if err != nil {
		return "", err
	}
	if fresh {
		fmt.Fprintf(out, "• Tuning PostgreSQL %s for a %s (%s) ...\n", ver, role, memLine())
		if err := psql(port, tuningSQL(role)); err != nil {
			return "", fmt.Errorf("tuning: %w", err)
		}
		if err := pgRestart(ver); err != nil {
			return "", err
		}
	}
	pass := util.RandomString(32) // letters and digits: nothing to escape in SQL or the address
	if err := psql(port, roleSQL(pass)); err != nil {
		return "", fmt.Errorf("making the database: %s", strings.ReplaceAll(err.Error(), pass, "xxxxx"))
	}
	if err := psql(port, "SELECT 'CREATE DATABASE dunvex OWNER dunvex ENCODING ''UTF8'' LC_COLLATE ''C'' LC_CTYPE ''C'' TEMPLATE template0' "+
		"WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'dunvex')\\gexec\n"+
		"ALTER DATABASE dunvex OWNER TO dunvex;\nALTER DATABASE dunvex SET synchronous_commit = off;\nREVOKE ALL ON DATABASE dunvex FROM PUBLIC;\n"+
		"GRANT CONNECT, TEMPORARY ON DATABASE dunvex TO dunvex;\n"); err != nil {
		return "", fmt.Errorf("making the database: %w", err)
	}
	dsn := fmt.Sprintf("postgres://dunvex:%s@127.0.0.1:%d/dunvex?sslmode=disable", pass, port)
	if err := writeDSN(home, dsn); err != nil {
		return "", err
	}
	fmt.Fprintf(out, "  ✓ PostgreSQL %s on 127.0.0.1:%d, database and user dunvex, a new password in %s (root only)\n", ver, port, dsnFile(home))
	return dsn, nil
}

func roleSQL(pass string) string {
	return fmt.Sprintf(`DO $$BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'dunvex') THEN
    ALTER ROLE dunvex WITH LOGIN PASSWORD '%[1]s';
  ELSE
    CREATE ROLE dunvex WITH LOGIN PASSWORD '%[1]s';
  END IF;
END$$;
`, pass)
}

// tuningSQL sets a fresh PostgreSQL for its role. A node or relay holds a
// small synced copy: a few MB of cache and few connections keep it light on
// a small VPS. A panel gets a quarter of the memory for its cache.
func tuningSQL(role string) string {
	set := func(kv ...string) string {
		var b strings.Builder
		for i := 0; i+1 < len(kv); i += 2 {
			fmt.Fprintf(&b, "ALTER SYSTEM SET %s = '%s';\n", kv[i], kv[i+1])
		}
		return b.String()
	}
	common := set("listen_addresses", "localhost", "jit", "off", "huge_pages", "off")
	if role != "panel" {
		return common + set(
			"shared_buffers", "16MB", "max_connections", "20", "work_mem", "1MB", "maintenance_work_mem", "16MB",
			"effective_cache_size", "64MB", "max_wal_size", "256MB", "min_wal_size", "32MB",
			"max_worker_processes", "4", "max_parallel_workers", "0", "max_parallel_workers_per_gather", "0",
			"max_parallel_maintenance_workers", "0", "autovacuum_max_workers", "1", "wal_buffers", "1MB")
	}
	mb := memMB()
	clamp := func(v, lo, hi int) int { return max(lo, min(v, hi)) }
	return common + set(
		"shared_buffers", strconv.Itoa(clamp(mb/4, 128, 8192))+"MB",
		"effective_cache_size", strconv.Itoa(clamp(mb*3/4, 256, 49152))+"MB",
		"maintenance_work_mem", strconv.Itoa(clamp(mb/16, 64, 1024))+"MB",
		"work_mem", "8MB", "max_connections", "60", "max_wal_size", "2GB", "min_wal_size", "256MB",
		"checkpoint_completion_target", "0.9", "random_page_cost", "1.1", "effective_io_concurrency", "200")
}

// memMB is the machine's memory in MB (1024 when unknown).
func memMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 1024
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fields := strings.Fields(sc.Text()); len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, _ := strconv.Atoi(fields[1])
			return max(kb/1024, 256)
		}
	}
	return 1024
}

func memLine() string { return fmt.Sprintf("%d MB of memory", memMB()) }

func pgInstalled() bool {
	if firstCommand("pg_lsclusters") != "" {
		out, _ := exec.Command("pg_lsclusters", "--no-header").Output()
		return strings.TrimSpace(string(out)) != ""
	}
	return firstCommand("postgres", "postmaster") != "" || util.FileExists("/usr/bin/postgresql-setup")
}

// pgCluster finds the newest PostgreSQL cluster here, starting it when it is
// down: its major version and port.
func pgCluster() (string, int, error) {
	if firstCommand("pg_lsclusters") == "" { // RHEL and the like: one server on 5432
		exec.Command("systemctl", "enable", "--now", "postgresql").Run()
		out, err := exec.Command("runuser", "-u", "postgres", "--", "psql", "-XtAc", "SHOW server_version").Output()
		if err != nil {
			return "", 0, fmt.Errorf("PostgreSQL does not answer: %v", err)
		}
		return strings.SplitN(strings.TrimSpace(string(out)), ".", 2)[0], 5432, nil
	}
	out, err := exec.Command("pg_lsclusters", "--no-header").Output()
	if err != nil {
		return "", 0, err
	}
	best, bestVer := []string(nil), -1
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		if v, _ := strconv.Atoi(f[0]); v > bestVer {
			best, bestVer = f, v
		}
	}
	if best == nil {
		return "", 0, errors.New("PostgreSQL is installed but has no cluster (pg_createcluster)")
	}
	port, _ := strconv.Atoi(best[2])
	if best[3] != "online" {
		if out, err := exec.Command("pg_ctlcluster", best[0], best[1], "start").CombinedOutput(); err != nil {
			return "", 0, fmt.Errorf("starting PostgreSQL %s: %v %s", best[0], err, strings.TrimSpace(string(out)))
		}
	}
	exec.Command("systemctl", "enable", "postgresql").Run()
	return best[0], port, nil
}

func pgRestart(ver string) error {
	var c *exec.Cmd
	if firstCommand("pg_ctlcluster") != "" {
		c = exec.Command("pg_ctlcluster", ver, "main", "restart")
	} else {
		c = exec.Command("systemctl", "restart", "postgresql")
	}
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("restarting PostgreSQL: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// psql runs SQL as the postgres user through the local socket; the SQL (and
// any password in it) goes through stdin, never the command line.
func psql(port int, sql string) error {
	c := exec.Command("runuser", "-u", "postgres", "--", "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-p", strconv.Itoa(port), "-d", "postgres")
	c.Dir = "/"
	c.Stdin = strings.NewReader(sql)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func installPGPackages(role string, out io.Writer) error {
	switch {
	case firstCommand("apt-get") != "":
		env := append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		apt := func(args ...string) error {
			c := exec.Command("apt-get", append([]string{"-y", "-qq", "-o", "Dpkg::Options::=--force-confold"}, args...)...)
			c.Env = env
			o, err := c.CombinedOutput()
			if err != nil {
				lines := strings.Split(strings.TrimSpace(string(o)), "\n")
				return fmt.Errorf("apt-get %s: %v: %s", args[0], err, lines[len(lines)-1])
			}
			return nil
		}
		if role == "panel" { // PostgreSQL 17 from the PostgreSQL project (apt.postgresql.org)
			err := apt("install", "postgresql-common", "ca-certificates", "curl")
			if err == nil {
				c := exec.Command("/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh", "-y")
				c.Env = env
				if o, e := c.CombinedOutput(); e != nil {
					err = fmt.Errorf("adding apt.postgresql.org: %v %s", e, lastLine(o))
				}
			}
			if err == nil {
				if err = apt("install", "postgresql-17", "postgresql-client-17"); err == nil {
					return nil
				}
			}
			fmt.Fprintln(out, "  ! PostgreSQL 17 from apt.postgresql.org did not install (", err, "): using this system's PostgreSQL")
		}
		apt("update")
		return apt("install", "postgresql", "postgresql-client")
	case firstCommand("dnf", "yum") != "":
		pm := firstCommand("dnf", "yum")
		if o, err := exec.Command(pm, "install", "-y", "-q", "postgresql-server", "postgresql").CombinedOutput(); err != nil {
			return fmt.Errorf("%s install postgresql-server: %v %s", filepath.Base(pm), err, lastLine(o))
		}
		exec.Command("postgresql-setup", "--initdb").Run()
		// passwords for local TCP connections (the default is ident)
		if hba, _ := filepath.Glob("/var/lib/pgsql/data/pg_hba.conf"); len(hba) > 0 {
			b, _ := os.ReadFile(hba[0])
			lines := "host dunvex dunvex 127.0.0.1/32 md5\nhost dunvex dunvex ::1/128 md5\n"
			if !strings.Contains(string(b), "host dunvex dunvex 127.0.0.1/32") {
				os.WriteFile(hba[0], append([]byte(lines), b...), 0o600)
			}
		}
		return exec.Command("systemctl", "enable", "--now", "postgresql").Run()
	}
	return errors.New("no apt-get, dnf or yum here: install PostgreSQL 12+ yourself, then: dunvex db migrate-to-postgres postgres://user:password@127.0.0.1:5432/dunvex")
}

func firstCommand(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}

// lockFile keeps two processes (the service and a command) from setting the
// database up at the same moment.
func lockFile(path string) (func(), error) {
	for i := 0; i < 1800; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > 30*time.Minute {
			os.Remove(path)
		}
		time.Sleep(time.Second)
	}
	return nil, errors.New("another process is setting the database up (" + path + ")")
}
