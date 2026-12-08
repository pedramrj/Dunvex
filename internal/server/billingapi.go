package server

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/store"
)

// The panel's side of the shop: plans, orders, payment settings and the
// resellers' wallets.

type orderAPIView struct {
	*store.Order
	UserName  string `json:"userName"`
	AdminName string `json:"adminName"`
	Page      string `json:"page"` // the buyer's order page
}

func (s *Server) orderView(r *http.Request, o *store.Order) orderAPIView {
	v := orderAPIView{Order: o, Page: s.ShopURL(r) + "o/" + o.Token}
	if o.UserID != 0 {
		if u, err := s.St.UserByID(o.UserID); err == nil {
			v.UserName = u.Name
		}
	}
	if o.AdminID != 0 {
		if a, err := s.St.AdminByID(o.AdminID); err == nil {
			v.AdminName = a.Username
		}
	}
	return v
}

// billingSummary: settings, the shop's address and sales.
func (s *Server) billingSummary(w http.ResponseWriter, r *http.Request) {
	set := billing.LoadSettings(s.St)
	if adminOf(r).Role != store.RoleOwner {
		set.ZarinpalMerchant, set.TronAPIKey = "", "" // only the owner sees the keys
	} else if set.TronAPIKey != "" {
		set.TronAPIKey = "••••••••" + set.TronAPIKey[max(0, len(set.TronAPIKey)-4):]
	}
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	todayN, todaySum, review := s.St.OrderStats(day, set.CurrencyCode)
	monthN, monthSum, _ := s.St.OrderStats(now.Unix()-30*86400, set.CurrencyCode)
	writeJSON(w, 200, map[string]any{
		"settings": set, "shopUrl": s.ShopURL(r), "methods": set.Methods(),
		"stats": map[string]any{"todayCount": todayN, "todayTotal": todaySum, "monthCount": monthN, "monthTotal": monthSum, "review": review},
	})
}

func (s *Server) putBillingSettings(w http.ResponseWriter, r *http.Request) {
	var in billing.Settings
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	old := billing.LoadSettings(s.St)
	if strings.HasPrefix(in.TronAPIKey, "••") {
		in.TronAPIKey = old.TronAPIKey // shown masked, sent back unchanged
	}
	if err := billing.SaveSettings(s.St, in); err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.St.Log("billing", "%s changed the shop settings", adminOf(r).Username)
	if s.Bot != nil {
		s.Bot.Reload()
	}
	s.billingSummary(w, r)
}

// ---------------------------------------------------------------- plans

type planAPIView struct {
	*store.Plan
	ResellerPrice int64 `json:"resellerPrice"`
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	set := billing.LoadSettings(s.St)
	plans, err := s.St.Plans(a.Role == store.RoleReseller)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []planAPIView{}
	for _, p := range plans {
		out = append(out, planAPIView{p, set.ResellerPrice(p)})
	}
	writeJSON(w, 200, out)
}

func (s *Server) savePlan(w http.ResponseWriter, r *http.Request) {
	var in store.Plan
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 60:
		fail(w, 400, "give the plan a name (up to 60 characters)")
		return
	case in.Price <= 0 || in.Price > 10_000_000_000:
		fail(w, 400, "the price must be above zero")
		return
	case in.DataLimit < 0 || in.Days < 0 || in.Days > 3650 || in.IPLimit < 0 || in.IPLimit > 100:
		fail(w, 400, "check the data, days and devices")
		return
	}
	// prices in the shop's other currencies: only ones it sells in
	set := billing.LoadSettings(s.St)
	prices := map[string]int64{}
	for code, v := range in.Prices {
		code = strings.ToUpper(strings.TrimSpace(code))
		if v == 0 || code == set.CurrencyCode {
			continue
		}
		if !slices.Contains(set.Currencies, code) {
			fail(w, 400, "the shop does not sell in "+code+": turn it on in the shop settings first")
			return
		}
		if v < 0 || v > 10_000_000_000 {
			fail(w, 400, "the price must be above zero")
			return
		}
		prices[code] = v
	}
	in.Prices = prices
	billing.PinBase(s.St) // the prices are in it from now on
	if id := r.PathValue("id"); id != "" {
		in.ID, _ = strconv.ParseInt(id, 10, 64)
		if _, err := s.St.PlanByID(in.ID); err != nil {
			fail(w, 404, "plan not found")
			return
		}
	} else {
		in.ID = 0
	}
	if err := s.St.SavePlan(&in); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, in)
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	s.St.DeletePlan(pathID(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- orders

// orderFilter reads the sales filters from the address; a reseller only
// ever sees their own top-ups and what their wallet bought.
func orderFilter(r *http.Request) store.OrderFilter {
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	f := store.OrderFilter{Status: q.Get("status"), Kind: q.Get("kind"), Method: q.Get("method"), Query: q.Get("q"),
		From: num("from"), To: num("to"), Before: num("before"), Limit: int(num("limit"))}
	if a := adminOf(r); a.Role == store.RoleReseller {
		f.AdminID = a.ID
	}
	return f
}

// listOrders lists orders a page at a time (?before= the last id seen).
func (s *Server) listOrders(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.Orders(orderFilter(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	out := []orderAPIView{}
	for _, o := range list {
		out = append(out, s.orderView(r, o))
	}
	writeJSON(w, 200, out)
}

// orderTotals sums every order the filters select, not only the page shown.
func (s *Server) orderTotals(w http.ResponseWriter, r *http.Request) {
	t, err := s.St.OrderTotals(orderFilter(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	// Received is the shop's own currency (orders from before currencies
	// included); the other currencies stay apart, never added together
	base := billing.LoadSettings(s.St).CurrencyCode
	t.Received, t.FromWallets = 0, 0
	others := []store.CurrencyTotal{}
	for _, c := range t.ByCurrency {
		if c.Currency == "" || c.Currency == base {
			t.Received += c.Received
			t.FromWallets += c.FromWallets
		} else if c.Paid > 0 {
			others = append(others, c)
		}
	}
	t.ByCurrency = others
	writeJSON(w, 200, t)
}

// exportOrders writes every order the filters select as a CSV file (the
// panel's other button saves just the page on screen).
func (s *Server) exportOrders(w http.ResponseWriter, r *http.Request) {
	f := orderFilter(r)
	f.Before, f.Limit = 0, 0
	users, err := s.St.UserNames()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	admins := map[int64]string{}
	if list, err := s.St.Admins(); err == nil {
		for _, a := range list {
			admins[a.ID] = a.Username
		}
	}
	set := billing.LoadSettings(s.St)
	curName := func(code string) string { // the code, or the label of a currency the owner added
		if c := set.Cur(code); c.Custom {
			return c.Symbol
		}
		return set.Cur(code).Code
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dunvex-sales-`+time.Now().Format("2006-01-02")+`.csv"`)
	w.Write([]byte(utf8BOM)) // Excel reads the file as UTF-8 (Persian names)
	cw := csv.NewWriter(w)
	cw.Write([]string{"code", "kind", "plan", "amount", "currency", "method", "status", "user", "reseller", "contact",
		"created (UTC)", "paid (UTC)", "delivered (UTC)", "payment reference", "note"})
	when := func(t int64) string {
		if t == 0 {
			return ""
		}
		return time.Unix(t, 0).UTC().Format("2006-01-02 15:04:05")
	}
	err = s.St.EachOrder(f, func(o *store.Order) error {
		return cw.Write([]string{csvCell(o.Code), o.Kind, csvCell(o.PlanName), billing.PlainAmount(o.Amount, set.Cur(o.Currency)), csvCell(curName(o.Currency)),
			o.Method, o.Status, csvCell(users[o.UserID]), csvCell(admins[o.AdminID]), csvCell(o.Contact),
			when(o.CreatedAt), when(o.PaidAt), when(o.DoneAt), csvCell(o.PayRef), csvCell(o.Note)})
	})
	if err != nil {
		cw.Write([]string{"# the export stopped early: " + err.Error()})
	}
	cw.Flush()
}

func (s *Server) orderFor(w http.ResponseWriter, r *http.Request) *store.Order {
	o, err := s.St.OrderByID(pathID(r))
	if err != nil {
		fail(w, 404, "order not found")
		return nil
	}
	return o
}

func (s *Server) approveOrder(w http.ResponseWriter, r *http.Request) {
	o := s.orderFor(w, r)
	if o == nil {
		return
	}
	if o.Method == store.PayWallet {
		fail(w, 400, "wallet orders are paid already")
		return
	}
	if err := s.bill().Pay(o, "", adminOf(r).Username); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.orderView(r, o))
}

func (s *Server) rejectOrder(w http.ResponseWriter, r *http.Request) {
	o := s.orderFor(w, r)
	if o == nil {
		return
	}
	var in struct{ Reason string }
	readJSON(r, &in)
	if err := s.bill().Reject(o, in.Reason, adminOf(r).Username); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.orderView(r, o))
}

func (s *Server) cancelOrder(w http.ResponseWriter, r *http.Request) {
	o := s.orderFor(w, r)
	if o == nil {
		return
	}
	if err := s.bill().Cancel(o); err != nil || o.Status != store.OrderCancelled {
		fail(w, 400, "only unpaid orders can be cancelled")
		return
	}
	writeJSON(w, 200, s.orderView(r, o))
}

func (s *Server) orderReceipt(w http.ResponseWriter, r *http.Request) {
	o := s.orderFor(w, r)
	if o == nil {
		return
	}
	name := filepath.Base(o.Receipt)
	if o.Receipt == "" || name != o.Receipt {
		fail(w, 404, "no receipt")
		return
	}
	data, err := os.ReadFile(filepath.Join(s.ReceiptDir(), name))
	if err != nil {
		fail(w, 404, "the receipt file is missing")
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Write(data)
}

// ---------------------------------------------------------------- wallets

func (s *Server) myWallet(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	set := billing.LoadSettings(s.St)
	txs, _ := s.St.WalletTxs(a.ID, 0, 50)
	writeJSON(w, 200, map[string]any{"enabled": set.Wallet, "balance": s.St.Balance(a.ID), "discount": set.Discount,
		"methods": set.Methods(), "currency": set.Currency, "currencyCode": set.CurrencyCode, "transactions": txs})
}

// myWalletHistory pages through a reseller's own wallet lines.
func (s *Server) myWalletHistory(w http.ResponseWriter, r *http.Request) {
	s.writeWallet(w, r, adminOf(r).ID)
}

// writeWallet answers an admin's wallet lines: a page (?before= the last id
// seen, ?limit=) or, with ?format=csv, every line as a file.
func (s *Server) writeWallet(w http.ResponseWriter, r *http.Request, adminID int64) {
	q := r.URL.Query()
	if q.Get("format") != "csv" {
		before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit < 0 {
			limit = 0
		}
		txs, err := s.St.WalletTxs(adminID, before, limit)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, txs)
		return
	}
	txs, err := s.St.WalletTxs(adminID, 0, -1)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	codes := map[int64]string{}
	code := func(id int64) string {
		if id == 0 {
			return ""
		}
		if c, ok := codes[id]; ok {
			return c
		}
		c := ""
		if o, err := s.St.OrderByID(id); err == nil {
			c = o.Code
		}
		codes[id] = c
		return c
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dunvex-wallet-`+strconv.FormatInt(adminID, 10)+`-`+time.Now().Format("2006-01-02")+`.csv"`)
	w.Write([]byte(utf8BOM))
	cw := csv.NewWriter(w)
	cw.Write([]string{"time (UTC)", "amount", "balance", "order", "note"})
	for _, t := range txs {
		cw.Write([]string{time.Unix(t.At, 0).UTC().Format("2006-01-02 15:04:05"), strconv.FormatInt(t.Amount, 10),
			strconv.FormatInt(t.Balance, 10), csvCell(code(t.OrderID)), csvCell(t.Note)})
	}
	cw.Flush()
}

func (s *Server) topUp(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	var in struct {
		Amount int64
		Method string
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	o, err := s.bill().Create(billing.Request{Kind: store.OrderTopUp, AdminID: a.ID, Amount: in.Amount, Method: in.Method, Contact: a.Username})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.orderView(r, o))
}

func (s *Server) listWallets(w http.ResponseWriter, r *http.Request) {
	admins, err := s.St.Admins()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	type row struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Balance  int64  `json:"balance"`
	}
	out := []row{}
	for _, a := range admins {
		if a.Role == store.RoleReseller {
			out = append(out, row{a.ID, a.Username, a.Balance})
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) walletHistory(w http.ResponseWriter, r *http.Request) {
	s.writeWallet(w, r, pathID(r))
}

func (s *Server) adjustWallet(w http.ResponseWriter, r *http.Request) {
	a, err := s.St.AdminByID(pathID(r))
	if err != nil || a.Role != store.RoleReseller {
		fail(w, 404, "reseller not found")
		return
	}
	var in struct {
		Amount int64
		Note   string
	}
	if err := readJSON(r, &in); err != nil || in.Amount == 0 {
		fail(w, 400, "give an amount (negative to take away)")
		return
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		note = "by " + adminOf(r).Username
	}
	bal, err := s.St.WalletMove(a.ID, in.Amount, 0, note)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.St.Log("billing", "%s changed the wallet of %s by %d (now %d)", adminOf(r).Username, a.Username, in.Amount, bal)
	writeJSON(w, 200, map[string]int64{"balance": bal})
}

// ---------------------------------------------------------------- plans on users

// planFor reads a plan id for a user change; resellers with wallets must
// name one, and pay for it.
func (s *Server) planFor(a *store.Admin, id int64) (*store.Plan, error) {
	if id == 0 {
		if a.Role == store.RoleReseller && billing.LoadSettings(s.St).Wallet {
			return nil, fmt.Errorf("choose a plan: your wallet pays for new users")
		}
		return nil, nil
	}
	p, err := s.St.PlanByID(id)
	if err != nil {
		return nil, fmt.Errorf("plan not found")
	}
	if a.Role == store.RoleReseller && !p.Enabled {
		return nil, fmt.Errorf("this plan is not for sale")
	}
	return p, nil
}

// renewUser gives a user a plan: resellers pay from their wallet (when
// wallets are on), admins give it.
func (s *Server) renewUser(w http.ResponseWriter, r *http.Request) {
	u := s.userFor(w, r)
	if u == nil {
		return
	}
	var in struct{ PlanID int64 }
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	a := adminOf(r)
	p, err := s.St.PlanByID(in.PlanID)
	if err != nil || (a.Role == store.RoleReseller && !p.Enabled) {
		fail(w, 400, "plan not found")
		return
	}
	billing.ApplyPlan(u, p, time.Now().Unix(), true)
	if err := s.checkQuota(a, 1, u.DataLimit, u.ID); err != nil {
		fail(w, 400, err.Error())
		return
	}
	var cost int64
	if a.Role == store.RoleReseller && billing.LoadSettings(s.St).Wallet {
		if cost, err = s.bill().WalletBuy(a, p, 1, u); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	if err := s.St.UpdateUser(u); err != nil {
		if cost > 0 {
			s.St.WalletMove(a.ID, cost, 0, "refund: renewal of "+u.Name+" not saved")
		}
		fail(w, 400, err.Error())
		return
	}
	s.St.Log("user", "%s renewed %s with %s", a.Username, u.Name, p.Name)
	s.Mgr.RequestApply()
	writeJSON(w, 200, s.view(r, u, s.Mgr.OnlineUsers(60)))
}

// recordSale books a sale taken outside the panel (cash, a transfer checked by
// hand) and applies it at once.
func (s *Server) recordSale(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string `json:"kind"`
		PlanID  int64  `json:"planId"`
		UserID  int64  `json:"userId"`
		Amount  int64  `json:"amount"`
		Contact string `json:"contact"`
		Note    string `json:"note"`
		// Currency is what the buyer paid in ("" for the shop's own)
		Currency string `json:"currency"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	a := adminOf(r)
	if in.Kind == store.OrderRenew && a.Role == store.RoleReseller {
		if u, err := s.St.UserByID(in.UserID); err != nil || u.OwnerID != a.ID {
			fail(w, 404, "no such subscription")
			return
		}
	}
	o, err := s.bill().Record(billing.Request{Kind: in.Kind, PlanID: in.PlanID, UserID: in.UserID, Contact: in.Contact, Currency: in.Currency}, in.Amount, in.Note, a.Username)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	s.St.Log("billing", "%s recorded a sale: %s (%d)", a.Username, o.PlanName, o.Amount)
	writeJSON(w, 200, s.orderView(r, o))
}
