package billing

// Toncoin and USDT on TON, found on the TON chain through toncenter's public
// index with no account and no key. As with USDT on TRON, each order gets an
// amount no other open order has, and a transfer of exactly that amount to
// the owner's address pays it. A USDT transfer counts only when it comes from
// one of Tether's own jetton wallets (the USDT master names it), so a token
// that merely calls itself USDT pays nothing.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
)

// USDTOnTON is Tether's USDT master on TON (six decimals, like a micro-USDT).
const USDTOnTON = "EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDs"

// tonAddr is a TON account: its workchain and its 32-byte hash.
type tonAddr struct {
	wc   int8
	hash [32]byte
}

func (a tonAddr) raw() string { return fmt.Sprintf("%d:%x", a.wc, a.hash[:]) }

// parseTON reads an address in its raw form ("0:83df…") or its user-friendly
// one (48 characters of base64 starting UQ or EQ, with a checksum). A testnet
// address is refused: the shop takes real money only.
func parseTON(s string) (tonAddr, bool) {
	var a tonAddr
	s = strings.TrimSpace(s)
	if wc, hx, ok := strings.Cut(s, ":"); ok {
		n, err := strconv.ParseInt(wc, 10, 8)
		b, err2 := hex.DecodeString(hx)
		if err != nil || err2 != nil || len(b) != 32 {
			return a, false
		}
		a.wc = int8(n)
		copy(a.hash[:], b)
		return a, true
	}
	if len(s) != 48 {
		return a, false
	}
	b, err := base64.URLEncoding.DecodeString(strings.NewReplacer("+", "-", "/", "_").Replace(s))
	if err != nil || len(b) != 36 || crc16(b[:34]) != binary.BigEndian.Uint16(b[34:]) {
		return a, false
	}
	if b[0]&0x80 != 0 || b[0]&0x3f != 0x11 { // 0x11 bounceable, 0x51 not; 0x80 marks testnet
		return a, false
	}
	a.wc = int8(b[1])
	copy(a.hash[:], b[2:34])
	return a, true
}

// friendly writes a in the user-friendly form, bounceable (EQ…) or not (UQ…).
func (a tonAddr) friendly(bounceable bool) string {
	b := make([]byte, 36)
	b[0] = 0x51
	if bounceable {
		b[0] = 0x11
	}
	b[1] = byte(a.wc)
	copy(b[2:34], a.hash[:])
	binary.BigEndian.PutUint16(b[34:], crc16(b[:34]))
	return base64.URLEncoding.EncodeToString(b)
}

// crc16 is CRC-16/XMODEM, the checksum of a user-friendly address.
func crc16(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c ^= uint16(x) << 8
		for i := 0; i < 8; i++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

// ValidTONAddress reports whether s is a TON mainnet address.
func ValidTONAddress(s string) bool {
	_, ok := parseTON(s)
	return ok
}

// TONPayLink is the link a TON wallet opens to pay an order: to the owner's
// address, the exact amount, the order's code as the comment, and for USDT
// the jetton it is paid in. Its QR code fills all of it in a wallet's scanner.
func TONPayLink(address, method, amount, code string) string {
	micro, ok := ParseUSDT(amount)
	if !ok {
		return ""
	}
	q := url.Values{"text": {code}}
	if method == store.PayUSDTTON {
		q.Set("jetton", USDTOnTON)
		q.Set("amount", strconv.FormatInt(micro, 10))
	} else {
		q.Set("amount", strconv.FormatInt(micro*1000, 10)) // nanoton
	}
	return "ton://transfer/" + strings.TrimSpace(address) + "?" + q.Encode()
}

// ---------------------------------------------------------------- the watcher

func (s *Service) tonBase() string {
	if s.TONBase != "" {
		return s.TONBase
	}
	return "https://toncenter.com"
}

// tonGet asks toncenter's index for path and reads the answer into out.
func (s *Service) tonGet(ctx context.Context, path string, q url.Values, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", s.tonBase()+path+"?"+q.Encode(), nil)
	req.Header.Set("Accept", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("toncenter answered %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

// tonTx is a transaction of the owner's wallet, as toncenter's index (v3)
// writes it: only what paying an order needs.
type tonTx struct {
	Hash        string `json:"hash"`
	Now         int64  `json:"now"`
	Description struct {
		Bounce json.RawMessage `json:"bounce"` // there only when the incoming money went back
	} `json:"description"`
	InMsg *struct {
		Source      string `json:"source"`
		Destination string `json:"destination"`
		Value       string `json:"value"`
		Bounced     bool   `json:"bounced"`
	} `json:"in_msg"`
}

// jettonTransfer is a transfer of a token, as toncenter's index writes it:
// Source and Destination are the owners, SourceWallet the sender's jetton
// wallet.
type jettonTransfer struct {
	Source          string `json:"source"`
	Destination     string `json:"destination"`
	Amount          string `json:"amount"`
	SourceWallet    string `json:"source_wallet"`
	JettonMaster    string `json:"jetton_master"`
	TransactionHash string `json:"transaction_hash"`
	TransactionNow  int64  `json:"transaction_now"`
	Aborted         bool   `json:"transaction_aborted"`
}

// CheckTON pays the Toncoin and USDT-on-TON orders whose transfer arrived.
func (s *Service) CheckTON(ctx context.Context) error {
	set := LoadSettings(s.St)
	me, ok := parseTON(set.TONAddress)
	if !ok {
		return nil
	}
	coins, usdt := s.openCrypto(store.PayTON), s.openCrypto(store.PayUSDTTON)
	if len(coins) > 0 {
		var out struct {
			Transactions []tonTx `json:"transactions"`
		}
		q := url.Values{"account": {me.raw()}, "start_utime": {strconv.FormatInt(earliest(coins)-120, 10)}, "limit": {"256"}, "sort": {"desc"}}
		if err := s.tonGet(ctx, "/api/v3/transactions", q, &out); err != nil {
			return err
		}
		for _, t := range out.Transactions {
			in := t.InMsg
			if in == nil || in.Source == "" || in.Bounced || len(t.Description.Bounce) > 0 && string(t.Description.Bounce) != "null" {
				continue
			}
			if to, ok := parseTON(in.Destination); !ok || to != me || s.St.PayRefUsed(store.PayTON, t.Hash) {
				continue
			}
			s.payMatch(coins, in.Value, 1000, t.Now, t.Hash)
		}
	}
	if len(usdt) > 0 {
		var out struct {
			Transfers []jettonTransfer `json:"jetton_transfers"`
		}
		master, _ := parseTON(USDTOnTON)
		q := url.Values{"owner_address": {me.raw()}, "direction": {"in"}, "jetton_master": {master.raw()},
			"start_utime": {strconv.FormatInt(earliest(usdt)-120, 10)}, "limit": {"256"}, "sort": {"desc"}}
		if err := s.tonGet(ctx, "/api/v3/jetton/transfers", q, &out); err != nil {
			return err
		}
		for _, t := range out.Transfers {
			if t.Aborted || s.St.PayRefUsed(store.PayUSDTTON, t.TransactionHash) {
				continue
			}
			if m, ok := parseTON(t.JettonMaster); !ok || m != master {
				continue
			}
			if to, ok := parseTON(t.Destination); !ok || to != me {
				continue
			}
			if !s.matches(usdt, t.Amount, 1, t.TransactionNow) {
				continue // no order waits for this amount: nothing to check
			}
			if !s.realUSDTWallet(ctx, t.Source, t.SourceWallet) {
				continue
			}
			s.payMatch(usdt, t.Amount, 1, t.TransactionNow, t.TransactionHash)
		}
	}
	return nil
}

// openCrypto are the orders of a coin method still waiting for their
// transfer: pending, or expired in the last day (a late transfer still pays).
func (s *Service) openCrypto(method string) []*store.Order {
	var open []*store.Order
	for _, st := range []string{store.OrderPending, store.OrderExpired} {
		l, err := s.St.Orders(store.OrderFilter{Status: st, Method: method, Limit: 1000})
		if err != nil {
			continue
		}
		for _, o := range l {
			if st == store.OrderPending || s.clock().Unix()-o.CreatedAt < 86400 {
				open = append(open, o)
			}
		}
	}
	return open
}

func earliest(list []*store.Order) int64 {
	t := list[0].CreatedAt
	for _, o := range list {
		t = min(t, o.CreatedAt)
	}
	return t
}

// matches reports whether an open order waits for value (in its coin's
// smallest unit, unit of them to a micro) sent at when.
func (s *Service) matches(open []*store.Order, value string, unit, when int64) bool {
	for _, o := range open {
		if want, ok := ParseUSDT(o.CryptoAmount); ok && strconv.FormatInt(want*unit, 10) == value && when >= o.CreatedAt-120 && o.Status != store.OrderPaid {
			return true
		}
	}
	return false
}

// payMatch pays the open order that waits for value, once.
func (s *Service) payMatch(open []*store.Order, value string, unit, when int64, ref string) {
	for _, o := range open {
		want, ok := ParseUSDT(o.CryptoAmount)
		if !ok || strconv.FormatInt(want*unit, 10) != value || when < o.CreatedAt-120 || o.Status == store.OrderPaid {
			continue
		}
		if err := s.Pay(o, ref, ""); err == nil {
			o.Status = store.OrderPaid
		}
		return
	}
}

// realUSDTWallet reports whether wallet is the USDT jetton wallet of owner,
// as the USDT master itself computes it (get_wallet_address): a contract
// that only claims to hold USDT is not.
func (s *Service) realUSDTWallet(ctx context.Context, owner, wallet string) bool {
	o, ok := parseTON(owner)
	w, ok2 := parseTON(wallet)
	if !ok || !ok2 {
		return false
	}
	body, _ := json.Marshal(map[string]any{"address": USDTOnTON, "method": "get_wallet_address",
		"stack": [][]string{{"tvm.Slice", base64.StdEncoding.EncodeToString(addressBoC(o))}}})
	req, _ := http.NewRequestWithContext(ctx, "POST", s.tonBase()+"/api/v2/runGetMethod", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client().Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var out struct {
		OK     bool `json:"ok"`
		Result struct {
			ExitCode int               `json:"exit_code"`
			Stack    []json.RawMessage `json:"stack"`
		} `json:"result"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || !out.OK || out.Result.ExitCode != 0 || len(out.Result.Stack) != 1 {
		return false
	}
	var item []json.RawMessage // ["cell", {"bytes": "<base64 BoC>"}]
	var cell struct {
		Bytes string `json:"bytes"`
	}
	if json.Unmarshal(out.Result.Stack[0], &item) != nil || len(item) != 2 || json.Unmarshal(item[1], &cell) != nil {
		return false
	}
	boc, err := base64.StdEncoding.DecodeString(cell.Bytes)
	if err != nil {
		return false
	}
	got, ok := bocAddress(boc)
	return ok && got == w
}

// addressBoC is a bag of cells holding one cell with address a in it
// (addr_std$10, no anycast, the workchain and the hash: 267 bits), the way a
// get-method takes a slice.
func addressBoC(a tonAddr) []byte {
	data := make([]byte, 34)
	// bits: 1 0 0 | workchain (8) | hash (256) | the end mark 1, then zeros
	put := func(bit int, v byte) {
		if v != 0 {
			data[bit/8] |= 0x80 >> (bit % 8)
		}
	}
	put(0, 1)
	for i := 0; i < 8; i++ {
		put(3+i, byte(a.wc)>>(7-i)&1)
	}
	for i := 0; i < 256; i++ {
		put(11+i, a.hash[i/8]>>(7-i%8)&1)
	}
	put(267, 1)
	cell := append([]byte{0x00, 33 + 34}, data...) // no refs; 267 bits is 33 full bytes and a part
	head := []byte{0xb5, 0xee, 0x9c, 0x72, 0x01, 0x01, 0x01, 0x01, 0x00, byte(len(cell)), 0x00}
	return append(head, cell...)
}

// bocAddress reads the address in the root cell of a bag of cells (the
// answer of get_wallet_address).
func bocAddress(b []byte) (tonAddr, bool) {
	var a tonAddr
	if len(b) < 6 || !bytes.Equal(b[:4], []byte{0xb5, 0xee, 0x9c, 0x72}) {
		return a, false
	}
	flags := b[4]
	size, off := int(flags&7), int(b[5])
	if size < 1 || size > 4 || off < 1 || off > 8 {
		return a, false
	}
	p := 6
	num := func(n int) (int, bool) {
		if p+n > len(b) {
			return 0, false
		}
		v := 0
		for i := 0; i < n; i++ {
			v = v<<8 | int(b[p+i])
		}
		p += n
		return v, true
	}
	cells, ok1 := num(size)
	roots, ok2 := num(size)
	_, ok3 := num(size) // absent
	_, ok4 := num(off)  // total size of the cells
	if !ok1 || !ok2 || !ok3 || !ok4 || roots < 1 || cells < 1 {
		return a, false
	}
	root, ok := num(size)
	if !ok {
		return a, false
	}
	p += (roots - 1) * size
	if flags&0x80 != 0 { // an index of the cells' offsets
		p += cells * off
	}
	for i := 0; ; i++ { // walk to the root cell
		if p+2 > len(b) {
			return a, false
		}
		d1, d2 := b[p], b[p+1]
		n := (int(d2) + 1) / 2
		if i == root {
			if p+2+n > len(b) || d2 < 2*33+1 {
				return a, false
			}
			data := b[p+2 : p+2+n]
			bit := func(i int) byte { return data[i/8] >> (7 - i%8) & 1 }
			if bit(0) != 1 || bit(1) != 0 || bit(2) != 0 { // addr_std, no anycast
				return a, false
			}
			var wc byte
			for i := 0; i < 8; i++ {
				wc = wc<<1 | bit(3+i)
			}
			a.wc = int8(wc)
			for i := 0; i < 256; i++ {
				a.hash[i/8] |= bit(11+i) << (7 - i%8)
			}
			return a, true
		}
		p += 2 + n + int(d1&7)*size
	}
}
