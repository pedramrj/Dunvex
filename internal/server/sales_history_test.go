package server

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// The sales history pages past any number of orders, finds one by its code,
// buyer or date, sums what the filters select (not just the page on screen),
// exports every matching order with no formula a spreadsheet would run, and
// a reseller only ever sees their own; wallet lines page and export too.
func TestSalesHistory(t *testing.T) {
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
	_, p := c.do("POST", "/billing/plans", map[string]any{"name": "Silver", "price": 100000, "dataLimit": 10 << 30, "days": 30, "enabled": true})
	plan := p["id"].(float64)
	contacts := []string{"@ali", "@sara", "=HYPERLINK(\"http://x\")", "@reza", "@mina"}
	codes := map[string]string{}
	for i, who := range contacts {
		code, o := c.do("POST", "/billing/orders", map[string]any{"kind": "new", "planId": plan, "contact": who, "amount": 100000 + i})
		if code != 200 || o["status"] != "paid" {
			t.Fatalf("sale %d: %d %v", i, code, o)
		}
		codes[who] = o["code"].(string)
	}

	// pages: newest first, two at a time, until none are left
	seen := map[string]bool{}
	before := ""
	for page := 0; ; page++ {
		_, out := c.doList("GET", "/billing/orders?limit=2"+before)
		if len(out) == 0 {
			break
		}
		if page > 3 || len(out) > 2 {
			t.Fatalf("page %d has %d orders", page, len(out))
		}
		for _, o := range out {
			if seen[o["code"].(string)] {
				t.Fatalf("order %v twice", o["code"])
			}
			seen[o["code"].(string)] = true
		}
		before = fmt.Sprintf("&before=%d", int64(out[len(out)-1]["id"].(float64)))
	}
	if len(seen) != len(contacts) {
		t.Fatalf("pages showed %d of %d orders", len(seen), len(contacts))
	}

	// search by buyer, by order code; date bounds
	if _, out := c.doList("GET", "/billing/orders?q=SARA"); len(out) != 1 || out[0]["contact"] != "@sara" {
		t.Fatalf("search by buyer: %v", out)
	}
	if _, out := c.doList("GET", "/billing/orders?q="+codes["@reza"]); len(out) != 1 || out[0]["contact"] != "@reza" {
		t.Fatalf("search by code: %v", out)
	}
	if _, out := c.doList("GET", "/billing/orders?q=%25"); len(out) != 0 {
		t.Fatalf("a %% matched everything: %d", len(out))
	}
	now := time.Now().Unix()
	if _, out := c.doList("GET", fmt.Sprintf("/billing/orders?from=%d", now+3600)); len(out) != 0 {
		t.Fatalf("orders from the future: %d", len(out))
	}
	if _, out := c.doList("GET", fmt.Sprintf("/billing/orders?from=%d&to=%d", now-3600, now+3600)); len(out) != len(contacts) {
		t.Fatalf("orders of the last hour: %d", len(out))
	}

	// totals cover every matching order, not the page
	code, tot := c.do("GET", "/billing/orders/totals?status=paid", nil)
	if code != 200 || tot["count"].(float64) != 5 || tot["paid"].(float64) != 5 || tot["received"].(float64) != 500010 || tot["fromWallets"].(float64) != 0 {
		t.Fatalf("totals: %d %v", code, tot)
	}

	// the export has every matching order, and no live formula
	rows := getCSV(t, c, "/billing/orders/export?status=paid&limit=1&before=1")
	if len(rows) != 1+len(contacts) || rows[0][0] != "code" {
		t.Fatalf("export has %d rows: %v", len(rows), rows)
	}
	found := false
	for _, r := range rows[1:] {
		if strings.Trim(r[3], "0123456789.") != "" || strings.Contains(r[3], ",") || r[4] == "" { // a plain number a spreadsheet reads, and its currency
			t.Errorf("amount %q %q", r[3], r[4])
		}
		if strings.Contains(r[9], "HYPERLINK") {
			found = true
			if !strings.HasPrefix(r[9], "'=") {
				t.Errorf("a formula went out live: %q", r[9])
			}
		}
	}
	if !found {
		t.Error("the export lost an order")
	}

	// a reseller sees only their own orders and wallet
	c.do("POST", "/admins", map[string]any{"username": "rez", "password": "reseller-pass-1", "role": "reseller", "enabled": true})
	rez := newClient(t, ts.URL)
	rez.do("POST", "/login", map[string]string{"username": "rez", "password": "reseller-pass-1"})
	if _, out := rez.doList("GET", "/billing/orders"); len(out) != 0 {
		t.Fatalf("a reseller saw %d orders of others", len(out))
	}
	if code, tot := rez.do("GET", "/billing/orders/totals", nil); code != 200 || tot["count"].(float64) != 0 {
		t.Fatalf("a reseller's totals: %d %v", code, tot)
	}
	if rows := getCSV(t, rez, "/billing/orders/export"); len(rows) != 1 {
		t.Fatalf("a reseller exported %d orders of others", len(rows)-1)
	}
	a, _ := st.AdminByName("rez")
	for i := 1; i <= 3; i++ {
		if _, err := st.WalletMove(a.ID, int64(i*1000), 0, fmt.Sprintf("credit %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	_, out := rez.doList("GET", "/wallet/history?limit=2")
	if len(out) != 2 || out[0]["note"] != "credit 3" {
		t.Fatalf("wallet page: %v", out)
	}
	_, out = rez.doList("GET", fmt.Sprintf("/wallet/history?limit=2&before=%d", int64(out[1]["id"].(float64))))
	if len(out) != 1 || out[0]["note"] != "credit 1" {
		t.Fatalf("older wallet lines: %v", out)
	}
	if rows := getCSV(t, c, fmt.Sprintf("/billing/wallets/%d?format=csv", a.ID)); len(rows) != 4 || rows[1][1] != "3000" {
		t.Fatalf("wallet export: %v", rows)
	}
}

// getCSV reads a CSV answer (without its byte order mark).
func getCSV(t *testing.T, c *client, path string) [][]string {
	t.Helper()
	req, _ := http.NewRequest("GET", c.base+path, nil)
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), utf8BOM))).ReadAll()
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return rows
}
