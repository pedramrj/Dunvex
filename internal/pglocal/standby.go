package pglocal

// A standby: a second server that streams every change from the panel's
// PostgreSQL and can take its place (dunvex db standby-setup on the primary,
// dunvex db standby on the new server, dunvex db promote there to switch).

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

const (
	replicaRole = "dunvex_replica"
	replicaSlot = "dunvex_standby"
)

// Join is what the standby needs to copy and follow the primary.
type Join struct {
	Host, Password string
	Port           int
	PG             string // the primary's major version
	Timescale      string // its TimescaleDB version ("" without it)
}

// String is the join address printed on the primary.
func (j Join) String() string {
	q := url.Values{"pg": {j.PG}}
	if j.Timescale != "" {
		q.Set("timescaledb", j.Timescale)
	}
	u := url.URL{Scheme: "dunvex-standby", User: url.UserPassword(replicaRole, j.Password),
		Host: net.JoinHostPort(j.Host, strconv.Itoa(j.Port)), Path: "/", RawQuery: q.Encode()}
	return u.String()
}

// ParseJoin reads a join address.
func ParseJoin(s string) (Join, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "dunvex-standby" || u.User == nil {
		return Join{}, errors.New("a join address starts with dunvex-standby:// (dunvex db standby-setup prints it on the primary)")
	}
	pass, _ := u.User.Password()
	port, _ := strconv.Atoi(u.Port())
	j := Join{Host: u.Hostname(), Port: port, Password: pass, PG: u.Query().Get("pg"), Timescale: u.Query().Get("timescaledb")}
	if j.Host == "" || j.Port == 0 || j.Password == "" || j.PG == "" {
		return Join{}, errors.New("the join address is not complete: copy it again from the primary")
	}
	return j, nil
}

// slotKeeps is how much WAL a primary keeps for a standby that is away: 8 GB, and at most
// half the room there is, so that one that is gone for good does not fill the disk.
func slotKeeps(free int64, known bool) string {
	keep := int64(8 << 30)
	if known {
		keep = min(keep, max(free/2, 64<<20))
	}
	return fmt.Sprintf("%dMB", keep>>20)
}

// StandbySetup prepares the primary for a standby at the address given: a
// replication user with a new password, pg_hba.conf letting that address
// replicate, PostgreSQL listening on the network (a restart when it was not),
// and at the end, when all of that is right, a replication slot: from then on the
// WAL that the standby still needs is kept (see slotKeeps). host is the address
// the standby reaches this server at.
func (c *Cluster) StandbySetup(standbyIP, host, db string, out io.Writer) (Join, error) {
	ip := net.ParseIP(standbyIP)
	if ip == nil {
		return Join{}, fmt.Errorf("the standby's address is an IP address, not %q", standbyIP)
	}
	if err := c.Ensure(); err != nil {
		return Join{}, err
	}
	if rec, _ := c.InRecovery(); rec {
		return Join{}, errors.New("this server is a standby itself")
	}
	if c.Setting("max_slot_wal_keep_size") == "" {
		return Join{}, errors.New("a standby needs PostgreSQL 13 or newer: before that nothing limits the WAL that is kept for one")
	}
	// replication carries every row and password hash: only over TLS (hostssl), never plain
	if c.Setting("ssl") != "on" {
		return Join{}, errors.New("PostgreSQL's TLS (ssl) is off here; the standby replicates only over TLS: turn ssl on (Ubuntu and Debian make a certificate with the ssl-cert package) and run this again")
	}
	hba := c.Setting("hba_file")
	b, err := os.ReadFile(hba)
	if err != nil {
		return Join{}, fmt.Errorf("pg_hba.conf: %w", err)
	}
	pass := util.RandomString(32)
	free, known := freeRoom(filepath.Join(c.Data, "pg_wal"))
	sql := fmt.Sprintf(`DO $$BEGIN
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = '%[1]s') THEN
    ALTER ROLE %[1]s WITH REPLICATION LOGIN PASSWORD '%[2]s';
  ELSE
    CREATE ROLE %[1]s WITH REPLICATION LOGIN PASSWORD '%[2]s';
  END IF;
END$$;
ALTER SYSTEM SET max_slot_wal_keep_size = '%[3]s';
ALTER SYSTEM SET hot_standby = 'on';
`, replicaRole, pass, slotKeeps(free, known))
	if err := c.PSQL("postgres", sql); err != nil {
		return Join{}, errors.New(strings.ReplaceAll(err.Error(), pass, "xxxxx"))
	}
	bits, method := "/32", "scram-sha-256"
	if ip.To4() == nil {
		bits = "/128"
	}
	if c.Setting("password_encryption") != "scram-sha-256" {
		method = "md5"
	}
	line := fmt.Sprintf("hostssl replication %s %s%s %s", replicaRole, ip, bits, method)
	if !strings.Contains(string(b), line) {
		add := "\n# Dunvex: the standby (dunvex db standby-setup)\n" + line + "\n"
		if err := os.WriteFile(hba, append(b, add...), 0o640); err != nil {
			return Join{}, err
		}
	}
	listen := c.Setting("listen_addresses")
	restart := listen != "*" && !strings.Contains(listen, host)
	if restart {
		if err := c.PSQL("postgres", "ALTER SYSTEM SET listen_addresses = '*';\n"); err != nil {
			return Join{}, err
		}
		fmt.Fprintf(out, "  PostgreSQL %s restarts to listen on the network (pg_hba.conf lets only %s replicate; close port %d to everyone else in the firewall)\n", c, ip, c.Port)
		if err := c.Ctl("restart"); err != nil {
			return Join{}, err
		}
	} else if err := c.PSQL("postgres", "SELECT pg_reload_conf();\n"); err != nil {
		return Join{}, err
	}
	if err := c.WaitReady(false, time.Minute); err != nil {
		return Join{}, err
	}
	if err := c.PSQL("postgres", fmt.Sprintf("SELECT pg_create_physical_replication_slot('%[1]s', true) WHERE NOT EXISTS (SELECT FROM pg_replication_slots WHERE slot_name = '%[1]s');\n", replicaSlot)); err != nil {
		return Join{}, err
	}
	return Join{Host: host, Port: c.Port, Password: pass, PG: c.Version, Timescale: c.TimescaleVersion(db)}, nil
}

// StandbyJoin makes the cluster a standby of the primary in the join
// address: the same PostgreSQL and TimescaleDB, the primary's files copied
// (the cluster's own folder is kept beside it as <data>.before-standby-<time>),
// and then it follows every change. It does not take writes until promoted.
func (c *Cluster) StandbyJoin(j Join, out io.Writer) error {
	if c.Version != j.PG {
		return fmt.Errorf("the primary runs PostgreSQL %s and this cluster %s: they must match", j.PG, c.Version)
	}
	if err := c.Ensure(); err != nil {
		return err
	}
	if j.Timescale != "" {
		have := ""
		if b, err := os.ReadFile(filepath.Join(c.sharedir(), "extension", "timescaledb.control")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "default_version"); ok {
					have = strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "=")), "'")
				}
			}
		}
		if have != j.Timescale {
			fmt.Fprintf(out, "• Installing TimescaleDB %s (the primary's) ...\n", j.Timescale)
			if err := installTimescale(c.Version, j.Timescale, out); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(out, "• Installing pgBackRest (for when this server is promoted) ...")
	if err := AddPgBackRest(); err != nil {
		return err
	}
	if err := c.WritePITRConf(); err != nil {
		return err
	}
	fmt.Fprintf(out, "• Stopping PostgreSQL %s ...\n", c)
	if err := c.Ctl("stop"); err != nil {
		return err
	}
	c.Online = false
	keep := c.Data + ".before-standby-" + time.Now().Format("20060102-150405")
	if exists(c.Data) {
		if err := os.Rename(c.Data, keep); err != nil {
			return err
		}
		fmt.Fprintf(out, "  this cluster's files are kept in %s\n", keep)
	}
	if err := os.MkdirAll(c.Data, 0o700); err != nil {
		return err
	}
	chown(c.Data)
	fmt.Fprintf(out, "• Copying the primary (%s:%d) ...\n", j.Host, j.Port)
	bb := filepath.Join("/usr/lib/postgresql", c.Version, "bin", "pg_basebackup")
	if !exists(bb) {
		bb = "pg_basebackup"
	}
	cmd := AsPostgres(bb, "-h", j.Host, "-p", strconv.Itoa(j.Port), "-U", replicaRole, "-D", c.Data,
		"-X", "stream", "-S", replicaSlot, "-c", "fast", "--no-password")
	cmd.Env = append(os.Environ(), "PGPASSWORD="+j.Password, "PGSSLMODE=require", "PGCONNECT_TIMEOUT=15")
	if o, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(c.Data)
		if exists(keep) {
			os.Rename(keep, c.Data)
			c.Ctl("start")
		}
		return fmt.Errorf("copying the primary: %v: %s", err, LastLine(o))
	}
	conninfo := fmt.Sprintf("host=%s port=%d user=%s password=%s application_name=%s sslmode=require", j.Host, j.Port, replicaRole, j.Password, replicaSlot)
	auto := filepath.Join(c.Data, "postgresql.auto.conf")
	f, err := os.OpenFile(auto, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	// its own archive_command (the primary's came with the copy): once promoted it
	// archives into this server's repository, never the primary's
	fmt.Fprintf(f, "\n# Dunvex: a standby of %s:%d\nprimary_conninfo = '%s'\nprimary_slot_name = '%s'\narchive_command = '%s'\n",
		j.Host, j.Port, conninfo, replicaSlot, c.archiveCommand())
	f.Close()
	if err := os.WriteFile(filepath.Join(c.Data, "standby.signal"), nil, 0o600); err != nil {
		return err
	}
	chown(c.Data)
	fmt.Fprintf(out, "• Starting PostgreSQL %s as a standby ...\n", c)
	if err := c.Ctl("start"); err != nil {
		return err
	}
	c.Online = true
	if err := c.WaitReady(false, 2*time.Minute); err != nil {
		return err
	}
	for i := 0; i < 30; i++ {
		if v, _ := c.Query("postgres", "SELECT status FROM pg_stat_wal_receiver"); v == "streaming" {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New("the standby started but does not stream from the primary yet: see its log (pg_lsclusters)")
}

func (c Cluster) sharedir() string {
	if p := filepath.Join("/usr/share/postgresql", c.Version); exists(p) {
		return p
	}
	return "/usr/share/pgsql"
}

// Promote makes the standby the primary: it stops following, takes writes,
// archives its WAL with pgBackRest (a new stanza and a full backup), and no
// longer needs the old primary. The old primary must not come back as a
// primary too: stop it, or make it a standby of this one.
func (c *Cluster) Promote(out io.Writer) error {
	if err := c.Ensure(); err != nil {
		return err
	}
	rec, err := c.InRecovery()
	if err != nil {
		return err
	}
	if !rec {
		return errors.New("this server is already a primary")
	}
	fmt.Fprintf(out, "• Promoting PostgreSQL %s ...\n", c)
	if err := c.Ctl("promote"); err != nil {
		return err
	}
	if err := c.WaitReady(true, 2*time.Minute); err != nil {
		return err
	}
	if err := c.PSQL("postgres", "ALTER SYSTEM RESET primary_conninfo;\nALTER SYSTEM RESET primary_slot_name;\nSELECT pg_reload_conf();\n"); err != nil {
		return err
	}
	fmt.Fprintln(out, "• Point-in-time recovery for this server (pgBackRest) ...")
	c.letGo() // archive_command is there since StandbyJoin, but not the archive
	if err := c.EnablePITR(out); err != nil {
		fmt.Fprintln(out, "  ! not set up:", err, "— run: dunvex db pitr enable")
	}
	return nil
}

// Replication is the replication state in a few lines: on a primary its
// standbys and slots, on a standby how far behind it is.
func (c Cluster) Replication() (string, error) {
	rec, err := c.InRecovery()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if rec {
		recv, _ := c.Query("postgres", "SELECT status || ' from ' || sender_host || ':' || sender_port FROM pg_stat_wal_receiver")
		lag, _ := c.Query("postgres", "SELECT coalesce(round(extract(epoch FROM now() - pg_last_xact_replay_timestamp()))::text, '?')")
		if recv == "" {
			recv = "not connected to the primary"
		}
		fmt.Fprintf(&b, "a standby: %s; the last change replayed %s s ago (it grows while the primary is idle)\n", recv, lag)
		return b.String(), nil
	}
	b.WriteString("a primary\n")
	rows, _ := c.Query("postgres", "SELECT application_name || ' ' || coalesce(host(client_addr), 'local') || ' ' || state || ', ' || "+
		"pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn)) || ' behind' FROM pg_stat_replication")
	if rows == "" {
		b.WriteString("  no standby is connected\n")
	}
	for _, r := range strings.Split(rows, "\n") {
		if r != "" {
			fmt.Fprintf(&b, "  standby %s\n", r)
		}
	}
	slots, _ := c.Query("postgres", "SELECT slot_name || CASE WHEN active THEN ' in use' ELSE ' idle' END || ', keeps ' || "+
		"pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(), restart_lsn)) || ' of WAL' FROM pg_replication_slots")
	for _, r := range strings.Split(slots, "\n") {
		if r != "" {
			fmt.Fprintf(&b, "  slot %s\n", r)
		}
	}
	return b.String(), nil
}

// DropStandby undoes StandbySetup when the standby is gone for good: the
// replication slot (the primary stops keeping WAL for it), the user, the
// pg_hba.conf lines, and listening on the network (a restart).
func (c Cluster) DropStandby(out io.Writer) error {
	if err := c.PSQL("postgres", fmt.Sprintf("SELECT pg_drop_replication_slot('%[1]s') FROM pg_replication_slots WHERE slot_name = '%[1]s';\n"+
		"DROP ROLE IF EXISTS %[2]s;\n", replicaSlot, replicaRole)); err != nil {
		return err
	}
	if hba := c.Setting("hba_file"); hba != "" {
		if b, err := os.ReadFile(hba); err == nil {
			var keep []string
			for _, line := range strings.Split(string(b), "\n") {
				if line != "# Dunvex: the standby (dunvex db standby-setup)" && !strings.HasPrefix(line, "host replication "+replicaRole+" ") && !strings.HasPrefix(line, "hostssl replication "+replicaRole+" ") {
					keep = append(keep, line)
				}
			}
			os.WriteFile(hba, []byte(strings.TrimRight(strings.Join(keep, "\n"), "\n")+"\n"), 0o640)
		}
	}
	if c.Setting("listen_addresses") == "localhost" {
		return c.PSQL("postgres", "SELECT pg_reload_conf();\n")
	}
	fmt.Fprintf(out, "  PostgreSQL %s restarts to listen on this server only again\n", c)
	if err := c.PSQL("postgres", "ALTER SYSTEM SET listen_addresses = 'localhost';\n"); err != nil {
		return err
	}
	if err := c.Ctl("restart"); err != nil {
		return err
	}
	return c.WaitReady(false, time.Minute)
}

// HostAddress is this server's first public-looking IPv4 address (else any
// non-loopback one), the default address a standby reaches it at.
func HostAddress() string {
	addrs, _ := net.InterfaceAddrs()
	fallback := ""
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.IsLoopback() || n.IP.To4() == nil {
			continue
		}
		if !n.IP.IsPrivate() {
			return n.IP.String()
		}
		if fallback == "" {
			fallback = n.IP.String()
		}
	}
	return fallback
}
