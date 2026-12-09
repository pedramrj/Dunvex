package server

import (
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Support and Finance reach only their part of the panel; a sensitive
// action wants the password typed again once the confirmation of the
// sign-in has aged, and the wrong password does not count.
func TestScopedRolesAndStepUp(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	for _, x := range []struct{ name, role string }{{"helpdesk", store.RoleSupport}, {"accounts", store.RoleFinance}} {
		if code, out := owner.do("POST", "/admins", map[string]any{"username": x.name, "password": "team-pass-123", "role": x.role, "enabled": true}); code != 200 {
			t.Fatalf("make %s: %d %v", x.role, code, out)
		}
	}
	owner.do("POST", "/users", map[string]any{"name": "sara"})

	login := func(name string) *client {
		c := newClient(t, ts.URL)
		if code, _ := c.do("POST", "/login", map[string]string{"username": name, "password": "team-pass-123"}); code != 200 {
			t.Fatalf("login %s: %d", name, code)
		}
		return c
	}
	sup, fin := login("helpdesk"), login("accounts")
	check := func(who string, c *client, method, path string, body any, want int) {
		t.Helper()
		if code, out := c.do(method, path, body); code != want {
			t.Errorf("%s %s %s: %d, want %d (%v)", who, method, path, code, want, out)
		}
	}
	// both: their account, reading users; never settings, protocols or making users
	for _, x := range []struct {
		n string
		c *client
	}{{"support", sup}, {"finance", fin}} {
		check(x.n, x.c, "GET", "/me", nil, 200)
		check(x.n, x.c, "GET", "/users", nil, 200)
		check(x.n, x.c, "POST", "/users", map[string]any{"name": "nope"}, 403)
		check(x.n, x.c, "GET", "/settings", nil, 403)
		check(x.n, x.c, "GET", "/inbounds", nil, 403)
		check(x.n, x.c, "GET", "/overview", nil, 403)
		check(x.n, x.c, "GET", "/admins", nil, 403)
	}
	check("support", sup, "GET", "/support", nil, 200)
	check("support", sup, "GET", "/billing/orders", nil, 403)
	check("finance", fin, "GET", "/billing/orders", nil, 200)
	check("finance", fin, "GET", "/billing", nil, 200)
	check("finance", fin, "GET", "/support", nil, 403)
	check("finance", fin, "POST", "/billing/plans", map[string]any{"name": "x", "price": 1}, 403)

	// the sign-in confirms for ten minutes; after that a sensitive action asks again
	check("owner", owner, "POST", "/account/keys", map[string]any{"name": "fresh"}, 200)
	srv.steps.mu.Lock()
	for k := range srv.steps.at {
		srv.steps.at[k] = time.Now().Add(-stepUpFor - time.Minute)
	}
	srv.steps.mu.Unlock()
	if code, out := owner.do("POST", "/account/keys", map[string]any{"name": "stale"}); code != 403 || out["code"] != "step_up" {
		t.Fatalf("a stale confirmation: %d %v", code, out)
	}
	if code, out := owner.do("POST", "/account/step-up", map[string]string{"password": "wrong-pass-1"}); code != 401 || out["code"] != "step_up_wrong" {
		t.Fatalf("the wrong password: %d %v", code, out)
	}
	check("owner", owner, "POST", "/account/keys", map[string]any{"name": "still stale"}, 403)
	check("owner", owner, "POST", "/account/step-up", map[string]string{"password": "owner-pass-1"}, 200)
	check("owner", owner, "POST", "/account/keys", map[string]any{"name": "confirmed"}, 200)
	// deleting several users at once is sensitive too; one is not
	owner.do("POST", "/users", map[string]any{"name": "omid"})
	_, list := owner.doList("GET", "/users")
	var ids []any
	for _, u := range list {
		ids = append(ids, u["id"])
	}
	srv.steps.mu.Lock()
	for k := range srv.steps.at {
		srv.steps.at[k] = time.Now().Add(-stepUpFor - time.Minute)
	}
	srv.steps.mu.Unlock()
	if code, out := owner.do("POST", "/users/bulk", map[string]any{"ids": ids, "action": "delete"}); code != 403 || out["code"] != "step_up" {
		t.Fatalf("bulk delete without confirming: %d %v", code, out)
	}
	if code, out := owner.do("POST", "/users/bulk", map[string]any{"ids": ids, "action": "disable"}); code != 200 {
		t.Fatalf("bulk disable: %d %v", code, out)
	}
}
