package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Billing: plans people buy, orders for them (and for resellers' wallets), and
// each reseller's wallet with its ledger. Money is a whole number in the
// shop's currency (Toman by default).

var billingTables = []string{
	`CREATE TABLE IF NOT EXISTS plans (
		id BIGSERIAL PRIMARY KEY,
		name TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		price BIGINT NOT NULL,
		data_limit BIGINT NOT NULL DEFAULT 0,
		days BIGINT NOT NULL DEFAULT 0,
		ip_limit BIGINT NOT NULL DEFAULT 0,
		inbound_ids TEXT NOT NULL DEFAULT '[]',
		start_on_first BIGINT NOT NULL DEFAULT 1,
		enabled BIGINT NOT NULL DEFAULT 1,
		sort BIGINT NOT NULL DEFAULT 0,
		created_at BIGINT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS orders (
		id BIGSERIAL PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		token TEXT NOT NULL UNIQUE,
		kind TEXT NOT NULL,
		plan_id BIGINT NOT NULL DEFAULT 0,
		plan_name TEXT NOT NULL DEFAULT '',
		user_id BIGINT NOT NULL DEFAULT 0,
		admin_id BIGINT NOT NULL DEFAULT 0,
		amount BIGINT NOT NULL,
		method TEXT NOT NULL,
		status TEXT NOT NULL,
		contact TEXT NOT NULL DEFAULT '',
		tg_chat BIGINT NOT NULL DEFAULT 0,
		receipt TEXT NOT NULL DEFAULT '',
		receipt_note TEXT NOT NULL DEFAULT '',
		pay_ref TEXT NOT NULL DEFAULT '',
		crypto_amount TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created_at BIGINT NOT NULL,
		paid_at BIGINT NOT NULL DEFAULT 0,
		done_at BIGINT NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS orders_status ON orders(status)`,
	`CREATE TABLE IF NOT EXISTS wallet_tx (
		id BIGSERIAL PRIMARY KEY,
		admin_id BIGINT NOT NULL,
		amount BIGINT NOT NULL,
		balance BIGINT NOT NULL,
		order_id BIGINT NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		at BIGINT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS wallet_tx_admin ON wallet_tx(admin_id)`,
}

// ---------------------------------------------------------------- plans

// Plan is something a customer can buy: data, days, devices and protocols.
type Plan struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Note  string `json:"note"`
	Price int64  `json:"price"` // in the shop's own currency, in its smallest unit
	// Prices are the plan's prices in the shop's other currencies, by code
	// (in each one's smallest unit); a currency missing here is not offered.
	Prices       map[string]int64 `json:"prices"`
	DataLimit    int64            `json:"dataLimit"` // bytes, 0 = unlimited
	Days         int              `json:"days"`      // 0 = no time limit
	IPLimit      int              `json:"ipLimit"`
	InboundIDs   []int64          `json:"inboundIds"` // empty = every protocol
	StartOnFirst bool             `json:"startOnFirstUse"`
	Enabled      bool             `json:"enabled"`
	Sort         int              `json:"sort"`
	CreatedAt    int64            `json:"createdAt"`
}

const planCols = `id,name,note,price,data_limit,days,ip_limit,inbound_ids,start_on_first,enabled,sort,created_at,prices`

func scanPlan(r scanner) (*Plan, error) {
	p := &Plan{}
	var ids, prices string
	var first, enabled int
	if err := r.Scan(&p.ID, &p.Name, &p.Note, &p.Price, &p.DataLimit, &p.Days, &p.IPLimit, &ids, &first, &enabled, &p.Sort, &p.CreatedAt, &prices); err != nil {
		return nil, err
	}
	p.Prices = map[string]int64{}
	if prices != "" {
		json.Unmarshal([]byte(prices), &p.Prices)
	}
	p.StartOnFirst, p.Enabled = first == 1, enabled == 1
	json.Unmarshal([]byte(ids), &p.InboundIDs)
	if p.InboundIDs == nil {
		p.InboundIDs = []int64{}
	}
	return p, nil
}

// Plans lists plans in their order (onlyEnabled for the shop).
func (s *Store) Plans(onlyEnabled bool) ([]*Plan, error) {
	q := `SELECT ` + planCols + ` FROM plans`
	if onlyEnabled {
		q += ` WHERE enabled=1`
	}
	rows, err := s.DB.Query(q + ` ORDER BY sort, price, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PlanByID loads a plan.
func (s *Store) PlanByID(id int64) (*Plan, error) {
	p, err := scanPlan(s.DB.QueryRow(`SELECT `+planCols+` FROM plans WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// SavePlan inserts (ID 0) or updates a plan.
func (s *Store) SavePlan(p *Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids, _ := json.Marshal(nonNil(p.InboundIDs))
	prices := ""
	if len(p.Prices) > 0 {
		b, _ := json.Marshal(p.Prices)
		prices = string(b)
	}
	if p.ID == 0 {
		p.CreatedAt = time.Now().Unix()
		res, err := s.DB.Exec(`INSERT INTO plans(name,note,price,data_limit,days,ip_limit,inbound_ids,start_on_first,enabled,sort,created_at,prices)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, p.Name, p.Note, p.Price, p.DataLimit, p.Days, p.IPLimit, string(ids),
			b2i(p.StartOnFirst), b2i(p.Enabled), p.Sort, p.CreatedAt, prices)
		if err != nil {
			return err
		}
		p.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := s.DB.Exec(`UPDATE plans SET name=?,note=?,price=?,data_limit=?,days=?,ip_limit=?,inbound_ids=?,start_on_first=?,enabled=?,sort=?,prices=? WHERE id=?`,
		p.Name, p.Note, p.Price, p.DataLimit, p.Days, p.IPLimit, string(ids), b2i(p.StartOnFirst), b2i(p.Enabled), p.Sort, prices, p.ID)
	return err
}

// DeletePlan removes a plan (orders keep its name).
func (s *Store) DeletePlan(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`DELETE FROM plans WHERE id=?`, id)
	return err
}

// ---------------------------------------------------------------- orders

// Order kinds, payment methods and statuses.
const (
	OrderNew   = "new"   // a new subscription
	OrderRenew = "renew" // more time and data for a user
	OrderTopUp = "topup" // credit for a reseller's wallet

	PayCard     = "card"     // card to card, with a receipt an admin approves
	PayZarinpal = "zarinpal" // online gateway
	PayUSDT     = "usdt"     // USDT on TRON, found on the chain
	PayTON      = "ton"      // Toncoin, found on the TON chain
	PayUSDTTON  = "usdt_ton" // USDT on TON, found on the TON chain
	PayWallet   = "wallet"   // a reseller's balance
	PayManual   = "manual"   // recorded by an admin

	OrderPending   = "pending"   // waiting for the payment
	OrderReview    = "review"    // a receipt waits for an admin
	OrderPaid      = "paid"      // paid and applied
	OrderRejected  = "rejected"  // an admin refused the receipt
	OrderCancelled = "cancelled" // the buyer or an admin cancelled it
	OrderExpired   = "expired"   // not paid in time
)

// Order is one purchase.
type Order struct {
	ID           int64  `json:"id"`
	Code         string `json:"code"` // short reference the buyer quotes
	Token        string `json:"-"`    // secret part of the order page's address
	Kind         string `json:"kind"` // new | renew | topup
	PlanID       int64  `json:"planId"`
	PlanName     string `json:"planName"`
	UserID       int64  `json:"userId"`   // renewed, or created when paid
	AdminID      int64  `json:"adminId"`  // the reseller of a top-up
	Amount       int64  `json:"amount"`   // in Currency's smallest unit
	Currency     string `json:"currency"` // its code (IRT, USD…)
	Method       string `json:"method"`
	Status       string `json:"status"`
	Contact      string `json:"contact"`
	TGChat       int64  `json:"tgChat"`
	Receipt      string `json:"receipt"` // file name of an uploaded receipt
	ReceiptNote  string `json:"receiptNote"`
	PayRef       string `json:"payRef"`       // gateway authority/reference, transaction hash
	CryptoAmount string `json:"cryptoAmount"` // the exact USDT asked for
	Note         string `json:"note"`
	CreatedAt    int64  `json:"createdAt"`
	PaidAt       int64  `json:"paidAt"`
	DoneAt       int64  `json:"doneAt"` // delivered: the credit, the new or renewed subscription is in place
	// Terms is what the order bought, frozen when it was made: editing or
	// deleting the plan later changes nothing for it (nil: an order from
	// before this existed, which reads its plan).
	Terms        *PlanTerms `json:"terms,omitempty"`
	DeliverError string     `json:"deliverError,omitempty"` // why the last delivery try failed
	DeliverTries int        `json:"deliverTries,omitempty"`
}

// PlanTerms is what a plan gives, as an order bought it.
type PlanTerms struct {
	Name         string  `json:"name"`
	DataLimit    int64   `json:"dataLimit"`  // bytes, 0 = unlimited
	Days         int     `json:"days"`       // 0 = no time limit
	IPLimit      int     `json:"ipLimit"`    // 0 = unlimited
	InboundIDs   []int64 `json:"inboundIds"` // empty = every protocol
	StartOnFirst bool    `json:"startOnFirstUse"`
}

// Terms is the plan's terms as an order freezes them.
func (p *Plan) Terms() *PlanTerms {
	return &PlanTerms{Name: p.Name, DataLimit: p.DataLimit, Days: p.Days, IPLimit: p.IPLimit,
		InboundIDs: append([]int64{}, p.InboundIDs...), StartOnFirst: p.StartOnFirst}
}

// Plan is the terms as a plan (for ApplyPlan).
func (t *PlanTerms) Plan(id int64) *Plan {
	return &Plan{ID: id, Name: t.Name, DataLimit: t.DataLimit, Days: t.Days, IPLimit: t.IPLimit,
		InboundIDs: append([]int64{}, t.InboundIDs...), StartOnFirst: t.StartOnFirst, Enabled: true}
}

const orderCols = `id,code,token,kind,plan_id,plan_name,user_id,admin_id,amount,method,status,contact,tg_chat,
	receipt,receipt_note,pay_ref,crypto_amount,note,created_at,paid_at,done_at,terms,deliver_error,deliver_tries,currency`

func scanOrder(r scanner) (*Order, error) {
	o := &Order{}
	var terms string
	err := r.Scan(&o.ID, &o.Code, &o.Token, &o.Kind, &o.PlanID, &o.PlanName, &o.UserID, &o.AdminID, &o.Amount, &o.Method,
		&o.Status, &o.Contact, &o.TGChat, &o.Receipt, &o.ReceiptNote, &o.PayRef, &o.CryptoAmount, &o.Note,
		&o.CreatedAt, &o.PaidAt, &o.DoneAt, &terms, &o.DeliverError, &o.DeliverTries, &o.Currency)
	if err == nil && terms != "" {
		var t PlanTerms
		if json.Unmarshal([]byte(terms), &t) == nil {
			o.Terms = &t
		}
	}
	return o, err
}

func termsJSON(t *PlanTerms) string {
	if t == nil {
		return ""
	}
	b, _ := json.Marshal(t)
	return string(b)
}

func (s *Store) oneOrder(where string, args ...any) (*Order, error) {
	o, err := scanOrder(s.DB.QueryRow(`SELECT `+orderCols+` FROM orders `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return o, err
}

// OrderByID, OrderByToken and OrderByCode load an order.
func (s *Store) OrderByID(id int64) (*Order, error) { return s.oneOrder(`WHERE id=?`, id) }
func (s *Store) OrderByToken(t string) (*Order, error) {
	if t == "" {
		return nil, ErrNotFound
	}
	return s.oneOrder(`WHERE token=?`, t)
}
func (s *Store) OrderByCode(c string) (*Order, error) {
	return s.oneOrder(`WHERE code=?`, strings.ToUpper(strings.TrimSpace(c)))
}

// CreateOrder inserts an order and fills its ID.
func (s *Store) CreateOrder(o *Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o.CreatedAt == 0 {
		o.CreatedAt = time.Now().Unix()
	}
	res, err := s.DB.Exec(`INSERT INTO orders(code,token,kind,plan_id,plan_name,user_id,admin_id,amount,method,status,contact,tg_chat,
		receipt,receipt_note,pay_ref,crypto_amount,note,created_at,paid_at,done_at,terms,currency) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		o.Code, o.Token, o.Kind, o.PlanID, o.PlanName, o.UserID, o.AdminID, o.Amount, o.Method, o.Status, o.Contact, o.TGChat,
		o.Receipt, o.ReceiptNote, o.PayRef, o.CryptoAmount, o.Note, o.CreatedAt, o.PaidAt, o.DoneAt, termsJSON(o.Terms), o.Currency)
	if err != nil {
		return err
	}
	o.ID, _ = res.LastInsertId()
	return nil
}

// Delivery is what a paid order gives, written by DeliverOrder: a wallet
// credit (top-ups), a new user, or a renewed one.
type Delivery struct {
	Credit  int64 // to the order's admin (a top-up)
	NewUser *User // created, and the order points at it
	Renewed *User // saved as it is
}

// DeliverOrder writes what a paid order gives and marks it delivered in one
// transaction, so a crash or a second try never credits, creates or renews
// twice. It reports false (and changes nothing) when the order was delivered
// already; o then holds what was saved.
func (s *Store) DeliverOrder(o *Order, d Delivery, now int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := durable(tx); err != nil {
		return false, err
	}
	var done, uid int64
	if err := tx.QueryRow(`SELECT done_at, user_id FROM orders WHERE id=? FOR UPDATE`, o.ID).Scan(&done, &uid); err != nil {
		return false, err
	}
	if done > 0 {
		o.DoneAt, o.UserID = done, uid
		return false, nil
	}
	if d.Credit != 0 {
		if _, err := walletMove(tx, o.AdminID, d.Credit, o.ID, "top-up "+o.Code); err != nil {
			return false, err
		}
	}
	if d.NewUser != nil {
		if err := createUser(tx, d.NewUser); err != nil {
			return false, err
		}
		o.UserID = d.NewUser.ID
	}
	if d.Renewed != nil {
		if err := updateUser(tx, d.Renewed); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(`UPDATE orders SET user_id=?, tg_chat=?, note=?, done_at=?, deliver_error='' WHERE id=?`,
		o.UserID, o.TGChat, o.Note, now, o.ID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	o.DoneAt, o.DeliverError = now, ""
	return true, nil
}

// OrderDeliveryFailed notes a failed delivery try of a paid order.
func (s *Store) OrderDeliveryFailed(id int64, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`UPDATE orders SET deliver_error=?, deliver_tries=deliver_tries+1 WHERE id=? AND done_at=0`, reason, id)
	return err
}

// UndeliveredOrders lists paid orders that are not delivered yet, oldest first.
func (s *Store) UndeliveredOrders(limit int) ([]*Order, error) {
	rows, err := s.DB.Query(`SELECT `+orderCols+` FROM orders WHERE status=? AND done_at=0 ORDER BY paid_at LIMIT ?`, OrderPaid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// UpdateOrder saves the fields a buyer or an admin may change; the status
// changes only through SetOrderStatus.
func (s *Store) UpdateOrder(o *Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// done_at only grows: a copy read before a delivery never takes the "delivered" mark back
	_, err := s.DB.Exec(`UPDATE orders SET user_id=?,contact=?,tg_chat=?,receipt=?,receipt_note=?,pay_ref=?,note=?,done_at=GREATEST(done_at,?) WHERE id=?`,
		o.UserID, o.Contact, o.TGChat, o.Receipt, o.ReceiptNote, o.PayRef, o.Note, o.DoneAt, o.ID)
	return err
}

// SetOrderStatus moves an order from one of the given statuses to another and
// reports whether it did: of two people (or a person and a watcher) acting on
// the same order at once, exactly one wins.
func (s *Store) SetOrderStatus(id int64, to string, from ...string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(from) == 0 {
		return false, fmt.Errorf("no status to move from")
	}
	set, args := `status=?`, []any{to}
	if to == OrderPaid {
		set, args = `status=?, paid_at=?`, append(args, time.Now().Unix())
	}
	q := `UPDATE orders SET ` + set + ` WHERE id=? AND status IN (?` + strings.Repeat(",?", len(from)-1) + `)`
	args = append(args, id)
	for _, f := range from {
		args = append(args, f)
	}
	if to != OrderPaid {
		res, err := s.DB.Exec(q, args...)
		if err != nil {
			return false, err
		}
		n, _ := res.RowsAffected()
		return n == 1, nil
	}
	// a payment is confirmed only once it is safely on disk
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := durable(tx); err != nil {
		return false, err
	}
	res, err := tx.Exec(q, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, tx.Commit()
}

// durable makes tx wait, at commit, until it is on disk (and on a synchronous
// standby). The database runs with synchronous_commit off for the panel's
// many small writes, where losing the last moment after a crash costs
// nothing; payments, wallets and deliveries are not those.
func durable(tx *sql.Tx) error {
	_, err := tx.Exec(`SET LOCAL synchronous_commit = on`)
	return err
}

// OrderFilter selects orders for the panel.
type OrderFilter struct {
	Status  string // "" = all; "open" = pending and review
	AdminID int64  // only this admin's top-ups (resellers)
	UserID  int64  // only orders for this user (their own page)
	Kind    string
	Method  string
	Query   string // in the code, contact, plan, payment reference, note, user or reseller name
	From    int64  // when it happened (paid, else created) at or after this (Unix seconds; 0 = no bound)
	To      int64  // ... and before this
	Before  int64  // id cursor: orders older than this one (0 = from the newest)
	Limit   int
}

// orderWhen is the moment an order counts for: when it was paid, else when it was made.
const orderWhen = `(CASE WHEN paid_at>0 THEN paid_at ELSE created_at END)`

// where turns the filter into SQL conditions (without the cursor).
func (f OrderFilter) where() (string, []any) {
	var where []string
	var args []any
	switch f.Status {
	case "":
	case "open":
		where = append(where, `status IN ('pending','review')`)
	default:
		where, args = append(where, `status=?`), append(args, f.Status)
	}
	if f.AdminID != 0 {
		where, args = append(where, `admin_id=?`), append(args, f.AdminID)
	}
	if f.UserID != 0 {
		where, args = append(where, `user_id=?`), append(args, f.UserID)
	}
	if f.Kind != "" {
		where, args = append(where, `kind=?`), append(args, f.Kind)
	}
	if f.Method != "" {
		where, args = append(where, `method=?`), append(args, f.Method)
	}
	if f.From > 0 {
		where, args = append(where, orderWhen+`>=?`), append(args, f.From)
	}
	if f.To > 0 {
		where, args = append(where, orderWhen+`<?`), append(args, f.To)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		where = append(where, `(code ILIKE ? OR contact ILIKE ? OR plan_name ILIKE ? OR pay_ref ILIKE ? OR note ILIKE ?
			OR user_id IN (SELECT id FROM users WHERE name ILIKE ?) OR admin_id IN (SELECT id FROM admins WHERE username ILIKE ?))`)
		args = append(args, like, like, like, like, like, like, like)
	}
	if len(where) == 0 {
		return "", nil
	}
	return ` WHERE ` + strings.Join(where, ` AND `), args
}

// Orders lists orders, newest first, a page at a time (Before is the cursor).
func (s *Store) Orders(f OrderFilter) ([]*Order, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	out := []*Order{}
	err := s.EachOrder(f, func(o *Order) error { out = append(out, o); return nil })
	return out, err
}

// EachOrder walks the orders a filter selects, newest first; a Limit of 0
// walks them all (an export).
func (s *Store) EachOrder(f OrderFilter, fn func(*Order) error) error {
	where, args := f.where()
	if f.Before > 0 {
		if where == "" {
			where = ` WHERE id<?`
		} else {
			where += ` AND id<?`
		}
		args = append(args, f.Before)
	}
	q := `SELECT ` + orderCols + ` FROM orders` + where + ` ORDER BY id DESC`
	if f.Limit > 0 {
		q, args = q+` LIMIT ?`, append(args, f.Limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return err
		}
		if err := fn(o); err != nil {
			return err
		}
	}
	return rows.Err()
}

// OrderTotals sums what a filter selects, for reconciling against the bank
// and the gateways: every matching order, the paid ones, the money they
// brought in, and what reseller wallets paid (credit, not new money).
type OrderTotals struct {
	Count       int   `json:"count"`
	Paid        int   `json:"paid"`
	Received    int64 `json:"received"`
	FromWallets int64 `json:"fromWallets"`
	Undelivered int   `json:"undelivered"` // paid but not in place yet
	// ByCurrency splits the money by the currency it came in (the panel
	// shows the shop's own in Received and the others beside it).
	ByCurrency []CurrencyTotal `json:"byCurrency"`
}

// CurrencyTotal is the paid money of one currency.
type CurrencyTotal struct {
	Currency    string `json:"currency"`
	Paid        int    `json:"paid"`
	Received    int64  `json:"received"`
	FromWallets int64  `json:"fromWallets"`
}

// OrderTotals sums the orders a filter selects (the cursor and limit are ignored).
func (s *Store) OrderTotals(f OrderFilter) (OrderTotals, error) {
	where, args := f.where()
	var t OrderTotals
	err := s.DB.QueryRow(`SELECT COUNT(*),
		COUNT(*) FILTER (WHERE status='paid'),
		COALESCE(SUM(amount) FILTER (WHERE status='paid' AND method<>'wallet'),0),
		COALESCE(SUM(amount) FILTER (WHERE status='paid' AND method='wallet'),0),
		COUNT(*) FILTER (WHERE status='paid' AND done_at=0)
		FROM orders`+where, args...).Scan(&t.Count, &t.Paid, &t.Received, &t.FromWallets, &t.Undelivered)
	if err != nil {
		return t, err
	}
	rows, err := s.DB.Query(`SELECT currency, COUNT(*) FILTER (WHERE status='paid'),
		COALESCE(SUM(amount) FILTER (WHERE status='paid' AND method<>'wallet'),0),
		COALESCE(SUM(amount) FILTER (WHERE status='paid' AND method='wallet'),0)
		FROM orders`+where+` GROUP BY currency ORDER BY currency`, args...)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	t.ByCurrency = []CurrencyTotal{}
	for rows.Next() {
		var c CurrencyTotal
		if err := rows.Scan(&c.Currency, &c.Paid, &c.Received, &c.FromWallets); err != nil {
			return t, err
		}
		t.ByCurrency = append(t.ByCurrency, c)
	}
	return t, rows.Err()
}

// CryptoAmountTaken reports whether a USDT order still waiting for its
// transfer asks for amount: open ones, and expired ones created after since
// (a late transfer must still find its own order, not a newer one).
func (s *Store) CryptoAmountTaken(amount string, since int64) bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM orders WHERE method='usdt' AND crypto_amount=?
		AND (status='pending' OR (status='expired' AND created_at>?))`, amount, since).Scan(&n)
	return n > 0
}

// PayRefUsed reports whether a payment reference (a transaction hash) already
// paid an order, so one transfer never pays twice.
func (s *Store) PayRefUsed(method, ref string) bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM orders WHERE method=? AND pay_ref=? AND status='paid'`, method, ref).Scan(&n)
	return n > 0
}

// OrderStats sums paid orders since a moment in the shop's own currency
// base (for the panel; an order from before currencies counts as base).
func (s *Store) OrderStats(since int64, base string) (count int, total int64, open int) {
	s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount),0) FROM orders WHERE status='paid' AND paid_at>=? AND kind<>'topup' AND method<>'wallet'
		AND (currency=? OR currency='')`, since, base).Scan(&count, &total)
	s.DB.QueryRow(`SELECT COUNT(*) FROM orders WHERE status='review'`).Scan(&open)
	return
}

// ---------------------------------------------------------------- wallets

// WalletTx is one line of a reseller's wallet.
type WalletTx struct {
	ID      int64  `json:"id"`
	AdminID int64  `json:"adminId"`
	Amount  int64  `json:"amount"` // + credit, - spent
	Balance int64  `json:"balance"`
	OrderID int64  `json:"orderId"`
	Note    string `json:"note"`
	At      int64  `json:"at"`
}

// ErrLowBalance is returned when a wallet cannot pay.
var ErrLowBalance = errors.New("not enough balance in the wallet")

// WalletMove adds amount (negative to spend) to an admin's balance and writes
// the ledger line, in one transaction. Spending more than the balance fails.
func (s *Store) WalletMove(adminID, amount, orderID int64, note string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := durable(tx); err != nil {
		return 0, err
	}
	bal, err := walletMove(tx, adminID, amount, orderID, note)
	if err != nil {
		return bal, err
	}
	return bal, tx.Commit()
}

// walletMove moves a balance inside tx (the caller commits).
func walletMove(tx *sql.Tx, adminID, amount, orderID int64, note string) (int64, error) {
	var bal int64
	if err := tx.QueryRow(`SELECT balance FROM admins WHERE id=?`, adminID).Scan(&bal); err != nil {
		return 0, ErrNotFound
	}
	if bal+amount < 0 {
		return bal, ErrLowBalance
	}
	bal += amount
	if _, err := tx.Exec(`UPDATE admins SET balance=? WHERE id=?`, bal, adminID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO wallet_tx(admin_id,amount,balance,order_id,note,at) VALUES(?,?,?,?,?,?)`,
		adminID, amount, bal, orderID, note, time.Now().Unix()); err != nil {
		return 0, err
	}
	return bal, nil
}

// Balance returns an admin's wallet balance.
func (s *Store) Balance(adminID int64) int64 {
	var b int64
	s.DB.QueryRow(`SELECT balance FROM admins WHERE id=?`, adminID).Scan(&b)
	return b
}

// WalletTxs lists an admin's wallet lines, newest first, a page at a time:
// lines older than before (0 = from the newest); a limit below 0 lists them all.
func (s *Store) WalletTxs(adminID, before int64, limit int) ([]*WalletTx, error) {
	if limit == 0 || limit > 1000 {
		limit = 200
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	q, args := `SELECT id,admin_id,amount,balance,order_id,note,at FROM wallet_tx WHERE admin_id=? AND id<? ORDER BY id DESC`, []any{adminID, before}
	if limit > 0 {
		q, args = q+` LIMIT ?`, append(args, limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*WalletTx{}
	for rows.Next() {
		t := &WalletTx{}
		if err := rows.Scan(&t.ID, &t.AdminID, &t.Amount, &t.Balance, &t.OrderID, &t.Note, &t.At); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UserNames maps every user's id to their name (exports name the buyer of
// each order without a lookup per line).
func (s *Store) UserNames() (map[int64]string, error) {
	rows, err := s.DB.Query(`SELECT id,name FROM users`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}
