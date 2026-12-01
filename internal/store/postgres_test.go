package store

import (
	"strings"
	"testing"
)

func TestRebind(t *testing.T) {
	for in, want := range map[string]string{
		`SELECT a FROM t WHERE x=? AND y=?`:                      `SELECT a FROM t WHERE x=$1 AND y=$2`,
		`SELECT '?', "a?b", ? -- what?` + "\n" + `, ?`:           `SELECT '?', "a?b", $1 -- what?` + "\n" + `, $2`,
		`SELECT 'it''s ?', ? /* ? */, ?`:                         `SELECT 'it''s ?', $1 /* ? */, $2`,
		`LOWER(t.name) LIKE ? ESCAPE '\' OR x LIKE ? ESCAPE '\'`: `LOWER(t.name) LIKE $1 ESCAPE '\' OR x LIKE $2 ESCAPE '\'`,
		`(?::bigint, ?::bigint)`:                                 `($1::bigint, $2::bigint)`,
		`SELECT 1`:                                               `SELECT 1`,
	} {
		if got := rebind(in); got != want {
			t.Errorf("rebind(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestSchemaFacts(t *testing.T) {
	serial := serialTables()
	for _, tb := range []string{"users", "admins", "inbounds", "nodes", "orders", "events", "support_messages", "passkeys", "api_keys"} {
		if !serial[tb] {
			t.Errorf("%s should have a serial id", tb)
		}
	}
	for _, tb := range []string{"settings", "usage", "trials", "isp_orgs", "sessions"} {
		if serial[tb] {
			t.Errorf("%s has no serial id", tb)
		}
	}
	if got := columnType("INTEGER NOT NULL DEFAULT 0"); got != "BIGINT NOT NULL DEFAULT 0" {
		t.Error(got)
	}
	if got := columnType("TEXT NOT NULL DEFAULT 'INTEGER'"); got != "TEXT NOT NULL DEFAULT 'INTEGER'" {
		t.Error(got)
	}
	all := strings.Join(schema(), "\n")
	if strings.Contains(all, "AUTOINCREMENT") || strings.Contains(all, " INTEGER") {
		t.Error("SQLite types left in the schema")
	}
	if len(Tables()) < 15 || Tables()[0] != "settings" {
		t.Errorf("tables: %v", Tables())
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"postgres://dunvex:secret@127.0.0.1:5432/dunvex":   "postgres://dunvex:xxxxx@127.0.0.1:5432/dunvex",
		"postgresql://u:p%40ss@db/x?sslmode=require":       "postgresql://u:xxxxx@db/x?sslmode=require",
		"postgres://u@h/d?password=secret&sslmode=disable": "postgres://u@h/d?password=xxxxx&sslmode=disable",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
	if !IsPostgresTarget(" PostgreSQL://u@h/d") || IsPostgresTarget("/usr/local/dunvex/data.db") {
		t.Error("IsPostgresTarget")
	}
	if _, err := Open("/usr/local/dunvex/data.db"); err == nil || !strings.Contains(err.Error(), "postgres://") {
		t.Errorf("a file path: %v", err)
	}
	if _, err := Open("postgres://u:secret@127.0.0.1:1/d?connect_timeout=1"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("no server: %v", err)
	}
}
