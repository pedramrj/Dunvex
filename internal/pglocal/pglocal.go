// Package pglocal is PostgreSQL on this server, run by root: its clusters,
// packages and settings, TimescaleDB, pgBackRest (point-in-time recovery) and
// a streaming standby. Debian and Ubuntu (pg_lsclusters, pg_ctlcluster) get
// all of it; other systems get one cluster on 5432 and what their packages
// offer.
package pglocal

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/show"
)

//go:embed pglocal.go
var source string // for the installer's screen

// Cluster is one PostgreSQL server here.
type Cluster struct {
	Version string // major version, like "17"
	Name    string // the cluster's name ("main"; RHEL and the like have one)
	Port    int
	Data    string // the data directory
	Online  bool

	// The lock of the work on its files that must come to its end (RestorePITR):
	// while it is set, pgBackRest holds it too, away from the terminal.
	hold *os.File
	note *Pending // what is noted of that work
	was  uint64   // the timeline the database was on before it (0: not known)
	lost bool     // it is neither what it was nor at the moment (see replay)
	dead bool     // it is of no use any more: it did not start (Ensure), or it lets nobody in
}

func (c Cluster) String() string { return c.Version + "/" + c.Name }

// Root says whether this process can run PostgreSQL here (root on Linux; tests
// put stand-ins for its commands on PATH and say yes).
var Root = func() bool { return runtime.GOOS == "linux" && os.Geteuid() == 0 }

// Command is the first of the commands on PATH ("" when none is).
func Command(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func debian() bool { return Command("pg_lsclusters") != "" }

// Installed says whether PostgreSQL's server is here.
func Installed() bool {
	if debian() {
		out, _ := exec.Command("pg_lsclusters", "--no-header").Output()
		return strings.TrimSpace(string(out)) != ""
	}
	return Command("postgres", "postmaster") != "" || exists("/usr/bin/postgresql-setup")
}

// rhelData is where RHEL and the like keep PostgreSQL's files.
var rhelData = "/var/lib/pgsql/data"

// Clusters lists the PostgreSQL servers here.
func Clusters() ([]Cluster, error) {
	if !debian() { // RHEL and the like: one server on 5432
		c := Cluster{Name: "main", Port: 5432, Data: rhelData, Online: true}
		if out, err := AsPostgres("psql", "-XtAc", "SHOW server_version_num").Output(); err == nil {
			if n, _ := strconv.Atoi(strings.TrimSpace(string(out))); n > 0 {
				c.Version = strconv.Itoa(n / 10000)
			}
		}
		if c.Version == "" { // down, or still starting: its files say which version it is
			b, _ := os.ReadFile(filepath.Join(c.Data, "PG_VERSION"))
			if c.Version = strings.TrimSpace(string(b)); c.Version == "" {
				return nil, errors.New("PostgreSQL does not answer")
			}
			c.Online = exec.Command("systemctl", "is-active", "--quiet", "postgresql").Run() == nil
		}
		return []Cluster{c}, nil
	}
	out, err := exec.Command("pg_lsclusters", "--no-header").Output()
	if err != nil {
		return nil, err
	}
	var list []Cluster
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line) // Ver Cluster Port Status Owner Data-directory Log-file
		if len(f) < 6 {
			continue
		}
		port, _ := strconv.Atoi(f[2])
		list = append(list, Cluster{Version: f[0], Name: f[1], Port: port, Data: f[5], Online: strings.HasPrefix(f[3], "online")})
	}
	return list, nil
}

// Find is the cluster "17/main" (or "main"), or with name "" the newest one.
func Find(name string) (Cluster, error) {
	list, err := Clusters()
	if err != nil {
		return Cluster{}, err
	}
	var best *Cluster
	for i, c := range list {
		if name != "" {
			if name == c.String() || name == c.Name {
				return c, nil
			}
			continue
		}
		if best == nil || atoi(c.Version) > atoi(best.Version) || (c.Version == best.Version && c.Name == "main") {
			best = &list[i]
		}
	}
	if best == nil {
		if name != "" {
			return Cluster{}, fmt.Errorf("no PostgreSQL cluster %q here (pg_lsclusters lists them)", name)
		}
		return Cluster{}, errors.New("PostgreSQL is installed but has no cluster (pg_createcluster)")
	}
	return *best, nil
}

// ByPort is the cluster serving the port.
func ByPort(port int) (Cluster, bool) {
	list, _ := Clusters()
	for _, c := range list {
		if c.Port == port {
			return c, true
		}
	}
	return Cluster{}, false
}

// ForDSN is the cluster here behind a database address, when it is on this
// server (127.0.0.1, localhost, ::1 or a socket).
func ForDSN(dsn string) (Cluster, bool) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return Cluster{}, false
	}
	host, port := u.Hostname(), 5432
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	if h := u.Query().Get("host"); host == "" && h != "" {
		host = h
	}
	if ip := net.ParseIP(host); !(host == "localhost" || strings.HasPrefix(host, "/") || (ip != nil && ip.IsLoopback())) {
		return Cluster{}, false
	}
	return ByPort(port)
}

// Newest is the newest cluster, started (and its service enabled) when it is down.
func Newest() (Cluster, error) {
	if !debian() {
		exec.Command("systemctl", "enable", "--now", "postgresql").Run()
	}
	c, err := Find("")
	if err != nil {
		return c, err
	}
	if err := c.Ensure(); err != nil {
		return c, err
	}
	return c, nil
}

// Ensure starts the cluster when it is down and enables PostgreSQL at boot.
func (c *Cluster) Ensure() error {
	if !c.Online {
		if err := c.Ctl("start"); err != nil {
			c.dead = true
			return err
		}
		c.Online = true
	}
	exec.Command("systemctl", "enable", "postgresql").Run()
	return nil
}

// Ctl starts, stops, restarts, reloads or promotes the cluster (to the end, also
// when the terminal goes away or somebody presses Ctrl+C).
func (c Cluster) Ctl(action string) error {
	var cmd *exec.Cmd
	switch {
	case debian():
		cmd = exec.Command("pg_ctlcluster", c.Version, c.Name, action)
	case action == "promote":
		cmd = AsPostgres("pg_ctl", "promote", "-D", c.Data)
	default:
		cmd = exec.Command("systemctl", action, "postgresql")
	}
	ownSession(cmd)
	if out, err := show.Run(cmd); err != nil {
		return fmt.Errorf("PostgreSQL %s %s: %v %s", c, action, err, LastLine(out))
	}
	return nil
}

// AsPostgres is a command run as the postgres user, from /.
func AsPostgres(name string, args ...string) *exec.Cmd {
	c := exec.Command("runuser", append([]string{"-u", "postgres", "--", name}, args...)...)
	c.Dir = "/"
	return c
}

// PSQL runs SQL as the postgres user in the database (through the local
// socket). The SQL, with any password in it, goes through stdin, never the
// command line.
func (c Cluster) PSQL(db, sql string) error {
	cmd := AsPostgres("psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-p", strconv.Itoa(c.Port), "-d", db)
	ownSession(cmd)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Query is one value (or rows, "|" between columns) from SQL run as postgres.
func (c Cluster) Query(db, sql string) (string, error) {
	cmd := AsPostgres("psql", "-X", "-tA", "-v", "ON_ERROR_STOP=1", "-p", strconv.Itoa(c.Port), "-d", db)
	ownSession(cmd)
	cmd.Stdin = strings.NewReader(sql)
	out, err := cmd.Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return "", fmt.Errorf("%v: %s", err, msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// Setting is a setting's value now (SHOW).
func (c Cluster) Setting(name string) string {
	v, _ := c.Query("postgres", "SHOW "+name)
	return v
}

// InRecovery says whether the cluster is a standby (or still recovering).
func (c Cluster) InRecovery() (bool, error) {
	v, err := c.Query("postgres", "SELECT pg_is_in_recovery()")
	return v == "t", err
}

// WaitReady waits for the cluster to answer, and with primary also for its
// recovery to end (a restore replays the archived WAL first).
func (c Cluster) WaitReady(primary bool, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	var last error
	for time.Now().Before(deadline) {
		rec, err := c.InRecovery()
		if err == nil && (!primary || !rec) {
			return nil
		}
		last = err
		if err == nil {
			last = errors.New("still recovering")
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("PostgreSQL %s is not ready after %s: %v", c, limit, last)
}

// ---------------------------------------------------------------- packages

// Patience is how long Apt waits for another program that is installing packages.
// A new server is often still busy with its own updates.
var Patience = 10 * time.Minute

// ErrBusy is an apt-get that could not begin, because that program was not done by then.
var ErrBusy = errors.New("another program is installing packages")

// Apt runs apt-get without questions; the error carries its last line. Where an
// installation was cut off, dpkg finishes that first.
func Apt(args ...string) error {
	quiet := "-qq"
	if show.On {
		quiet = "-q"
	}
	command := func(name string, args ...string) *exec.Cmd {
		c := exec.Command(name, args...)
		c.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		return c
	}
	run := func(name string, args ...string) ([]byte, error) { return show.Run(command(name, args...)) }
	all := append([]string{"-y", quiet, "-o", fmt.Sprintf("DPkg::Lock::Timeout=%.0f", Patience.Seconds()), "-o", "Dpkg::Options::=--force-confold"}, args...)
	o, err := run("apt-get", all...)
	if listsTaken(o, err) { // for these, apt has no option to wait
		show.Line("This server is updating its own list of packages. Waiting for it ...")
		for end := time.Now().Add(Patience); listsTaken(o, err) && time.Now().Before(end); {
			time.Sleep(aptPause)
			o, err = command("apt-get", all...).CombinedOutput()
		}
	}
	if err != nil && strings.Contains(string(o), "dpkg --configure -a") {
		run("dpkg", "--force-confold", "--configure", "-a")
		o, err = run("apt-get", all...)
	}
	if err != nil && strings.Contains(string(o), "Could not get lock") {
		return fmt.Errorf("apt-get %s: %w", args[0], ErrBusy)
	}
	if err != nil {
		return fmt.Errorf("apt-get %s: %v: %s", args[0], err, LastLine(o))
	}
	return nil
}

var aptPause = 3 * time.Second // a test does not wait that long

// listsTaken says whether apt-get failed because somebody else is fetching the
// lists of packages just now.
func listsTaken(out []byte, err error) bool {
	return err != nil && strings.Contains(string(out), "/lists/lock")
}

// InstallPackages installs PostgreSQL: 17 from the PostgreSQL project
// (apt.postgresql.org) for a panel, this system's packages for a node or a
// relay (or a panel where that repository cannot be reached).
func InstallPackages(role string, out io.Writer) error {
	show.Source("pglocal.go", source, "InstallPackages")
	switch {
	case Command("apt-get") != "":
		if role == "panel" {
			Apt("update") // a new server has no lists of packages yet, or old ones
			err := Apt("install", "postgresql-common", "ca-certificates", "curl")
			if err == nil {
				c := exec.Command("/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh", "-y")
				c.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
				if o, e := show.Run(c); listsTaken(o, e) {
					err = Apt("update") // all it had left to do
				} else if e != nil {
					err = fmt.Errorf("adding apt.postgresql.org: %v %s", e, LastLine(o))
				}
			}
			if err == nil {
				if err = Apt("install", "postgresql-17", "postgresql-client-17"); err == nil {
					return nil
				}
			}
			fmt.Fprintln(out, "  ! PostgreSQL 17 from apt.postgresql.org did not install (", err, "): using this system's PostgreSQL")
		}
		Apt("update")
		return Apt("install", "postgresql", "postgresql-client")
	case Command("dnf", "yum") != "":
		pm := Command("dnf", "yum")
		if o, err := show.Run(exec.Command(pm, "install", "-y", "-q", "postgresql-server", "postgresql")); err != nil {
			return fmt.Errorf("%s install postgresql-server: %v %s", filepath.Base(pm), err, LastLine(o))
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

// Tuning is the SQL that sets a fresh cluster up for its role. A node or a
// relay holds a small synced copy: a few MB of cache and few connections keep
// it light on a small VPS. A panel gets a quarter of the memory for its cache
// and room for TimescaleDB's background jobs.
func Tuning(role string) string {
	common := alterSystem("listen_addresses", "localhost", "jit", "off", "huge_pages", "off")
	if role != "panel" {
		return common + alterSystem(
			"shared_buffers", "16MB", "max_connections", "20", "work_mem", "1MB", "maintenance_work_mem", "16MB",
			"effective_cache_size", "64MB", "max_wal_size", "256MB", "min_wal_size", "32MB",
			"max_worker_processes", "4", "max_parallel_workers", "0", "max_parallel_workers_per_gather", "0",
			"max_parallel_maintenance_workers", "0", "autovacuum_max_workers", "1", "wal_buffers", "1MB")
	}
	mb := MemMB()
	clamp := func(v, lo, hi int) int { return max(lo, min(v, hi)) }
	return common + alterSystem(
		"shared_buffers", strconv.Itoa(clamp(mb/4, 128, 8192))+"MB",
		"effective_cache_size", strconv.Itoa(clamp(mb*3/4, 256, 49152))+"MB",
		"maintenance_work_mem", strconv.Itoa(clamp(mb/16, 64, 1024))+"MB",
		"work_mem", "8MB", "max_connections", "60", "max_wal_size", "2GB", "min_wal_size", "256MB",
		"checkpoint_completion_target", "0.9", "random_page_cost", "1.1", "effective_io_concurrency", "200",
		"max_worker_processes", "16", "max_parallel_workers", "4")
}

func alterSystem(kv ...string) string {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, "ALTER SYSTEM SET %s = '%s';\n", kv[i], strings.ReplaceAll(kv[i+1], "'", "''"))
	}
	return b.String()
}

// MemMB is the machine's memory in MB (1024 when unknown).
func MemMB() int {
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

// ---------------------------------------------------------------- TimescaleDB

// TimescaleAvailable says whether the cluster can load TimescaleDB.
func (c Cluster) TimescaleAvailable() bool {
	v, _ := c.Query("postgres", "SELECT count(*) FROM pg_available_extensions WHERE name = 'timescaledb'")
	return v == "1"
}

// TimescaleVersion is the version in the database ("" without it).
func (c Cluster) TimescaleVersion(db string) string {
	v, _ := c.Query(db, "SELECT extversion FROM pg_extension WHERE extname = 'timescaledb'")
	return v
}

// AddTimescale installs TimescaleDB for the cluster from Timescale's own
// repository (the full build, with compression and continuous aggregates;
// the Apache-only builds of distributions have neither), loads it at start
// (it says when a restart is needed), and turns its telemetry off. version
// asks for one release (a standby matching its primary).
func (c Cluster) AddTimescale(version string, out io.Writer) (restart bool, err error) {
	show.Source("pglocal.go", source, "AddTimescale")
	if !c.TimescaleAvailable() || version != "" {
		if err := installTimescale(c.Version, version, out); err != nil {
			return false, err
		}
	}
	workers, _ := strconv.Atoi(c.Setting("max_worker_processes"))
	sql, restart := timescaleSettings(c.Setting("shared_preload_libraries"), workers)
	if err := c.PSQL("postgres", sql); err != nil {
		return false, err
	}
	return restart, nil
}

// timescaleSettings is the SQL that loads TimescaleDB at start and sets it up,
// beside the libraries that are loaded already. PostgreSQL 16 and older keep a
// setting of a library that is not loaded yet only when the session knows its
// name: it is SET there first (once loaded, the second one cannot be).
func timescaleSettings(libs string, workers int) (sql string, restart bool) {
	own := []string{"timescaledb.telemetry_level", "off", "timescaledb.max_background_workers", "8"}
	set := own
	if !strings.Contains(libs, "timescaledb") {
		sql = strings.ReplaceAll(alterSystem(own...), "ALTER SYSTEM ", "")
		list := []string{}
		for _, l := range strings.Split(libs, ",") {
			if l = strings.TrimSpace(l); l != "" {
				list = append(list, l)
			}
		}
		set = append(set, "shared_preload_libraries", strings.Join(append(list, "timescaledb"), ","))
		restart = true
	}
	if workers < 16 {
		set = append(set, "max_worker_processes", "16")
		restart = true
	}
	return sql + alterSystem(set...), restart
}

func installTimescale(pgVer, version string, out io.Writer) error {
	if Command("apt-get") == "" {
		return errors.New("TimescaleDB is installed here on Debian and Ubuntu only")
	}
	osID, codename := osRelease()
	if osID != "debian" && osID != "ubuntu" {
		return fmt.Errorf("TimescaleDB's repository has no packages for %q", osID)
	}
	key := "/etc/apt/keyrings/timescaledb.asc"
	list := "/etc/apt/sources.list.d/timescaledb.list"
	line := fmt.Sprintf("deb [signed-by=%s] https://packagecloud.io/timescale/timescaledb/%s/ %s main\n", key, osID, codename)
	if b, _ := os.ReadFile(list); string(b) != line {
		openDir(filepath.Dir(key))
		if err := download("https://packagecloud.io/timescale/timescaledb/gpgkey", key); err != nil {
			return fmt.Errorf("TimescaleDB's signing key: %w", err)
		}
		if err := writeOpen(list, []byte(line)); err != nil {
			return err
		}
	}
	if err := Apt("update"); err != nil {
		os.Remove(list) // a repository that cannot be reached must not break later updates
		return err
	}
	pkg, loader := "timescaledb-2-postgresql-"+pgVer, "timescaledb-2-loader-postgresql-"+pgVer
	if version == "" {
		return Apt("install", pkg)
	}
	full := aptVersion(pkg, version)
	if full == "" {
		return fmt.Errorf("TimescaleDB %s is not in the repository for PostgreSQL %s", version, pgVer)
	}
	return Apt("install", "--allow-downgrades", pkg+"="+full, loader+"="+full)
}

// aptVersion is the repository's full version of a package's release.
func aptVersion(pkg, version string) string {
	out, _ := exec.Command("apt-cache", "madison", pkg).Output()
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "|")
		if len(f) >= 2 {
			if v := strings.TrimSpace(f[1]); v == version || strings.HasPrefix(v, version+"~") || strings.HasPrefix(v, version+"-") {
				return v
			}
		}
	}
	return ""
}

func osRelease() (id, codename string) {
	b, _ := os.ReadFile("/etc/os-release")
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"`)
		switch k {
		case "ID":
			id = v
		case "VERSION_CODENAME":
			codename = v
		}
	}
	return id, codename
}

func download(src, dst string) error {
	show.Get(src)
	cl := &http.Client{Timeout: time.Minute}
	resp, err := cl.Get(src)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", src, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return writeOpen(dst, b)
}

// ---------------------------------------------------------------- helpers

// LastLine is a command's output's last line.
func LastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// openDir makes a folder that all users may look into, and writeOpen writes a file that all
// may read, whatever the shell that started this process takes away from a new one (umask).
func openDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.Chmod(dir, 0o755)
}

func writeOpen(file string, b []byte) error {
	if err := os.WriteFile(file, b, 0o644); err != nil {
		return err
	}
	return os.Chmod(file, 0o644)
}

// chown makes a path the postgres user's.
func chown(path string) error {
	return exec.Command("chown", "-R", "postgres:postgres", path).Run()
}
