package pglocal

import (
	"strings"
	"testing"
	"time"
)

func TestParseTarget(t *testing.T) {
	want := time.Date(2026, 12, 2, 14, 30, 0, 0, time.Local)
	for _, s := range []string{"2026-12-02 14:30", "2026-12-02T14:30", " 2026-12-02 14:30:00 ", want.Format(time.RFC3339), "1796221800"} {
		got, err := ParseTarget(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if s == "1796221800" {
			if got.Unix() != 1796221800 {
				t.Fatalf("%q: %v", s, got)
			}
			continue
		}
		if !got.Equal(want) {
			t.Fatalf("%q: %v, not %v", s, got, want)
		}
	}
	for _, bad := range []string{"", "yesterday", "14:30", "12345"} {
		if _, err := ParseTarget(bad); err == nil {
			t.Errorf("%q was read as a moment", bad)
		}
	}
}

func TestJoin(t *testing.T) {
	j := Join{Host: "203.0.113.7", Port: 5432, Password: "abcDEF123", PG: "17", Timescale: "2.17.2"}
	s := j.String()
	if !strings.HasPrefix(s, "dunvex-standby://dunvex_replica:abcDEF123@203.0.113.7:5432/") {
		t.Fatal(s)
	}
	back, err := ParseJoin(" " + s + "\n")
	if err != nil || back != j {
		t.Fatalf("%+v %v", back, err)
	}
	v6 := Join{Host: "2001:db8::1", Port: 5433, Password: "p", PG: "17"}
	if back, err := ParseJoin(v6.String()); err != nil || back != v6 {
		t.Fatalf("IPv6: %+v %v", back, err)
	}
	for _, bad := range []string{"postgres://u:p@h:5432/x", "dunvex-standby://h:5432/?pg=17", "dunvex-standby://dunvex_replica:p@h/?pg=17", "dunvex-standby://dunvex_replica:p@h:5432/"} {
		if _, err := ParseJoin(bad); err == nil {
			t.Errorf("%q was read as a join address", bad)
		}
	}
}

func TestPITRConf(t *testing.T) {
	main := Cluster{Version: "17", Name: "main", Port: 5432, Data: "/var/lib/postgresql/17/main"}
	other := Cluster{Version: "17", Name: "standby", Port: 5433, Data: "/var/lib/postgresql/17/standby"}
	if ConfPath(main) == ConfPath(other) || RepoPath(main) == RepoPath(other) {
		t.Fatal("two clusters share pgBackRest's config or repository")
	}
	c := other.conf()
	for _, want := range []string{"repo1-path=/var/lib/pgbackrest-standby", "[dunvex]", "pg1-path=/var/lib/postgresql/17/standby", "pg1-port=5433",
		"lock-path=/tmp/pgbackrest-standby", "log-path=/var/log/pgbackrest-standby", "repo1-retention-full=2"} {
		if !strings.Contains(c, want) {
			t.Errorf("the config lacks %q:\n%s", want, c)
		}
	}
	if a := main.archiveCommand(); a != "pgbackrest --config=/etc/pgbackrest/pgbackrest.conf --stanza=dunvex archive-push %p" {
		t.Fatal(a)
	}
}

func TestTuning(t *testing.T) {
	panel, node := Tuning("panel"), Tuning("node")
	if !strings.Contains(panel, "max_worker_processes = '16'") || !strings.Contains(node, "shared_buffers = '16MB'") {
		t.Fatalf("panel:\n%s\nnode:\n%s", panel, node)
	}
	if strings.Count(alterSystem("a", "it's"), "''") != 1 {
		t.Fatal("a quote in a value is not escaped")
	}
}

// PostgreSQL 16 and older take a setting of a library that is not loaded only
// after the session has SET it; once it is loaded, some cannot be SET.
func TestTimescaleSettings(t *testing.T) {
	const own = "ALTER SYSTEM SET timescaledb.telemetry_level = 'off';\nALTER SYSTEM SET timescaledb.max_background_workers = '8';\n"
	const first = "SET timescaledb.telemetry_level = 'off';\nSET timescaledb.max_background_workers = '8';\n"
	for _, c := range []struct {
		libs    string
		workers int
		want    string
		restart bool
	}{
		{"", 8, first + own + "ALTER SYSTEM SET shared_preload_libraries = 'timescaledb';\nALTER SYSTEM SET max_worker_processes = '16';\n", true},
		{"pg_stat_statements, auto_explain", 16, first + own + "ALTER SYSTEM SET shared_preload_libraries = 'pg_stat_statements,auto_explain,timescaledb';\n", true},
		{"timescaledb", 16, own, false},
		{"timescaledb,pg_cron", 8, own + "ALTER SYSTEM SET max_worker_processes = '16';\n", true},
	} {
		if got, restart := timescaleSettings(c.libs, c.workers); got != c.want || restart != c.restart {
			t.Errorf("with %q and %d workers:\n%s(restart %v), want\n%s(%v)", c.libs, c.workers, got, restart, c.want, c.restart)
		}
	}
}
