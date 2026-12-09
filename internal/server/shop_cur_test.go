package server

import (
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// A shop that sells in more than one currency shows a switch between them on
// its plans, and each shows the plans' prices in it; a shop with one shows none.
func TestShopCurrencySwitch(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	shop := ts.URL + "/sub/shop/"
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	settings := func(currencies ...string) {
		t.Helper()
		if code, out := owner.do("PUT", "/billing/settings", map[string]any{"shop": true, "card": true,
			"cards":        []map[string]string{{"number": "6037-9900-1111-2222", "holder": "Pedram", "bank": "Melli"}},
			"currencyCode": "IRT", "currencies": currencies, "orderHours": 24}); code != 200 {
			t.Fatalf("settings: %d %v", code, out)
		}
	}
	settings("IRT")
	plan := map[string]any{"name": "Monthly 50 GB", "price": 150000, "dataLimit": 50 << 30, "days": 30, "enabled": true}
	code, out := owner.do("POST", "/billing/plans", plan)
	if code != 200 {
		t.Fatalf("plan: %d %v", code, out)
	}
	if _, _, page := shopGet(t, shop+"?lang=en"); !strings.Contains(page, "150,000") || strings.Contains(page, `class="curs"`) {
		t.Fatal("a shop with one currency shows a switch, or not its price")
	}
	settings("IRT", "USD")
	plan["prices"] = map[string]int64{"USD": 450}
	if code, out := owner.do("PUT", "/billing/plans/"+itoa(int64(out["id"].(float64))), plan); code != 200 {
		t.Fatalf("the plan in dollars: %d %v", code, out)
	}
	_, _, page := shopGet(t, shop+"?lang=en")
	if !strings.Contains(page, `class="curs"`) || !strings.Contains(page, `aria-current="true">Toman</a>`) || !strings.Contains(page, `>USD</a>`) || !strings.Contains(page, "150,000") {
		i := strings.Index(page, "<h1>")
		t.Fatalf("the switch: %.900s", page[max(i, 0):])
	}
	_, _, page = shopGet(t, shop+"?lang=en&cur=USD")
	if !strings.Contains(page, `aria-current="true">USD</a>`) || !strings.Contains(page, ">4.50<") || strings.Contains(page, "150,000") {
		i := strings.Index(page, "<h1>")
		t.Fatalf("the shop in dollars: %.900s", page[max(i, 0):])
	}
	// in Persian the switch keeps its words, and the dollar price its Latin sign
	if _, _, page = shopGet(t, shop+"?lang=fa&cur=USD"); !strings.Contains(page, "واحد پول") || !strings.Contains(page, `>تومان</a>`) {
		t.Fatal("the Persian switch")
	}

	// USDT on TON, paid in dollars: its own amount, the address and a link
	// that fills the transfer in a TON wallet
	const tonAddr = "UQCZZcZoXzNTcvwf_iyrQkg5e1pegA5FYmruyC7NAkZ2bT-w" // a made-up account
	if code, out := owner.do("PUT", "/billing/settings", map[string]any{"shop": true, "currencyCode": "IRT", "currencies": []string{"IRT", "USD"},
		"tonUsdt": true, "tonAddress": tonAddr, "usdtRate": 100000, "orderHours": 24}); code != 200 {
		t.Fatalf("TON settings: %d %v", code, out)
	}
	code, loc := shopPost(t, shop+"order", url.Values{"plan": {itoa(int64(out["id"].(float64)))}, "method": {"usdt_ton"}, "cur": {"USD"}, "lang": {"en"}})
	if code != 303 || !strings.HasPrefix(loc, "/sub/shop/o/") {
		t.Fatalf("TON order: %d %s", code, loc)
	}
	_, _, page = shopGet(t, ts.URL+loc+"?lang=en")
	if !strings.Contains(page, "USDT on TON") || !strings.Contains(page, `value="4.501"`) || !strings.Contains(page, tonAddr) ||
		!strings.Contains(page, `href="ton://transfer/`+tonAddr+`?amount=4501000&amp;jetton=`) || !strings.Contains(page, "Open in a wallet") {
		i := strings.Index(page, "<h1>")
		t.Fatalf("the TON order page: %.2500s", page[max(i, 0):])
	}
}
