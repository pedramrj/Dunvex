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

// The panel restarts for what it reads only when it starts, its port and
// HTTPS, and only when that is really different. Settings › Server sends all of
// its fields at once, so the other ones must not restart it.
func TestSettingsRestart(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.Restart = func() {}
	for _, c := range []struct {
		name   string
		page   bool // with the page's other fields, as they are
		change map[string]string
		want   bool
	}{
		{"nothing changed", true, nil, false},
		{"another time zone", true, map[string]string{store.SettingDefaultTZ: "Europe/Istanbul"}, false},
		{"another language", true, map[string]string{store.SettingUserLang: "ru"}, false},
		{"HTTPS on, alone", false, map[string]string{"panel_tls": "true"}, true},
		{"HTTPS stays on", true, nil, false},
		{"HTTPS off, from the page", true, map[string]string{"panel_tls": "false"}, true},
	} {
		body := map[string]string{}
		if c.page {
			body = map[string]string{"panel_path": srv.PanelPath(), "sub_path": srv.SubPath(), "panel_tls": st.GetSetting("panel_tls", "false")}
			for _, k := range []string{store.SettingPanelLang, store.SettingUserLang, store.SettingDefaultTZ} {
				body[k] = st.GetSetting(k, "")
			}
		}
		for k, v := range c.change {
			body[k] = v
		}
		if code, out := owner.do("PUT", "/settings", body); code != 200 || out["restarting"] != c.want {
			t.Errorf("%s: %d, restarting %v, want %v", c.name, code, out["restarting"], c.want)
		}
	}
}
