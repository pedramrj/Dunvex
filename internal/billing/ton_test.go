package billing

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// testTON is a made-up mainnet account, from a name.
func testTON(name string) tonAddr {
	return tonAddr{wc: 0, hash: sha256.Sum256([]byte(name))}
}

func TestTONAddresses(t *testing.T) {
	m, ok := parseTON(USDTOnTON)
	if !ok { // its checksum guards the constant against a typo
		t.Fatal("the USDT master address does not read")
	}
	if m.friendly(true) != USDTOnTON {
		t.Fatalf("written back as %s", m.friendly(true))
	}
	if m.raw() != "0:b113a994b5024a16719f69139328eb759596c38a25f59028b146fecdc3621dfe" {
		t.Fatalf("raw form %s", m.raw())
	}
	for _, s := range []string{m.raw(), strings.ToUpper(m.raw()), m.friendly(false), " " + USDTOnTON + " "} {
		if a, ok := parseTON(s); !ok || a != m {
			t.Errorf("%q is not the same account", s)
		}
	}
	if !strings.HasPrefix(m.friendly(false), "UQ") || !strings.HasPrefix(m.friendly(true), "EQ") {
		t.Error("the friendly forms' prefixes")
	}
	b, _ := base64.URLEncoding.DecodeString(m.friendly(true))
	b[0] = 0x91 // the same account on testnet
	binary.BigEndian.PutUint16(b[34:], crc16(b[:34]))
	testnet := base64.URLEncoding.EncodeToString(b)
	broken := USDTOnTON[:40] + "AAAAAAAA"
	for _, s := range []string{"", "TV6MuMXfmLbBqPZvBHdwFsDnQeVfnmiuSi", broken, testnet, "0:1234", "x:" + strings.Repeat("00", 32)} {
		if ValidTONAddress(s) {
			t.Errorf("%q passed as a TON address", s)
		}
	}
}

// The bag of cells a get-method takes and gives back: one cell with an
// address in it, as the TON specification lays it out.
func TestAddressBoC(t *testing.T) {
	zero := tonAddr{}
	want := "b5ee9c72" + "01010101002400" + "0043" + "80" + strings.Repeat("00", 32) + "10"
	if got := hex.EncodeToString(addressBoC(zero)); got != want {
		t.Fatalf("bag of cells\n got %s\nwant %s", got, want)
	}
	if base64.StdEncoding.EncodeToString(addressBoC(zero))[:18] != "te6ccgEBAQEAJAAAQ4" {
		t.Error("not the usual start of such a bag")
	}
	a := testTON("someone")
	if got, ok := bocAddress(addressBoC(a)); !ok || got != a {
		t.Fatal("an address does not come back out of its bag")
	}
	// toncenter answers with a checksum after the cells, and its flag set
	withCRC := append(addressBoC(a), 1, 2, 3, 4)
	withCRC[4] |= 0x40
	if got, ok := bocAddress(withCRC); !ok || got != a {
		t.Fatal("a bag with a checksum")
	}
	for _, bad := range [][]byte{nil, []byte("te6cc"), addressBoC(a)[:20]} {
		if _, ok := bocAddress(bad); ok {
			t.Errorf("% x read as an address", bad)
		}
	}
}

// fakeToncenter answers like toncenter's index for one wallet: its
// transactions, the jetton transfers to it, and get_wallet_address on the
// USDT master (the real wallet of an owner is a hash of the owner).
type fakeToncenter struct {
	mu        sync.Mutex
	txs       []map[string]any
	transfers []map[string]any
	queries   []string
}

func realWallet(owner tonAddr) tonAddr { return tonAddr{hash: sha256.Sum256(owner.hash[:])} }

func (f *fakeToncenter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, r.Method+" "+r.URL.String())
	switch r.URL.Path {
	case "/api/v3/transactions":
		json.NewEncoder(w).Encode(map[string]any{"transactions": f.txs, "address_book": map[string]any{}})
	case "/api/v3/jetton/transfers":
		json.NewEncoder(w).Encode(map[string]any{"jetton_transfers": f.transfers, "address_book": map[string]any{}, "metadata": map[string]any{}})
	case "/api/v2/runGetMethod":
		var req struct {
			Address string     `json:"address"`
			Method  string     `json:"method"`
			Stack   [][]string `json:"stack"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Address != USDTOnTON || req.Method != "get_wallet_address" || len(req.Stack) != 1 || req.Stack[0][0] != "tvm.Slice" {
			w.WriteHeader(400)
			return
		}
		boc, _ := base64.StdEncoding.DecodeString(req.Stack[0][1])
		owner, ok := bocAddress(boc)
		if !ok {
			w.WriteHeader(400)
			return
		}
		out := append(addressBoC(realWallet(owner)), 0, 0, 0, 0)
		out[4] |= 0x40
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"@type": "smc.runResult", "gas_used": 4000, "exit_code": 0,
			"stack": []any{[]any{"cell", map[string]any{"bytes": base64.StdEncoding.EncodeToString(out)}}}}})
	default:
		w.WriteHeader(404)
	}
}

func TestTONPayments(t *testing.T) {
	s, st := setup(t)
	me := testTON("the shop")
	set := LoadSettings(st)
	set.TON, set.TONUSDT, set.TONAddress, set.TONRate, set.USDTRate = true, true, me.friendly(false), 250000, 100000
	if err := SaveSettings(st, set); err != nil {
		t.Fatal(err)
	}
	set = LoadSettings(st)
	if !set.HasFor(store.PayTON, set.CurrencyCode) || !set.HasFor(store.PayUSDTTON, set.CurrencyCode) || !set.HasFor(store.PayUSDTTON, "USD") || set.HasFor(store.PayTON, "USD") {
		t.Fatalf("methods: %v, in dollars %v", set.MethodsFor(""), set.MethodsFor("USD"))
	}
	bad := set
	bad.TONAddress = "TV6MuMXfmLbBqPZvBHdwFsDnQeVfnmiuSi"
	if SaveSettings(st, bad) == nil {
		t.Fatal("a TRON address was taken for TON")
	}
	p := plan(t, st, 500000, 10*GB, 30, true)
	coin, _ := s.Create(Request{Kind: store.OrderNew, PlanID: p.ID, Method: store.PayTON})
	usdt, _ := s.Create(Request{Kind: store.OrderNew, PlanID: p.ID, Method: store.PayUSDTTON})
	if coin == nil || usdt == nil || coin.CryptoAmount != "2.001" || usdt.CryptoAmount != "5.001" {
		t.Fatalf("amounts: %+v %+v", coin, usdt)
	}
	if l := TONPayLink(set.TONAddress, store.PayTON, coin.CryptoAmount, coin.Code); l != "ton://transfer/"+set.TONAddress+"?amount=2001000000&text="+coin.Code {
		t.Errorf("Toncoin link %s", l)
	}
	if l := TONPayLink(set.TONAddress, store.PayUSDTTON, usdt.CryptoAmount, usdt.Code); l != "ton://transfer/"+set.TONAddress+"?amount=5001000&jetton="+USDTOnTON+"&text="+usdt.Code {
		t.Errorf("USDT link %s", l)
	}

	now := time.Now().Unix()
	upper := func(a tonAddr) string { return strings.ToUpper(a.raw()) } // the index writes raw addresses in capitals
	tx := func(hash, to, value string, bounce bool) map[string]any {
		d := map[string]any{"type": "ord", "aborted": bounce, "credit_ph": map[string]any{"credit": value}}
		if bounce {
			d["bounce"] = map[string]any{"type": "ok"}
		}
		return map[string]any{"account": upper(me), "hash": hash, "lt": "4700000000001", "now": now + 10, "description": d,
			"in_msg": map[string]any{"source": upper(testTON("buyer")), "destination": to, "value": value, "bounced": false,
				"message_content": map[string]any{"decoded": map[string]any{"type": "text_comment", "comment": coin.Code}}}}
	}
	transfer := func(hash string, from, wallet tonAddr, amount string) map[string]any {
		return map[string]any{"query_id": "0", "source": upper(from), "destination": upper(me), "amount": amount, "source_wallet": upper(wallet),
			"jetton_master": upper(mustTON(t, USDTOnTON)), "transaction_hash": hash, "transaction_lt": "4700000000002", "transaction_now": now + 20,
			"transaction_aborted": false, "forward_ton_amount": "1"}
	}
	thief, buyer := testTON("thief"), testTON("buyer")
	fake := &fakeToncenter{
		txs: []map[string]any{
			tx("bounced=", upper(me), "2001000000", true),                         // went back
			tx("elsewhere=", upper(testTON("someone else")), "2001000000", false), // not to the shop
			tx("paid=", upper(me), "2001000000", false),                           // the payment
		},
		transfers: []map[string]any{
			transfer("fake=", thief, testTON("a token that calls itself USDT"), "5001000"), // not Tether's wallet
			transfer("usdt=", buyer, realWallet(buyer), "5001000"),
		},
	}
	tc := httptest.NewServer(fake)
	defer tc.Close()
	s.TONBase = tc.URL
	if err := s.CheckTON(context.Background()); err != nil {
		t.Fatal(err)
	}
	coin, _ = st.OrderByID(coin.ID)
	usdt, _ = st.OrderByID(usdt.ID)
	if coin.Status != store.OrderPaid || coin.PayRef != "paid=" || usdt.Status != store.OrderPaid || usdt.PayRef != "usdt=" {
		t.Fatalf("Toncoin %s %s, USDT %s %s; queries %v", coin.Status, coin.PayRef, usdt.Status, usdt.PayRef, fake.queries)
	}
	q := strings.Join(fake.queries, "\n")
	for _, want := range []string{"/api/v3/transactions?account=" + me.raw(), "direction=in", "jetton_master=" + mustTON(t, USDTOnTON).raw(), "POST /api/v2/runGetMethod"} {
		if !strings.Contains(strings.ReplaceAll(q, "%3A", ":"), want) {
			t.Errorf("no %q in\n%s", want, q)
		}
	}

	// the same transfers never pay a second order with the same amounts
	again, _ := s.Create(Request{Kind: store.OrderNew, PlanID: p.ID, Method: store.PayTON})
	st.DB.Exec(`UPDATE orders SET crypto_amount='2.001' WHERE id=?`, again.ID)
	s.CheckTON(context.Background())
	if again, _ = st.OrderByID(again.ID); again.Status != store.OrderPending {
		t.Fatal("one transfer paid two orders")
	}
	// a transfer made long before the order does not pay it
	st.DB.Exec(`UPDATE orders SET created_at=? WHERE id=?`, now+3600, again.ID)
	fake.mu.Lock()
	fake.txs = append(fake.txs, tx("old=", upper(me), "2001000000", false))
	fake.mu.Unlock()
	s.CheckTON(context.Background())
	if again, _ = st.OrderByID(again.ID); again.Status != store.OrderPending {
		t.Fatal("an older transfer paid a newer order")
	}
	// nothing open, nothing asked
	before := len(fake.queries)
	st.DB.Exec(`UPDATE orders SET status='cancelled' WHERE id=?`, again.ID)
	s.CheckTON(context.Background())
	if len(fake.queries) != before {
		t.Error("toncenter was asked with no order open")
	}
	if Crypto(store.PayCard) || !Crypto(store.PayTON) || !Crypto(store.PayUSDTTON) || !Crypto(store.PayUSDT) {
		t.Error("Crypto")
	}
}

func mustTON(t *testing.T, s string) tonAddr {
	t.Helper()
	a, ok := parseTON(s)
	if !ok {
		t.Fatalf("%s is not an address", s)
	}
	return a
}
