package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func safetyServer(t *testing.T) (*Server, *store.Store, *client, string) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	return srv, st, owner, ts.URL
}

// Every restore replaces the admins and keys too: no API key, full or
// read-only, may start one; a signed-in owner may.
func TestRestoreNeedsASignedInPerson(t *testing.T) {
	_, _, owner, base := safetyServer(t)
	_, out := owner.do("POST", "/account/keys", map[string]any{"name": "automation"})
	full := out["token"].(string)
	_, out = owner.do("POST", "/account/keys", map[string]any{"name": "dashboard", "readOnly": true})
	ro := out["token"].(string)
	for _, path := range []string{"/restore", "/backups/nothing.db.gz/restore", "/backups/pitr/restore"} {
		for name, tok := range map[string]string{"full key": full, "read-only key": ro} {
			req, _ := http.NewRequest("POST", base+"/dunvex/api"+path, strings.NewReader(`{"to":1}`))
			req.Header.Set("Authorization", "Bearer "+tok)
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 403 {
				t.Errorf("%s with a %s: %d, want 403", path, name, res.StatusCode)
			}
		}
	}
	// the signed-in owner passes the check (and meets the handler's own answer)
	if code, _ := owner.do("POST", "/backups/nothing.db.gz/restore", map[string]any{}); code != 404 {
		t.Errorf("owner session: %d, want 404 (no such backup)", code)
	}
}

// A settings request with one bad value changes nothing, and paths that would
// clash leave the current ones as they are.
func TestSettingsAllOrNothing(t *testing.T) {
	_, st, owner, _ := safetyServer(t)
	st.SetSetting("sub_title", "Before")
	before := st.GetSetting("sub_path", "/sub/")
	code, _ := owner.do("PUT", "/settings", map[string]string{"sub_title": "After", "ip_pause_minutes": "not a number"})
	if code != 400 || st.GetSetting("sub_title", "") != "Before" {
		t.Errorf("a rejected request saved part of it: %d %q", code, st.GetSetting("sub_title", ""))
	}
	panel := st.GetSetting("panel_path", "/dunvex/")
	code, _ = owner.do("PUT", "/settings", map[string]string{"sub_path": panel, "sub_title": "After"})
	if code != 400 || st.GetSetting("sub_path", "/sub/") != before || st.GetSetting("sub_title", "") != "Before" {
		t.Errorf("clashing paths changed something: %d %q", code, st.GetSetting("sub_path", ""))
	}
	if code, _ := owner.do("PUT", "/settings", map[string]string{"sub_title": "After"}); code != 200 || st.GetSetting("sub_title", "") != "After" {
		t.Errorf("a good request: %d %q", code, st.GetSetting("sub_title", ""))
	}
}
