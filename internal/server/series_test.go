package server

import (
	"fmt"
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

// GET /analytics/series and /analytics/top answer as docs/ANALYTICS.md says,
// a reseller sees their own users only, and the retention is the owner's.
func TestSeriesAPI(t *testing.T) {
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
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	owner.do("POST", "/admins", map[string]any{"username": "rs", "password": "reseller-1", "role": "reseller", "maxUsers": 5, "maxData": 50 << 30})
	rsAdmin, _ := st.AdminByName("rs")
	rs := newClient(t, ts.URL)
	if code, _ := rs.do("POST", "/login", map[string]string{"username": "rs", "password": "reseller-1"}); code != 200 {
		t.Fatal("reseller login")
	}
	a := &store.User{Name: "a", UUID: "1", SubToken: "ta"}
	b := &store.User{Name: "b", UUID: "2", SubToken: "tb", OwnerID: rsAdmin.ID}
	st.CreateUser(a)
	st.CreateUser(b)
	m := time.Now().Add(-time.Minute)
	st.AddTraffic(m, map[int64]store.Traffic{a.ID: {Up: 10, Down: 100}, b.ID: {Up: 1, Down: 2}}, nil)
	st.FlushSeries(true)

	code, out := owner.do("GET", "/analytics/series?metric=traffic&bucket=minute", nil)
	pts, _ := out["points"].([]any)
	if code != 200 || len(pts) != 1 || out["bucket"] != "minute" {
		t.Fatalf("series: %d %v", code, out)
	}
	if p := pts[0].(map[string]any); p["up"] != float64(11) || p["down"] != float64(102) || p["total"] != float64(113) {
		t.Fatalf("point: %v", p)
	}
	if code, out := rs.do("GET", "/analytics/series?bucket=minute", nil); code != 200 || out["points"].([]any)[0].(map[string]any)["up"] != float64(1) {
		t.Fatalf("reseller series: %d %v", code, out)
	}
	if code, _ := rs.do("GET", "/analytics/series?by=inbound&id=1", nil); code != 400 {
		t.Fatalf("reseller by inbound: %d", code)
	}
	if code, _ := owner.do("GET", "/analytics/series?by=user", nil); code != 400 {
		t.Fatalf("no id: %d", code)
	}
	code, out = owner.do("GET", fmt.Sprintf("/analytics/top?by=user&from=%d", time.Now().Add(-time.Hour).Unix()), nil)
	rows, _ := out["rows"].([]any)
	if code != 200 || len(rows) != 2 || rows[0].(map[string]any)["label"] != "a" {
		t.Fatalf("top: %d %v", code, out)
	}
	if code, out := owner.do("GET", "/analytics/retention", nil); code != 200 || out["minutes"] != float64(7) {
		t.Fatalf("retention: %d %v", code, out)
	}
	if code, out := owner.do("PUT", "/analytics/retention", map[string]int{"minutes": 3, "hours": 30, "days": 365}); code != 200 || out["hours"] != float64(30) {
		t.Fatalf("set retention: %d %v", code, out)
	}
	if code, _ := rs.do("PUT", "/analytics/retention", map[string]int{"minutes": 3, "hours": 30, "days": 365}); code != 403 {
		t.Fatalf("a reseller set the retention: %d", code)
	}
}
