package main

// The database: PostgreSQL, on this server (set up by Dunvex) or elsewhere.
// Its address is in <home>/db.dsn (root only), or in DUNVEX_DB. Dunvex kept
// its data in a SQLite file (data.db) before; that file is imported once, after
// a copy of it is kept, and stays as data.db.imported-<time>.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/migrate"
	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/show"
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
  restore <file> [--no-copy]  replace the database with a backup (.dump, or an old .db);
                              --no-copy: without a copy of it as it is first (a damaged
                              database cannot be copied)

  point-in-time recovery (pgBackRest; a panel's own PostgreSQL):
  pitr                        the recovery window and the backups
  pitr enable                 set it up (WAL archiving, a full backup weekly, a differential daily),
                              or have it go on where the archiving has stopped
  pitr disable                turn it off: what the archive has stays, and no WAL goes there
  pitr backup [full|diff|incr]
                              a backup now
  pitr restore --to <moment> [--yes]
                              put the database back to a moment: "2026-12-02 14:30" (this
                              server's time), 2026-12-02T14:30:00Z or Unix seconds

  a standby (a second server that follows this one and can take its place):
  standby-setup --standby <ip> [--host <this server's address>]
                              on the primary: a replication user and the join address
  standby <join address> [--cluster 17/main] [--yes]
                              on the new server: copy the primary and follow it
  replication                 the replication state (on either server)
  promote [--cluster 17/main] on the standby: become the primary (and the panel's database)
  standby-drop                on the primary: forget a standby that is gone for good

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

// again is how long the service waits before it tries to get back from a moment once more.
var again = time.Minute

// lookFor is how long a database that a restore has put back may be without an answer.
var lookFor = 2 * time.Minute

// openService opens the database for the service itself (the panel, or a node's
// agent), and first does the restores that wait for it: those asked for in
// Settings › Backup, and those of a command that was killed. Other commands
// leave them to the service: one that runs while it stops would swap the
// database under it.
func openService(home string) (*store.Store, error) {
	os.Remove(stoppedMark(home)) // it runs again
	for pglocal.ReadPending(home) != nil {
		hold, err := lockWork(home, log.Writer())
		if err != nil {
			return nil, err
		}
		how, err := momentRestore(home, hold, log.Writer())
		hold.Close()
		if err != nil {
			log.Print("point-in-time recovery: ", err)
		}
		if how != nil && how.Error+how.Note != "" {
			log.Print("point-in-time recovery: ", how.Error, how.Note)
		}
		if !errors.Is(err, errOwed) { // openStore waits a while for a PostgreSQL that somebody repairs
			break
		}
		time.Sleep(again) // the service does not end: an update that has not proven itself yet would be undone for it
	}
	if backup.Staged(home) {
		st, err := openToRestore(home)
		if err != nil {
			return nil, err
		}
		if o := backup.RestoreStaged(home, st); o != nil {
			log.Print(o)
		}
		st.Close()
	}
	st, err := openStore(home)
	if err == nil {
		os.Remove(pglocal.PendingFile(home)) // nothing from before may come over a panel that works
		st.SetSetting(store.KeyRelease, Version)
	}
	return st, err
}

// openToRestore is openStore for a restore. It also opens a database whose
// tables this version cannot use: those of a backup, when the server stopped
// before the ones from before it were back.
func openToRestore(home string) (*store.Store, error) {
	st, err := openStore(home)
	if errors.Is(err, store.ErrMigrate) {
		return store.OpenAsIs(dbTarget(home))
	}
	return st, err
}

// openStore opens the database. The first time a version on PostgreSQL starts
// on a server, it sets PostgreSQL up here (when no address is configured) and
// imports the old data.db.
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
	} else if pglocal.Root() && wantsExtras(home) {
		upgradeLocal(home, dsn, os.Stderr)
	}
	if err := judged(home, dsn); err != nil {
		return nil, err
	}
	st, err := openWait(dsn)
	if err != nil {
		if p := pglocal.ReadPending(home); p != nil {
			err = fmt.Errorf("%w (%s)", err, unfinishedMoment(p))
		}
		return nil, err
	}
	if err := judged(home, dsn); err != nil { // a restore has put it there while this one waited
		st.Close()
		return nil, err
	}
	if err := importLegacy(home, st, false, os.Stderr); err != nil {
		st.Close()
		return nil, fmt.Errorf("moving data.db into PostgreSQL: %w (data.db is unchanged)", err)
	}
	return st, nil
}

// judged is an error where the database is one that a restore has left, and nobody has said yet that it
// will do: it may be thrown away, so nobody else works with it until then.
func judged(home, dsn string) error {
	if p := pglocal.ReadPending(home); p != nil && p.Line > 0 {
		if c, ok := pglocal.ForDSN(dsn); ok && c.Unjudged() {
			return errors.New(unfinishedMoment(p))
		}
	}
	return nil
}

// noRoom adds to what is wrong with the database that its disk is full: PostgreSQL goes down by
// that, and says so in its log only.
func noRoom(dsn string, err error) error {
	if err == nil {
		return nil
	}
	if c, ok := pglocal.ForDSN(dsn); ok && c.Full() {
		return fmt.Errorf("%w (the disk of %s is full: make some room there, start PostgreSQL and then dunvex; docs/DATABASE.md says how)", err, c.Data)
	}
	return err
}

// openWait opens the database, waiting up to a minute for a server that is
// still starting (at boot, PostgreSQL and Dunvex start together).
func openWait(dsn string) (*store.Store, error) {
	deadline := time.Now().Add(time.Minute)
	for {
		st, err := store.Open(dsn)
		if err == nil || time.Now().After(deadline) {
			return st, noRoom(dsn, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "connection refused") && !strings.Contains(msg, "SQLSTATE 57P03") { // it starts, recovers or stops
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

// engineLine is the database in one line, for `dunvex info` and `dunvex db`.
func engineLine(st *store.Store) string { return databaseWords(st.ServerVersion(), st.Where())[0] }

// databaseWords is the database in one line, the fullest text first: without the
// package its version names and the options of its address, without its user, with
// its server only, and without an address.
func databaseWords(version, where string) []string {
	number, _, _ := strings.Cut(version, " ")
	major, _, _ := strings.Cut(number, ".")
	address, _, _ := strings.Cut(where, "?")
	words := []string{"PostgreSQL " + version + " · " + where, "PostgreSQL " + number + " · " + address,
		"PostgreSQL " + number + " · " + address[strings.LastIndex(address, "@")+1:]}
	if u, err := url.Parse(where); err == nil && u.Hostname() != "" {
		words = append(words, "PostgreSQL "+number+" · "+u.Hostname())
	}
	return append(words, "PostgreSQL "+number, "PostgreSQL "+major)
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
		dbRole = role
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
		noCopy := flag("--no-copy")
		if len(args) != 1 {
			return errors.New("usage: dunvex db restore <file> [--no-copy]")
		}
		return dbRestore(home, args[0], noCopy)
	case "pitr":
		return pitrCmd(home, args, flag, value)
	case "standby-setup":
		return standbySetup(home, value("--standby"), value("--host"))
	case "standby":
		cluster, yes := value("--cluster"), flag("--yes")
		if len(args) != 1 {
			return errors.New("usage: dunvex db standby <join address> [--cluster 17/main] [--yes] (dunvex db standby-setup prints the address on the primary)")
		}
		return standbyJoin(home, args[0], cluster, yes)
	case "promote":
		return promote(home, value("--cluster"))
	case "replication":
		c, err := pglocal.Find(value("--cluster"))
		if err != nil {
			return err
		}
		s, err := c.Replication()
		fmt.Print(s)
		return err
	case "standby-drop":
		c, err := localCluster(home)
		if err != nil {
			return err
		}
		if err := c.DropStandby(os.Stdout); err != nil {
			return err
		}
		fmt.Println("✓ the standby's slot, user and pg_hba.conf lines are gone: this server keeps no WAL for it and listens on itself only")
		return nil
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
	if st.Timescale() {
		fmt.Println("• Analytics series: TimescaleDB (compressed, rolled up by hour and day)")
	} else {
		fmt.Println("• Analytics series: plain tables")
	}
	if c, ok := pglocal.ForDSN(st.DSN()); ok {
		if c.PITREnabled() {
			fmt.Println("• Point-in-time recovery: on (dunvex db pitr)")
		} else {
			fmt.Println("• Point-in-time recovery: off (dunvex db pitr enable)")
		}
		if stopped := archiveStopped(c); stopped != nil {
			fmt.Println("  !", stopped)
		}
	}
	if old, _ := filepath.Glob(filepath.Join(home, "data.db.imported-*")); len(old) > 0 {
		fmt.Println("• The SQLite file from before PostgreSQL is kept:", old[len(old)-1])
	}
	return nil
}

// ---------------------------------------------------------------- the service

// serviceActive says whether dunvex.service runs from this home (the one to
// stop while data moves), or keeps failing and is started again and again; a
// service of another home is left alone.
func serviceActive(home string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	out, _ := exec.Command("systemctl", "is-active", "dunvex").Output() // an error with all but "active"
	switch strings.TrimSpace(string(out)) {
	case "active", "activating", "reloading", "deactivating", "failed":
	default:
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

func serviceDo(verb string) error {
	out, err := exec.Command("systemctl", verb, "dunvex").CombinedOutput()
	if err != nil {
		fmt.Printf("  ! systemctl %s dunvex: %v %s\n", verb, err, strings.TrimSpace(string(out)))
	}
	return err
}

// stoppedMark is there while a command has the service stopped for its work: a
// command that is killed leaves it behind, and the next one starts the service
// again as if it had stopped it itself.
func stoppedMark(home string) string { return filepath.Join(home, "service.stopped") }

// lockWork waits until no other process works on the panel's database with the
// service stopped (nor a pgBackRest that a killed one left behind).
func lockWork(home string, out io.Writer) (*os.File, error) {
	wait := time.AfterFunc(2*time.Second, func() { fmt.Fprintln(out, "• Another restore is at work: this one waits for it ...") })
	defer wait.Stop()
	return util.LockFile(filepath.Join(home, "service.lock"))
}

// goOn has the process outlive its terminal. The panel is down while it works,
// so nothing may end that half way: not a lost SSH connection (it hangs up, or
// leaves a pipe that nobody reads), and not Ctrl+C.
func goOn() {
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
	signal.Notify(make(chan os.Signal, 1), os.Interrupt, syscall.SIGTERM)
}

// withoutService does work on the database with the service stopped, one such
// work at a time (it gets the lock for that), and starts the service again
// whatever happens. It does that before a word is said of how it went: there may
// be nobody to read it. A service that did not run stays stopped.
func withoutService(home string, work func(hold *os.File) error) error {
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE) // a lost connection does not end it,
	hold, err := lockWork(home, os.Stdout)         // and Ctrl+C does as long as it only waits here
	if err != nil {
		return err
	}
	defer hold.Close()
	goOn()
	active := serviceActive(home)
	if mark := stoppedMark(home); active || util.FileExists(mark) {
		os.WriteFile(mark, nil, 0o600)
		defer func() {
			fmt.Println("• Starting the service ...")
			if serviceDo("start") == nil {
				os.Remove(mark)
			}
		}()
	}
	if active {
		fmt.Println("• Stopping the service: this goes on to its end now, also when the connection is lost ...")
		if serviceDo("stop") != nil {
			return errors.New("the service did not stop")
		}
	}
	return work(hold)
}

// detectRole: a node's service runs `dunvex node serve`.
var unitFile = "/etc/systemd/system/dunvex.service" // a test has its own

func detectRole() string {
	if b, err := os.ReadFile(unitFile); err == nil && strings.Contains(string(b), " node serve") {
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
	db, _, _ := paths(home)
	moved := false // the panel goes on with another database than the one it runs on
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
		empty := errors.Is(st.HasOwner(), store.ErrNoOwner)
		st.Close()
		if cur := dbTarget(home); cur != "" && cur != dsn {
			if p := pglocal.ReadPending(home); p != nil && p.Line > 0 && empty && !force && !util.FileExists(db) { // it would forget the way back
				return errors.New(unfinishedMoment(p))
			}
			if empty && !force && !util.FileExists(db) && !ownerless(cur) {
				return fmt.Errorf("the panel is on PostgreSQL already (%s), and the other database is empty: it would start empty there, and ask for a new owner. Nothing was changed. "+
					"Take it along first: systemctl stop dunvex; dunvex db backup move.dump; DUNVEX_DB='<the new address>' dunvex db restore move.dump; then this command again, and systemctl start dunvex", store.Redact(cur))
			}
			fmt.Println("  the database moves from", store.Redact(cur))
			moved = true
		}
		if err := writeDSN(home, dsn); err != nil {
			return err
		}
	}
	if !util.FileExists(db) && !force {
		look := func(*os.File) error {
			st, err := openStore(home)
			if err != nil {
				return err
			}
			defer st.Close()
			fmt.Println("• Nothing to move: no data.db here.", engineLine(st))
			return nil
		}
		if moved { // the service still works with the other one
			return withoutService(home, look)
		}
		return look(nil)
	}
	return withoutService(home, func(*os.File) error {
		st, err := openStore(home) // sets PostgreSQL up when needed; imports when it is empty
		if err != nil {
			return err
		}
		defer st.Close()
		if force {
			if err := importLegacy(home, st, true, os.Stdout); err != nil {
				return err
			}
		}
		if util.FileExists(db) {
			// asked for a move, and none happened: the database holds data already
			return fmt.Errorf("%s was not moved: PostgreSQL already holds Dunvex data (--force replaces it with data.db)", db)
		}
		return nil
	})
}

// ownerless says whether the database at an address is there, and holds no panel that somebody has
// set up.
func ownerless(dsn string) bool {
	st, err := store.Open(dsn)
	if err != nil {
		return false
	}
	defer st.Close()
	return errors.Is(st.HasOwner(), store.ErrNoOwner)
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

// dbRestore replaces the panel with a backup (a bundle, or a database alone):
// all of it, or nothing. A file that cannot be restored is refused before the
// service stops. noCopy does without the copy of the database as it is.
func dbRestore(home, file string, noCopy bool) error {
	if p := pglocal.ReadPending(home); p != nil && p.Line > 0 { // the service brings that to its end first
		return withoutService(home, func(*os.File) error { return errors.New(unfinishedMoment(p)) })
	}
	st, err := openToRestore(home)
	if why := store.Unusable(err); why != nil {
		return fmt.Errorf("no restore: the database does not open (%w). dunvex db pitr restore --to <moment> puts it back to a moment from before the damage", why)
	}
	if err != nil {
		return err
	}
	defer st.Close()
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	pass := os.Getenv("DUNVEX_BACKUP_PASSPHRASE")
	if pass == "" {
		pass = st.GetSetting(backup.KeyPassphrase, "")
	}
	up, err := backup.Unpack(raw, pass)
	if errors.Is(err, backup.ErrPassphrase) {
		return errors.New("this backup is encrypted: set DUNVEX_BACKUP_PASSPHRASE to its passphrase and try again")
	}
	if err == nil {
		err = up.Check(st)
	}
	if errors.Is(err, store.ErrNotDunvex) {
		if b := migrate.Sniff(raw); b != nil {
			return errors.New(b.NotRestore())
		}
	}
	if err != nil {
		return fmt.Errorf("no restore: %w", err)
	}
	how, err := restoreNow(home, st, up.Plain, filepath.Base(file), noCopy)
	if err != nil {
		return err
	}
	if how.Error != "" {
		return errors.New(how.String())
	}
	if up.Manifest != nil {
		fmt.Printf("• Files of the backup put back: %d (the panel's identity, certificates, receipts and photos)\n", len(up.Files))
	}
	fmt.Printf("✓ restored %s: %d rows\n", file, how.Rows)
	return nil
}

// restoreNow does a restore with the service stopped (see withoutService). Ctrl+C
// still makes pg_restore give up: then nothing is changed. What cannot be caught
// (the server loses power) leaves the restore staged: the service does it at its
// next start.
func restoreNow(home string, st *store.Store, plain []byte, from string, noCopy bool) (how *backup.Outcome, err error) {
	// One at a time, from the copy of the database to the start of the service: a
	// second command would work under the service that this one starts.
	wait := time.AfterFunc(2*time.Second, func() { fmt.Println("• Another restore is at work: this one waits for it ...") })
	done, err := st.LockRestore()
	wait.Stop()
	if err != nil {
		return nil, fmt.Errorf("no restore: %w", err)
	}
	defer done()
	safety := backup.NoCopy
	if noCopy {
		fmt.Println("• No copy of the database as it is now (--no-copy): this restore cannot be undone")
	} else {
		safety = backup.FreeName(filepath.Join(home, "backups", "before-restore-"+time.Now().Format("20060102-150405")), ".dump")
		os.MkdirAll(filepath.Dir(safety), 0o700)
		if err := st.Backup(safety); err != nil {
			return nil, backup.NotCopied(err)
		}
		fmt.Println("• A copy of the database as it is now:", safety)
	}
	err = withoutService(home, func(*os.File) (err error) {
		if p := pglocal.ReadPending(home); p != nil && p.Line > 0 { // PostgreSQL may run with half of it
			return errors.New(unfinishedMoment(p))
		}
		os.Remove(pglocal.PendingFile(home)) // of two restores asked for, the last one counts
		how, err = backup.RestoreNow(home, st, plain, from, safety)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("no restore, and nothing was changed: %w", err)
	}
	return how, nil
}

// ---------------------------------------------------------------- PostgreSQL on this server

// setupLocalPostgres installs PostgreSQL when it is missing (17 from the
// PostgreSQL project's own packages for a panel, the system's packages for a
// node or relay), tunes a fresh install for the role, makes the role and
// database "dunvex" with a new password, and writes the address to db.dsn.
// A panel also gets TimescaleDB for its analytics series and point-in-time
// recovery (pgBackRest); either one that cannot be set up is reported, and
// the panel works without it.
func setupLocalPostgres(home, role string, out io.Writer) (string, error) {
	if !pglocal.Root() {
		return "", errors.New("PostgreSQL is set up by root on a Linux server")
	}
	wait := time.AfterFunc(2*time.Second, func() {
		fmt.Fprintln(out, "• Another installation is setting the database up: this one waits for it ...")
	})
	hold, err := util.LockFile(filepath.Join(home, "db-setup.lock"))
	wait.Stop()
	if err != nil {
		return "", err
	}
	defer hold.Close()
	if dsn := dbTarget(home); dsn != "" { // another process finished it meanwhile
		return dsn, nil
	}
	mark := filepath.Join(home, "db-setup.begun") // one that was cut off still has the packages and the tuning to finish
	fresh := util.FileExists(mark)
	if fresh || !pglocal.Installed() {
		os.WriteFile(mark, nil, 0o600)
		fmt.Fprintln(out, "• Installing PostgreSQL ...")
		if err := pglocal.InstallPackages(role, out); err != nil {
			return "", err
		}
		fresh = true
	} else {
		fmt.Fprintln(out, "• PostgreSQL is already installed: using it")
	}
	c, err := pglocal.Newest()
	if err != nil {
		return "", err
	}
	restart := false
	if fresh {
		fmt.Fprintf(out, "• Tuning PostgreSQL %s for a %s (%d MB of memory) ...\n", c.Version, role, pglocal.MemMB())
		show.SQL("tuning.sql", pglocal.Tuning(role))
		if err := c.PSQL("postgres", pglocal.Tuning(role)); err != nil {
			return "", fmt.Errorf("tuning: %w", err)
		}
		restart = true
	}
	if role == "panel" {
		added, _ := addTimescale(&c, out)
		restart = restart || added
	}
	if restart {
		if err := c.Ctl("restart"); err != nil {
			return "", err
		}
		if err := c.WaitReady(false, time.Minute); err != nil {
			return "", err
		}
	}
	pass := util.RandomString(32) // letters and digits: nothing to escape in SQL or the address
	if err := c.PSQL("postgres", roleSQL(pass)); err != nil {
		return "", fmt.Errorf("making the database: %s", strings.ReplaceAll(err.Error(), pass, "xxxxx"))
	}
	if err := c.PSQL("postgres", "SELECT 'CREATE DATABASE dunvex OWNER dunvex ENCODING ''UTF8'' LC_COLLATE ''C'' LC_CTYPE ''C'' TEMPLATE template0' "+
		"WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'dunvex')\\gexec\n"+
		"ALTER DATABASE dunvex OWNER TO dunvex;\nALTER DATABASE dunvex SET synchronous_commit = off;\nREVOKE ALL ON DATABASE dunvex FROM PUBLIC;\n"+
		"GRANT CONNECT, TEMPORARY ON DATABASE dunvex TO dunvex;\n"); err != nil {
		return "", fmt.Errorf("making the database: %w", err)
	}
	if role == "panel" {
		createTimescale(c, out)
		enablePITR(&c, out)
		os.WriteFile(extrasMark(home), []byte("1\n"), 0o600)
	}
	dsn := fmt.Sprintf("postgres://dunvex:%s@127.0.0.1:%d/dunvex?sslmode=disable", pass, c.Port)
	if err := writeDSN(home, dsn); err != nil {
		return "", err
	}
	os.Remove(mark)
	fmt.Fprintf(out, "  ✓ PostgreSQL %s on 127.0.0.1:%d, database and user dunvex, a new password in %s (root only)\n", c.Version, c.Port, dsnFile(home))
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

// addTimescale installs TimescaleDB and loads it at start; it says when
// PostgreSQL needs a restart for it. Without it the series use plain tables.
func addTimescale(c *pglocal.Cluster, out io.Writer) (bool, error) {
	fmt.Fprintln(out, "• TimescaleDB for the analytics series ...")
	restart, err := c.AddTimescale("", out)
	if err != nil {
		fmt.Fprintln(out, "  ! TimescaleDB is not installed (", err, "): the analytics series use plain tables")
	}
	return restart, err
}

// createTimescale puts the extension in the database (as a superuser: the
// dunvex user cannot); the series choose it at the panel's first start.
func createTimescale(c pglocal.Cluster, out io.Writer) {
	if !c.TimescaleAvailable() || !strings.Contains(c.Setting("shared_preload_libraries"), "timescaledb") {
		return
	}
	if err := c.PSQL("dunvex", "CREATE EXTENSION IF NOT EXISTS timescaledb;\n"); err != nil {
		fmt.Fprintln(out, "  ! TimescaleDB is installed but not in the database (", err, "): the analytics series use plain tables")
		return
	}
	fmt.Fprintf(out, "  ✓ TimescaleDB %s\n", c.TimescaleVersion("dunvex"))
}

func enablePITR(c *pglocal.Cluster, out io.Writer) error {
	fmt.Fprintln(out, "• Point-in-time recovery (pgBackRest, WAL archiving) ...")
	if err := c.EnablePITR(out); err != nil {
		again := "later: dunvex db pitr enable"
		if c.PITRSetUp() {
			again = "the panel tries it again every hour"
		}
		fmt.Fprintln(out, "  ! not set up (", err, "): backups are pg_dump files only;", again)
		return err
	}
	fmt.Fprintf(out, "  ✓ every change archived (at most %s later), a full backup weekly and a differential daily, in %s\n",
		pglocal.ArchiveTimeout, pglocal.RepoPath(*c))
	return nil
}

// extrasMark says the one-time upgrade below ran (or a fresh setup did it).
func extrasMark(home string) string { return filepath.Join(home, "pg-extras.done") }

// wantsExtras says whether the upgrade below has still to run: for a panel, once.
// A node or a relay keeps its small PostgreSQL as it is, whatever command opens
// the database there.
func wantsExtras(home string) bool {
	return dbRole == "panel" && detectRole() == "panel" && !util.FileExists(extrasMark(home))
}

// upgradeLocal gives a panel whose PostgreSQL an earlier version set up here
// what this version adds, once: TimescaleDB (while the analytics series have
// not chosen their tables) and point-in-time recovery. A failure is reported
// and the panel starts without it. The panel and its VPN are down meanwhile, so
// it does not wait long for apt; where apt was busy, the next start tries again.
func upgradeLocal(home, dsn string, out io.Writer) {
	pglocal.Patience = 20 * time.Second
	var err error
	defer func() {
		if !errors.Is(err, pglocal.ErrBusy) {
			os.WriteFile(extrasMark(home), []byte("1\n"), 0o600)
		}
	}()
	c, ok := pglocal.ForDSN(dsn)
	if !ok {
		return
	}
	if c.Ensure() != nil {
		return
	}
	if made, _ := c.Query("dunvex", "SELECT to_regclass('traffic_user_1m') IS NOT NULL"); made != "t" && c.TimescaleVersion("dunvex") == "" {
		var restart bool
		if restart, err = addTimescale(&c, out); restart && c.Ctl("restart") == nil {
			c.WaitReady(false, time.Minute)
		}
		createTimescale(c, out)
	}
	if !errors.Is(err, pglocal.ErrBusy) && !c.PITREnabled() {
		err = enablePITR(&c, out)
	}
}

// noMoments takes point-in-time recovery off a node that an earlier version gave it: its
// archive only grows there (see DropPITR). The archive of a server that has been a
// panel stays.
func noMoments(st *store.Store) {
	c, ok := pglocal.ForDSN(st.DSN())
	if !ok || !pglocal.Root() || !c.PITRSetUp() || !st.NoAdmin() {
		return
	}
	if err := c.DropPITR(); err != nil {
		log.Print("point-in-time recovery stays on: ", err)
		return
	}
	log.Print("point-in-time recovery is off, and its archive is gone: a node has nothing to go back to")
}

// localCluster is the PostgreSQL here that holds the panel's database.
func localCluster(home string) (pglocal.Cluster, error) {
	if !pglocal.Root() {
		return pglocal.Cluster{}, errors.New("run this as root on the server")
	}
	dsn := dbTarget(home)
	if dsn == "" {
		return pglocal.Cluster{}, errors.New("no database yet (dunvex db install-postgres)")
	}
	c, ok := pglocal.ForDSN(dsn)
	if !ok {
		return c, fmt.Errorf("the database is not on this server (%s): its own server keeps its backups", store.Redact(dsn))
	}
	return c, nil
}

// ---------------------------------------------------------------- point-in-time recovery

const keyPITRLast = "pitr_last" // the last point-in-time restore (JSON)

// PITRResult is how the last point-in-time restore went (shown in the panel).
type pitrResult struct {
	At     int64  `json:"at"`
	Target int64  `json:"target"`
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"` // of one that went through: there is no copy from before it, or the damage was there already
}

func pitrCmd(home string, args []string, flag func(string) bool, value func(string) string) error {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	p := pglocal.ReadPending(home)
	if p != nil && p.Line > 0 && (sub == "enable" || sub == "disable" || sub == "backup") { // it needs the archive as it is
		return errors.New(unfinishedMoment(p))
	}
	switch sub {
	case "status":
		c, err := localCluster(home)
		if err != nil {
			return err
		}
		if p != nil {
			fmt.Println("•", unfinishedMoment(p))
		}
		return pitrStatus(c)
	case "enable":
		c, err := localCluster(home)
		if err != nil {
			return err
		}
		if err := c.EnablePITR(os.Stdout); err != nil {
			if stopped := archiveStopped(c); stopped != nil {
				err = fmt.Errorf("%w. %w", err, stopped)
			}
			return err
		}
		fmt.Println("✓ point-in-time recovery is on")
		return pitrStatus(c)
	case "disable":
		c, err := localCluster(home)
		if err != nil {
			return err
		}
		stay := "stay in " + pglocal.RepoPath(c)
		if c.PITRSetUp() {
			kept, err := c.DisablePITR()
			if err != nil {
				return err
			}
			if kept != "" {
				stay = "stay where they are, and pgBackRest's config, which is not as Dunvex wrote it, is " + kept + " now (dunvex db pitr enable takes it up again)"
			}
		}
		fmt.Println("✓ point-in-time recovery is off. The backups that it has made", stay)
		return nil
	case "backup":
		c, err := localCluster(home)
		if err != nil {
			return err
		}
		kind := "incr"
		if len(args) > 1 {
			kind = args[1]
		}
		if !c.PITREnabled() {
			return errors.New("point-in-time recovery is off (dunvex db pitr enable)")
		}
		if err := c.Backup(kind); err != nil {
			return err
		}
		fmt.Println("✓", kind, "backup")
		return pitrStatus(c)
	case "restore":
		to, yes := value("--to"), flag("--yes")
		if to == "" {
			return errors.New(`usage: dunvex db pitr restore --to "2026-12-02 14:30" [--yes]`)
		}
		return pitrRestore(home, to, yes)
	}
	return fmt.Errorf("unknown pitr command %q (status, enable, disable, backup, restore)", sub)
}

// archiveStopped says that no WAL gets into the archive that was set up (nil: it does, or there is
// none, or PostgreSQL is down).
func archiveStopped(c pglocal.Cluster) error {
	switch a := c.Archive(time.Now()); a.State {
	case "fails":
		return fmt.Errorf("WAL archiving does not work: PostgreSQL keeps the WAL since %s for it (%s, with %s free). The panel tries again every hour; dunvex db pitr enable tries now, and says what is wrong",
			a.Since.Format("2006-01-02 15:04"), human(uint64(a.Waits)), human(uint64(a.Free)))
	case "paused":
		return errors.New("WAL archiving is paused: it did not work, and the WAL would have filled the disk. The panel tries again every hour; dunvex db pitr enable tries now, and says what is wrong")
	case "off":
		return errors.New("PostgreSQL does not archive its WAL: dunvex db pitr enable turns that on")
	case "others":
		return errors.New("PostgreSQL archives its WAL in a way of its own (archive_command), and Dunvex keeps out of that")
	}
	return nil
}

func pitrStatus(c pglocal.Cluster) error {
	stopped := archiveStopped(c)
	if !c.PITREnabled() {
		fmt.Println("• Point-in-time recovery: off (dunvex db pitr enable)")
		if stopped != nil {
			fmt.Println("  !", stopped)
		}
		return nil
	}
	info, err := c.PITRInfo()
	if err != nil {
		if stopped != nil {
			fmt.Println("•", stopped)
		}
		return err
	}
	ok, failed := c.LastArchived()
	_, err = c.InRecovery()
	down := err != nil
	fmt.Printf("• Point-in-time recovery for PostgreSQL %s: %s\n", c, info.Status)
	if info.From > 0 {
		until := "now"
		if end := c.ArchiveEnd(info); (stopped != nil || down) && end > 0 {
			until = time.Unix(end, 0).Format("2006-01-02 15:04:05")
		}
		fmt.Printf("  a restore can reach any moment from %s to %s\n", time.Unix(info.From, 0).Format("2006-01-02 15:04:05"), until)
	}
	if stopped != nil {
		fmt.Println("  !", stopped)
	} else if down {
		fmt.Println("  ! PostgreSQL does not answer, so nothing is archived now: its log says why")
	} else if !ok.IsZero() {
		fmt.Printf("  WAL last archived %s ago", time.Since(ok).Round(time.Second))
		if failed.After(ok) {
			fmt.Printf(", ! and failed after it (%s): PostgreSQL's log says why", failed.Format("15:04:05"))
		}
		fmt.Println()
	}
	for _, b := range info.Backups {
		bad := ""
		if b.Error {
			bad = " ! damaged"
		}
		fmt.Printf("  %-26s %-4s %s · %s in the repository%s\n", b.Label, b.Type, time.Unix(b.Stop, 0).Format("2006-01-02 15:04"), human(uint64(b.Repo)), bad)
	}
	return nil
}

// errBackupWaits: it would come over the moment at the service's next start.
var errBackupWaits = errors.New("a restore of a backup is at work, or was cut off: the service finishes it when it starts (systemctl start dunvex). Then run this again")

func pitrRestore(home, to string, yes bool) error {
	target, err := pglocal.ParseTarget(to)
	if err != nil {
		return err
	}
	c, err := localCluster(home)
	if err != nil {
		return err
	}
	if backup.Staged(home) {
		return errBackupWaits
	}
	if cut := pglocal.ReadPending(home); cut == nil || !cut.Begun() { // one that has begun goes to its end
		if err := archiveStopped(c); err != nil {
			return fmt.Errorf("no restore: %w", err)
		}
		if err := c.Room(target.Unix()); err != nil {
			return err
		}
	}
	first := "a pg_dump copy of it as it is now is kept first, in the backups: restoring it undoes this"
	if !c.Online {
		first = "PostgreSQL is down: if it does not start, there will be no copy of the database as it is now"
	}
	fmt.Printf("The database goes back to %s: what changed after it is undone (%s).\n", target.Format("2006-01-02 15:04:05 MST"), first)
	if !yes && !confirm() {
		return errors.New("not restored")
	}
	var how *pitrResult
	err = withoutService(home, func(hold *os.File) error {
		if backup.Staged(home) { // of one that this one has waited for, and that was cut off
			return errBackupWaits
		}
		// from here on the next start of the service finishes it, if this is cut off
		p := &pglocal.Pending{To: target.Unix()}
		if cut := pglocal.ReadPending(home); cut != nil && cut.Tries > 0 {
			// this one replaces one that was cut off: the copy from before that one
			// is the one from before this one, and what it has put back may do
			p.Tries, p.Safety, p.NoCopy, p.Line, p.Back, p.End = 1, cut.Safety, cut.NoCopy, cut.Line, cut.Back, cut.End
			p.AtEnd = cut.AtEnd && cut.To == p.To
		}
		if err := p.Save(home); err != nil {
			return fmt.Errorf("not restored: %w", err)
		}
		how, err = momentRestore(home, hold, os.Stdout)
		return err
	})
	if how != nil && how.Error != "" {
		return errors.New(how.Error)
	}
	if err != nil {
		return err
	}
	fmt.Println("✓ the database is back to", target.Format("2006-01-02 15:04:05 MST"))
	if how.Note != "" {
		fmt.Println("  !", how.Note)
	}
	return nil
}

// unfinishedMoment says what a restore to a moment that waits means.
func unfinishedMoment(p *pglocal.Pending) string {
	how := "is at work, or was cut off: the service goes on with it"
	if p.Failed != "" {
		how = fmt.Sprintf("failed (%s), and the database is not back to what it was before yet: the service goes on with that", p.Failed)
	}
	return fmt.Sprintf("a restore to %s %s when it starts (systemctl start dunvex)", time.Unix(p.To, 0).Format("2006-01-02 15:04:05 MST"), how)
}

// errOwed: PostgreSQL runs, but with a database that is not the panel's.
var errOwed = errors.New("PostgreSQL runs now with a database that the panel must not work with: the service goes on with it when it starts, or run dunvex db pitr restore again, also with another moment")

// momentRestore does the restore to a moment that waits in home, or goes on with
// one that was cut off, and says how it went, also to the panel. It waits there
// until it has come to its end: with an error PostgreSQL has no files to start
// with, or runs with a database that nobody may use (errOwed), and the next start
// tries again. Its caller holds the lock (lockWork).
func momentRestore(home string, hold *os.File, out io.Writer) (*pitrResult, error) {
	p := pglocal.ReadPending(home)
	if p == nil { // the process this one waited for has done it
		return &pitrResult{}, nil
	}
	p.Tries++
	p.Save(home) // on a full disk it goes on all the same: this try may be what makes PostgreSQL start
	dsn := dbTarget(home)
	c, ok := pglocal.ForDSN(dsn)
	err := errors.New("the database is not on this server")
	if ok {
		err = applyPITR(home, dsn, &c, p, hold, out)
	}
	if err != nil && ok && c.Unfinished() && takesCopy(p) && c.Alone(p, hold, out) == nil {
		keepPassword(&c, dsn)
	}
	if err != nil && ok && c.Unfinished() && p.Begun() {
		p.Save(home) // with why it failed
		is := ""
		if p.Safety != "" {
			is = " (the copy of the database from before it is " + p.Safety + ")"
		}
		return nil, fmt.Errorf("%w. PostgreSQL cannot start until a restore goes through: the service tries again when it starts, or run dunvex db pitr restore again, also with another moment%s", err, is)
	}
	if err != nil && ok && c.Unjudged() && p.Line > 0 {
		if err = fromCopy(&c, dsn, p, err, out); c.Unjudged() {
			p.Save(home)
			return nil, fmt.Errorf("%w. %w", err, errOwed)
		}
	}
	how := &pitrResult{At: time.Now().Unix(), Target: p.To}
	if err != nil {
		how.Error = err.Error()
	}
	if err = nil; !ok || c.Online {
		var st *store.Store
		if st, err = openWait(dsn); err == nil {
			if how.Error == "" && p.NoCopy != "" {
				how.Note = "there is no copy of the database from before this restore: " + p.NoCopy
				if damage := st.Damaged(); damage != nil {
					how.Note = fmt.Sprintf("choose an earlier moment: at this one too, %v. And %s", damage, how.Note)
				}
			}
			note, _ := json.Marshal(how)
			st.SetSetting(keyPITRLast, string(note))
			logPITR(st, how)
			st.Close()
		}
	}
	os.Remove(pglocal.PendingFile(home))
	if how.Error == "" {
		c.StartingPoint(hold, out)
	}
	return how, err
}

// applyPITR keeps a pg_dump copy of the database as it is, then restores it to
// the moment p asks for.
func applyPITR(home, dsn string, c *pglocal.Cluster, p *pglocal.Pending, hold *os.File, out io.Writer) error {
	// one is enough: after a cut-off the database may be another one
	if p.Safety == "" && p.NoCopy == "" && p.Line == 0 && p.Tries <= pglocal.MaxTries {
		// a safety copy the backups list shows: restoring it undoes the restore
		safety := backup.FreeName(filepath.Join(home, "backups", "before-restore-pitr-"+time.Now().Format("20060102-150405")), ".dump")
		if damage, err := copyFor(c, dsn, safety); err != nil {
			return fmt.Errorf("no restore: the copy of the database as it is failed: %w", err)
		} else if damage != "" {
			// the archive still holds it; the restore is what can repair such a database
			fmt.Fprintln(out, "  ! no pg_dump copy of the database as it is:", damage)
			p.NoCopy = damage
		} else {
			fmt.Fprintln(out, "• A copy of the database as it is now:", safety)
			p.Safety = safety
		}
		p.Save(home)
	}
	err := c.RestorePITR(home, p, hold, out, func() (bool, error) { return usable(c, dsn) })
	if !c.Unfinished() {
		keepPassword(c, dsn)
	}
	return err
}

// usable is what the panel says to a database that a restore has put back: why it cannot work
// with it (nil: it can), and whether it is sure of that.
func usable(c *pglocal.Cluster, dsn string) (sure bool, why error) {
	for end := time.Now().Add(lookFor); ; time.Sleep(2 * time.Second) {
		keepPassword(c, dsn)
		st, err := openWait(dsn)
		if err == nil {
			err = st.HasOwner()
			st.Close()
		}
		switch {
		case errors.Is(err, store.ErrNoOwner):
			return true, errors.New("nobody had set the panel up by then: it would be empty, and ask for a new owner")
		case err == nil || !store.Passing(err):
			return true, err
		case time.Now().After(end):
			return false, err
		}
	}
}

// fromCopy puts the copy from before a restore in place of what the restore has left, where the
// archive has not brought the database from before back however often that was tried (err says why), or
// not all of it.
func fromCopy(c *pglocal.Cluster, dsn string, p *pglocal.Pending, err error, out io.Writer) error {
	var short pglocal.Short
	if !errors.As(err, &short) && !takesCopy(p) {
		return err
	}
	fmt.Fprintln(out, "  !", err)
	fmt.Fprintln(out, "• The copy from before the restore takes its place:", p.Safety, "...")
	st, e := store.OpenAsIs(dsn)
	if e == nil {
		e = st.PutBack(p.Safety)
		st.Close()
	}
	if short.Why != nil { // the panel can work with that one as well
		c.Settle()
		if e != nil {
			fmt.Fprintln(out, "  !", e)
			return err
		}
		return fmt.Errorf("%w. The archive did not give all of the database from before back, so the copy from before it is in place now (its analytics are older)", short.Why)
	}
	if e == nil {
		_, e = usable(c, dsn)
	}
	if e != nil {
		return fmt.Errorf("%w; and the copy from before it does not take its place: %w", err, e)
	}
	c.Settle()
	return fmt.Errorf("%w; the copy from before it is in place now (its analytics are older)", err)
}

// takesCopy says whether the way back was tried often enough, and there is a copy to take instead.
func takesCopy(p *pglocal.Pending) bool {
	return p.Line > 0 && p.Tries > 2*pglocal.MaxTries && p.Safety != ""
}

// copyFor makes the pg_dump copy of the database before a restore to a moment. damage
// says why none can be made, where the database is what the restore has to repair.
func copyFor(c *pglocal.Cluster, dsn, file string) (damage string, err error) {
	if c.Unfinished() {
		return "PostgreSQL does not start: it has not all of its files", nil
	}
	if err := c.Ensure(); err != nil {
		return fmt.Sprintf("PostgreSQL does not start (%v)", err), nil
	}
	st, err := openWait(dsn)
	if errors.Is(err, store.ErrMigrate) { // its tables are another version's
		st, err = store.OpenAsIs(dsn)
	}
	if why := store.Unusable(err); why != nil {
		return fmt.Sprintf("it does not open (%v)", why), nil
	}
	if err != nil {
		if _, e := c.Query("postgres", "SELECT 1"); e != nil {
			return fmt.Sprintf("PostgreSQL lets nobody in (%v)", err), nil
		}
		return "", err
	}
	defer st.Close()
	os.MkdirAll(filepath.Dir(file), 0o700)
	if err = st.Backup(file); errors.Is(err, store.ErrDamaged) {
		return err.Error(), nil
	}
	return "", err
}

// keepPassword sets the dunvex user's password to the one in the address
// again: a moment from before it was changed brings the older one back.
func keepPassword(c *pglocal.Cluster, dsn string) {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil || u.User.Username() != "dunvex" {
		return
	}
	if pass, ok := u.User.Password(); ok && pass != "" && !strings.ContainsAny(pass, `'\`) {
		c.PSQL("postgres", roleSQL(pass))
	}
}

// logPITR puts the restore in the panel's log (after it: the restored
// database's log does not hold what came later).
func logPITR(st *store.Store, how *pitrResult) {
	when := time.Unix(how.Target, 0).UTC().Format("2006-01-02 15:04:05 UTC")
	if how.Error != "" {
		st.Log("settings", "point-in-time recovery to %s failed: %s", when, how.Error)
		return
	}
	note := ""
	if how.Note != "" {
		note = "; " + how.Note
	}
	st.Log("settings", "the database was put back to %s (point-in-time recovery)%s", when, note)
}

func confirm() bool {
	fmt.Print("Type yes to go on: ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line) == "yes"
}

// ---------------------------------------------------------------- a standby

func standbySetup(home, standbyIP, host string) error {
	if standbyIP == "" {
		return errors.New("usage: dunvex db standby-setup --standby <the standby's IP address> [--host <this server's address>]")
	}
	c, err := localCluster(home)
	if err != nil {
		return err
	}
	if host == "" {
		host = pglocal.HostAddress()
	}
	if host == "" {
		return errors.New("this server's address is not clear: add --host <address>")
	}
	j, err := c.StandbySetup(standbyIP, host, "dunvex", os.Stdout)
	if err != nil {
		return err
	}
	fmt.Printf(`✓ PostgreSQL %s is ready for a standby at %s.

On the standby server (Dunvex installed there with "install.sh", its service stopped), run as root:

  dunvex db standby '%s'

The address holds a new password for replication only: keep it to yourself. Port %d must be
open from %s to this server, and closed to everyone else.
`, c, standbyIP, j, j.Port, standbyIP)
	return nil
}

func standbyJoin(home, join, cluster string, yes bool) error {
	if !pglocal.Root() {
		return errors.New("run this as root on the standby server")
	}
	j, err := pglocal.ParseJoin(join)
	if err != nil {
		return err
	}
	if !pglocal.Installed() {
		fmt.Println("• Installing PostgreSQL ...")
		if err := pglocal.InstallPackages("panel", os.Stdout); err != nil {
			return err
		}
	}
	c, err := pglocal.Find(cluster)
	if err != nil {
		return err
	}
	fmt.Printf("PostgreSQL %s on this server becomes a copy of %s:%d and follows it: what it holds now is set aside (kept in %s.before-standby-<time>).\n", c, j.Host, j.Port, c.Data)
	if !yes && !confirm() {
		return errors.New("not changed")
	}
	goOn() // half a copy of the primary is no PostgreSQL; the copying gives up on Ctrl+C, and puts back what was here
	if serviceActive(home) {
		fmt.Println("• Stopping Dunvex here: a standby takes no writes until it is promoted")
		serviceDo("stop")
		exec.Command("systemctl", "disable", "dunvex").Run()
	}
	if err := c.StandbyJoin(j, os.Stdout); err != nil {
		return err
	}
	s, _ := c.Replication()
	fmt.Print("✓ ", s)
	fmt.Println("To switch to this server: dunvex db promote (then start Dunvex here and point the panel's address at it)")
	return nil
}

// promote makes the standby the primary and this server's panel database:
// the dunvex user gets a new password, written to db.dsn here.
func promote(home, cluster string) error {
	if !pglocal.Root() {
		return errors.New("run this as root on the standby server")
	}
	c, err := pglocal.Find(cluster)
	if err != nil {
		return err
	}
	if err := c.Promote(os.Stdout); err != nil {
		return err
	}
	pass := util.RandomString(32)
	if err := c.PSQL("postgres", roleSQL(pass)); err != nil {
		return fmt.Errorf("the dunvex user: %s", strings.ReplaceAll(err.Error(), pass, "xxxxx"))
	}
	os.MkdirAll(home, 0o700)
	if err := writeDSN(home, fmt.Sprintf("postgres://dunvex:%s@127.0.0.1:%d/dunvex?sslmode=disable", pass, c.Port)); err != nil {
		return err
	}
	os.WriteFile(extrasMark(home), []byte("1\n"), 0o600)
	fmt.Printf(`✓ PostgreSQL %s is the primary now; the panel's database address is in %s.

Next:
  1. Make sure the old primary does not take writes again: stop Dunvex and PostgreSQL there
     (later it can become this server's standby: dunvex db standby-setup here, then
     dunvex db standby there).
  2. Start Dunvex here: systemctl enable --now dunvex
  3. Point the panel's domain (and the nodes' panel address) at this server.
`, c, dsnFile(home))
	return nil
}
