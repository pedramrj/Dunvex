package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/util"
)

// v1.42 to v1.45 gave nodes point-in-time recovery, and nobody clears its archive away
// there: a node takes it off when it starts. A server that has been a panel keeps its own.
func TestANodeGivesItsArchiveBack(t *testing.T) {
	m := newMomentServer(t)
	m.tool("psql", `cat >>$S/sql`)
	m.archived("0000000100000000/000000010000000000000001-0a.zst", 60, "x")
	for _, f := range []string{"backup/dunvex/backup.info", "archive/another/x", "backup/another/x"} {
		os.MkdirAll(filepath.Dir(filepath.Join(m.dir, "repo", f)), 0o755)
		m.put("repo/"+f, "x")
	}
	c, ok := pglocal.ForDSN(m.st.DSN())
	if !ok || !c.PITREnabled() {
		t.Fatal("the stand-in has no point-in-time recovery to take off")
	}
	noMoments(m.st)
	if !c.PITREnabled() || !m.is("repo/archive/dunvex") || !m.is("repo/backup/dunvex") || m.read("sql") != "" {
		t.Fatal("a server that has been a panel lost its archive")
	}
	boss, err := m.st.FirstAdmin()
	if err == nil {
		err = m.st.DeleteAdmin(boss.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	noMoments(m.st)
	sql := m.read("sql")
	for _, want := range []string{"archive_command = '/bin/true'", "archive_mode = 'off'", "RESET archive_timeout", "pg_reload_conf"} {
		if !strings.Contains(sql, want) {
			t.Errorf("PostgreSQL is not told %q:\n%s", want, sql)
		}
	}
	if c.PITREnabled() || m.is("repo/archive/dunvex") || m.is("repo/backup/dunvex") {
		t.Error("the archive is still there")
	}
	if !m.is("repo/archive/another/x") || !m.is("repo/backup/another/x") {
		t.Error("somebody else's archive is gone")
	}
	m.put("sql", "")
	if noMoments(m.st); m.read("sql") != "" {
		t.Error("the next start does it again")
	}
}

// Where pgBackRest itself is gone from a node, each segment of the WAL waits for it for ever.
func TestANodeWithoutPgBackRestArchivesNothing(t *testing.T) {
	m := newMomentServer(t)
	m.tool("psql", `cat >>$S/sql`)
	os.Remove(filepath.Join(m.dir, "bin/pgbackrest"))
	if pglocal.Command("pgbackrest") != "" {
		t.Skip("pgBackRest is installed here")
	}
	boss, err := m.st.FirstAdmin()
	if err == nil {
		err = m.st.DeleteAdmin(boss.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	noMoments(m.st)
	if sql := m.read("sql"); !strings.Contains(sql, "archive_mode = 'off'") || m.is("pgbackrest.conf") {
		t.Errorf("PostgreSQL is told: %q", sql)
	}
}

// The owner turns it off, or takes Dunvex off the server: nobody clears the archive away then,
// so nothing goes there any more. What it has stays.
func TestPointInTimeRecoveryIsTurnedOff(t *testing.T) {
	m := newMomentServer(t)
	m.tool("psql", `cat >>$S/sql`)
	m.archived("0000000100000000/000000010000000000000001-0a.zst", 60, "x")
	off := func(string) bool { return false }
	none := func(string) string { return "" }
	if err := pitrCmd(m.home, []string{"disable"}, off, none); err != nil {
		t.Fatal(err)
	}
	if sql := m.read("sql"); !strings.Contains(sql, "archive_command = '/bin/true'") || !strings.Contains(sql, "archive_mode = 'off'") {
		t.Errorf("PostgreSQL is told: %q", sql)
	}
	if m.is("pgbackrest.conf") || !m.is("repo/archive/dunvex") {
		t.Errorf("the config is there: %v, the archive: %v", m.is("pgbackrest.conf"), m.is("repo/archive/dunvex"))
	}
	m.put("sql", "")
	if err := pitrCmd(m.home, []string{"disable"}, off, none); err != nil || m.read("sql") != "" {
		t.Errorf("a second time: %v, %q", err, m.read("sql"))
	}
	// what the owner has changed in the config is not lost, and he hears where it is
	m.put("pgbackrest.conf", "[global]\nrepo1-type=s3\nrepo1-cipher-pass=KEY\n\n[dunvex]\npg1-path=/data\n")
	text := printed(t, func() {
		if err := pitrCmd(m.home, []string{"disable"}, off, none); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(m.read("pgbackrest.conf.off"), "KEY") || !strings.Contains(text, m.dir+"/pgbackrest.conf.off") || strings.Contains(text, "stay in "+pglocal.RepoDir) {
		t.Errorf("with a config of the owner's it says\n%s", text)
	}
}

// PostgreSQL is down, and may be so since the archive failed and the disk got full: the last
// moment that a restore reaches is where the archive ends then, and not now.
func TestTheArchiveOfAPostgreSQLThatIsDown(t *testing.T) {
	m := newMomentServer(t)
	m.archived("0000000100000000/000000010000000000000005-0a.zst", 3600, "x")
	m.archived("0000000100000000/000000010000000000000006-0a.zst", 1800, "x")
	reaches := func() string {
		text := printed(t, func() { pitrCmd(m.home, nil, func(string) bool { return false }, func(string) string { return "" }) })
		_, to, _ := strings.Cut(text, " to ")
		to, _, _ = strings.Cut(to, "\n")
		if down := strings.Contains(text, "PostgreSQL does not answer"); down != (m.read("down") != "") {
			t.Errorf("it says\n%s", text)
		}
		return to
	}
	if to := reaches(); to != "now" {
		t.Errorf("as long as it runs, a restore reaches any moment to %q", to)
	}
	m.put("down", "1")
	os.Remove(filepath.Join(m.dir, "online"))
	if at, err := time.ParseInLocation("2006-01-02 15:04:05", reaches(), time.Local); err != nil || time.Since(at).Round(time.Minute) != 30*time.Minute {
		t.Errorf("down: to %v, %v", at, err)
	}
}

// A restore to a moment needs the archive: where that does not work, the panel is not stopped
// for it.
func TestNoMomentRestoreWithoutAnArchiveThatWorks(t *testing.T) {
	m := newMomentServer(t)
	for says, want := range map[string]string{
		"/bin/true # Dunvex: paused": "is paused",
		"pgbackrest --config=" + m.dir + "/pgbackrest.conf --stanza=dunvex archive-push %p": "does not work",
	} {
		m.tool("psql", `case "$(cat)" in *postmaster_start_time*) echo 'f|1000|0|`+says+`' ;; *archive_command*) echo '`+says+`' ;; esac`)
		os.MkdirAll(filepath.Join(m.dir, "data/pg_wal/archive_status"), 0o755)
		at := time.Now().Add(-time.Hour)
		for _, f := range []string{"data/pg_wal/000000010000000000000006", "data/pg_wal/archive_status/000000010000000000000006.ready"} {
			m.put(f, "")
			os.Chtimes(filepath.Join(m.dir, f), at, at)
		}
		err := pitrRestore(m.home, strconv.FormatInt(m.to, 10), true)
		if err == nil || !strings.Contains(err.Error(), want) || m.did() != "" || pglocal.ReadPending(m.home) != nil {
			t.Errorf("%s: %v", says, err)
		}
	}
}

// printed is what f prints.
func printed(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = w
	all := make(chan string)
	go func() { b, _ := io.ReadAll(r); all <- string(b) }()
	f()
	os.Stdout = was
	w.Close()
	return <-all
}

// That the archive has stopped is said, also where pgBackRest itself says nothing any more: all
// of the WAL waits for it then too.
func TestTheCommandsSayThatTheArchiveStopped(t *testing.T) {
	ours := func(m *momentServer) string {
		return "pgbackrest --config=" + m.dir + "/pgbackrest.conf --stanza=dunvex archive-push %p"
	}
	for _, c := range []struct {
		name, command, on, want string
		gone                    bool // pgBackRest was removed
	}{
		{"it fails", "", "on", "does not work", false},
		{"it fails, for want of pgBackRest", "", "off", "does not work", true},
		{"it is paused", "/bin/true # Dunvex: paused", "on", "is paused", false},
		{"it is off", "(disabled)", "on", "does not archive", false},
		{"it is the owner's own", "wal-g wal-push %p", "on", "in a way of its own", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMomentServer(t)
			if c.command == "" {
				c.command = ours(m)
			}
			m.tool("psql", `case "$(cat)" in *postmaster_start_time*) echo 'f|1000|0|`+c.command+`' ;; *archive_mode*) [ '`+c.command+`' = '(disabled)' ] && echo off || echo on ;; *'SHOW archive_command'*) echo '`+c.command+`' ;; esac`)
			m.tool("pgbackrest", `echo "ERROR: [041]: unable to open file"; exit 41`)
			if c.gone {
				os.Remove(filepath.Join(m.dir, "bin/pgbackrest"))
				if pglocal.Command("pgbackrest") != "" {
					t.Skip("pgBackRest is installed here")
				}
			}
			os.MkdirAll(filepath.Join(m.dir, "data/pg_wal/archive_status"), 0o755)
			at := time.Now().Add(-time.Hour)
			for _, f := range []string{"data/pg_wal/000000010000000000000006", "data/pg_wal/archive_status/000000010000000000000006.ready"} {
				m.put(f, "")
				os.Chtimes(filepath.Join(m.dir, f), at, at)
			}
			none := func(string) string { return "" }
			text := printed(t, func() { pitrCmd(m.home, nil, func(string) bool { return false }, none) })
			if !strings.Contains(text, c.want) {
				t.Errorf("dunvex db pitr says\n%s", text)
			}
			text = printed(t, func() { dbStatus(m.home) })
			if !strings.Contains(text, c.want) || !strings.Contains(text, "Point-in-time recovery: "+c.on+" (") {
				t.Errorf("dunvex db says\n%s", text)
			}
		})
	}
}

// PostgreSQL goes down when its disk is full, and says so in its log only.
func TestAFullDiskIsNamed(t *testing.T) {
	m := newMomentServer(t)
	os.MkdirAll(filepath.Join(m.dir, "data/pg_wal"), 0o755)
	down := errors.New("connection refused")
	if err := noRoom(m.st.DSN(), down); err != down {
		t.Errorf("with room: %v", err)
	}
	defer func(least int64) { pglocal.LeastRoom = least }(pglocal.LeastRoom)
	pglocal.LeastRoom = 1 << 60
	if err := noRoom(m.st.DSN(), down); !errors.Is(err, down) || !strings.Contains(err.Error(), "is full") {
		t.Errorf("without: %v", err)
	}
	if err := noRoom("postgres://dunvex:x@203.0.113.9:5432/dunvex", down); err != down {
		t.Errorf("a database elsewhere: %v", err)
	}
	if noRoom(m.st.DSN(), nil) != nil {
		t.Error("nothing was wrong")
	}
}

// The panel and its VPN are down while an older panel gets what is new: it does not wait
// long for an apt that is at work, and what was not possible then is done at the next start.
func TestTheUpgradeDoesNotWaitLongForApt(t *testing.T) {
	m := newMomentServer(t)
	was := pglocal.Patience
	t.Cleanup(func() { pglocal.Patience = was })
	os.Remove(extrasMark(m.home))
	os.Remove(filepath.Join(m.dir, "pgbackrest.conf"))
	m.tool("psql", `case "$(cat)" in *to_regclass*) echo t ;; esac`) // the analytics series are there
	m.tool("apt-get", `echo "$*" >>$S/apt
echo 'E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 412 (unattended-upgr)'
exit 100`)
	os.Remove(filepath.Join(m.dir, "bin/pgbackrest"))
	if pglocal.Command("pgbackrest") != "" {
		t.Skip("pgBackRest is installed here")
	}
	upgradeLocal(m.home, m.st.DSN(), io.Discard)
	if apt := m.read("apt"); !strings.Contains(apt, "DPkg::Lock::Timeout=20 ") || strings.Contains(apt, "\n") {
		t.Errorf("apt-get was asked:\n%s", apt)
	}
	if util.FileExists(extrasMark(m.home)) {
		t.Error("the next start would not try again")
	}
	// something else is wrong: that would be the same at every start
	m.tool("apt-get", `echo 'E: Unable to locate package pgbackrest'; exit 100`)
	upgradeLocal(m.home, m.st.DSN(), io.Discard)
	if !util.FileExists(extrasMark(m.home)) {
		t.Error("every start would try again")
	}
}

// tool puts another stand-in in the place of one of the server's commands.
func (m *momentServer) tool(name, body string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.dir, "bin", name), []byte("#!/bin/sh\nS="+m.dir+"\n"+body+"\n"), 0o755); err != nil {
		m.t.Fatal(err)
	}
}
