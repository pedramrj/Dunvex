package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
