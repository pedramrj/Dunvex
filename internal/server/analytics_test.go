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

// The Analytics answers read the counters the server keeps: traffic by hour,
// operator stats by day, orders and events; a drill-down narrows them to one
// operator; a sale recorded by hand is paid and applied at once.
func TestAnalyticsAndRecordedSales(t *testing.T) {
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

	c := newClient(t, ts.URL)
	if code, _ := c.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatalf("login: %d", code)
	}
	in := &store.Inbound{Preset: "vless-reality-vision", Port: 2443, Enabled: true, Params: map[string]any{}, CreatedAt: time.Now().Unix()}
	if err := st.CreateInbound(in); err != nil {
		t.Fatal(err)
	}
	u := &store.User{Name: "sara", UUID: "u", Password: "p", SubToken: "tok-sara", Enabled: true, ResetPeriod: "none", InboundIDs: []int64{}, CreatedAt: time.Now().Unix()}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for h := 0; h < 30; h++ {
		st.AddTraffic(now.Add(-time.Duration(h)*time.Hour), map[int64]store.Traffic{u.ID: {Up: 1 << 20, Down: 9 << 20}}, nil)
	}
	day := now.Unix() / 86400
	st.SetISPOrg(44244, "MTN Irancell", "IR")
	st.AddISPUsage([]store.ISPRow{
		{Day: day, ASN: 44244, CC: "IR", Inbound: in.ID, Who: "u:sara", Bytes: 7 << 30},
		{Day: day - 1, ASN: 58224, CC: "IR", Inbound: in.ID, Who: "u:sara", Bytes: 2 << 30},
	})
	st.Log("auth", `failed sign-in for "root" from 203.0.113.7 (wrong password)`)

	code, a := c.do("GET", "/analytics?range=7d&tz=210", nil)
	if code != 200 {
		t.Fatalf("analytics: %d %v", code, a)
	}
	tr := a["traffic"].(map[string]any)
	total := tr["total"].(map[string]any)
	if total["down"].(float64) != float64(30*(9<<20)) || total["up"].(float64) != float64(30<<20) {
		t.Fatalf("traffic total = %v", total)
	}
	if n := len(tr["series"].([]any)); n < 7*24 {
		t.Fatalf("hourly series has holes: %d buckets", n)
	}
	ops := a["operators"].([]any)
	if len(ops) != 2 || ops[0].(map[string]any)["asn"].(float64) != 44244 {
		t.Fatalf("operators = %v", ops)
	}
	protos := a["protocols"].([]any)
	if len(protos) != 1 || protos[0].(map[string]any)["bytes"].(float64) != float64(9<<30) {
		t.Fatalf("protocols = %v", protos)
	}
	if n := a["security"].(map[string]any)["failedCount"].(float64); n != 1 {
		t.Fatalf("failed sign-ins = %v", n)
	}

	code, d := c.do("GET", "/analytics/drill?dim=operator&key=44244&range=7d", nil)
	if code != 200 || d["title"] != "MTN Irancell" {
		t.Fatalf("drill: %d %v", code, d)
	}
	if days := d["days"].([]any); len(days) != 1 {
		t.Fatalf("drill days = %v", days)
	}
	if code, _ := c.do("GET", "/analytics/drill?dim=nope&key=1", nil); code != 400 {
		t.Fatalf("unknown dimension: %d", code)
	}
	if code, _ := c.do("GET", "/analytics/live", nil); code != 200 {
		t.Fatalf("live: %d", code)
	}

	// a sale taken outside the panel
	code, p := c.do("POST", "/billing/plans", map[string]any{"name": "Silver", "price": 250000, "dataLimit": 60 << 30, "days": 30, "enabled": true})
	if code != 200 {
		t.Fatalf("plan: %d %v", code, p)
	}
	plan := p["id"].(float64)
	code, o := c.do("POST", "/billing/orders", map[string]any{"kind": "new", "planId": plan, "contact": "@walkin"})
	if code != 200 || o["status"] != "paid" || o["method"] != "manual" || o["userId"].(float64) == 0 {
		t.Fatalf("new sale: %d %v", code, o)
	}
	before, _ := st.UserByID(u.ID)
	code, o = c.do("POST", "/billing/orders", map[string]any{"kind": "renew", "planId": plan, "userId": u.ID, "amount": 99000})
	if code != 200 || o["amount"].(float64) != 99000 {
		t.Fatalf("renewal: %d %v", code, o)
	}
	after, _ := st.UserByID(u.ID)
	if after.ExpireAt <= before.ExpireAt && after.DataLimit == before.DataLimit {
		t.Fatalf("renewal not applied: %+v", after)
	}
	if code, _ := c.do("POST", "/billing/orders", map[string]any{"kind": "renew", "planId": plan, "userId": 99999}); code != 400 {
		t.Fatalf("renewal of nobody: %d", code)
	}
	code, a = c.do("GET", "/analytics?range=24h", nil)
	if s := a["sales"].(map[string]any); code != 200 || s["count"].(float64) != 2 || s["total"].(float64) != 349000 {
		t.Fatalf("sales = %v", s)
	}
}
