package billing

// The shop's money: the currencies it knows, the one it keeps its books in
// (plan prices, wallets, totals) and the ones buyers may pay in. Amounts are
// whole numbers in each currency's smallest unit: a Toman, a Rial, a cent.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/store"
)

// Currency is money the shop can price in.
type Currency struct {
	Code     string `json:"code"`   // ISO 4217 where there is one (IRT for the Toman)
	Symbol   string `json:"symbol"` // "$", "₽"; a currency the owner added shows this after the amount
	Decimals int    `json:"decimals"`
	Custom   bool   `json:"custom,omitempty"`
}

// Builtin are the currencies every panel knows. More can be added in the
// shop settings (Settings.CustomCurrencies).
var Builtin = []Currency{
	{Code: "IRT", Decimals: 0},
	{Code: "IRR", Decimals: 0},
	{Code: "USD", Symbol: "$", Decimals: 2},
	{Code: "USDT", Symbol: "USDT", Decimals: 2},
	{Code: "RUB", Symbol: "₽", Decimals: 2},
	{Code: "CNY", Symbol: "¥", Decimals: 2},
	{Code: "TRY", Symbol: "₺", Decimals: 2},
	{Code: "AED", Symbol: "AED", Decimals: 2},
	{Code: "PKR", Symbol: "Rs", Decimals: 2},
}

// words are the currencies written as a word after the amount, by language
// (English for a language not listed).
var words = map[string]map[string]string{
	"IRT":  {"fa": "تومان", "en": "Toman", "zh": "托曼", "ru": "томан", "ar": "تومان", "tr": "Tümen", "ur": "تومان", "my": "တိုမန်", "tk": "tümen"},
	"IRR":  {"fa": "ریال", "en": "Rial", "zh": "里亚尔", "ru": "риал", "ar": "ريال", "tr": "Riyal", "ur": "ریال", "my": "ရီယာလ်", "tk": "riýal"},
	"USDT": {"en": "USDT"},
	"AED":  {"ar": "د.إ.‏", "en": "AED"},
	"PKR":  {"ur": "روپے", "en": "Rs"},
}

// symbolFirst are the languages that write a currency's sign before the
// amount ($5, ₺5); the others write it after (5 ₽).
var symbolFirst = map[string]bool{"en": true, "zh": true, "tr": true, "ur": true}

var codeRe = regexp.MustCompile(`^[A-Z]{3,5}$`)

// Lookup finds a currency among the built-in ones and those in custom.
func Lookup(code string, custom []Currency) (Currency, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, c := range custom {
		if c.Code == code {
			c.Custom = true
			return c, true
		}
	}
	for _, c := range Builtin {
		if c.Code == code {
			return c, true
		}
	}
	return Currency{}, false
}

// AmountText is amount's number alone for a reader of lang, with the
// currency's decimals when it has a fraction: "150,000", «۱۵۰٬۰۰۰», "5.50".
func AmountText(amount int64, c Currency, lang string) string {
	l := i18n.MustGet(lang)
	if c.Decimals == 0 {
		return l.Int(amount)
	}
	div := int64(1)
	for i := 0; i < c.Decimals; i++ {
		div *= 10
	}
	if amount%div == 0 {
		return l.Int(amount / div)
	}
	return l.Fixed(float64(amount)/float64(div), c.Decimals)
}

// PlainAmount is amount as a file or a program reads it: no grouping, a dot
// before the decimals, Latin digits ("150000", "5.50"). The CSV exports use
// it, so a spreadsheet in any language takes it as a number.
func PlainAmount(amount int64, c Currency) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	s := strconv.FormatInt(amount, 10)
	if c.Decimals > 0 {
		for len(s) <= c.Decimals {
			s = "0" + s
		}
		s = s[:len(s)-c.Decimals] + "." + s[len(s)-c.Decimals:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Label names a currency after an amount: its word («تومان», "Toman"),
// else its code ("USD"), else the label the owner gave it.
func Label(c Currency, lang string) string {
	if w, ok := words[c.Code]; ok {
		if v := w[lang]; v != "" {
			return v
		}
		if v := w["en"]; v != "" {
			return v
		}
	}
	if c.Custom && c.Symbol != "" {
		return c.Symbol
	}
	return c.Code
}

// FormatMoney writes amount (in the currency's smallest unit) for a reader
// of lang: "150,000 Toman", «۱۵۰٬۰۰۰ تومان», "$5.50", "5,50 ₽".
func FormatMoney(amount int64, c Currency, lang string) string {
	num := AmountText(amount, c, lang)
	if w, ok := words[c.Code]; ok {
		word := w[lang]
		if word == "" {
			word = w["en"]
		}
		if word == "" {
			word = c.Code
		}
		if symbolFirst[lang] && (c.Code == "PKR") {
			return word + " " + num
		}
		return num + " " + word
	}
	sym := c.Symbol
	if sym == "" {
		sym = c.Code
	}
	if c.Custom {
		return num + " " + sym
	}
	if symbolFirst[lang] {
		return sym + num
	}
	return num + " " + sym
}

// Settings of the money, kept with the other shop settings.
const (
	keyBase     = store.SettingBaseCurrency
	keyEnabled  = store.SettingCurrencies
	keyCustom   = store.SettingCustomCurrencies
	defaultBase = "IRT"
)

// baseCode is the shop's own currency: as set (a new panel gets its owner's
// at setup, an older one its own when it first starts), else the one an
// older panel's label stood for, else the Toman: the money every panel
// priced in before it had currencies, so no amount is ever read in another.
func baseCode(st *store.Store) string {
	if c := strings.ToUpper(strings.TrimSpace(st.GetSetting(keyBase, ""))); c != "" {
		return c
	}
	if label := st.GetSetting("bill_currency", ""); label != "" {
		return store.LegacyCurrencyCode(label)
	}
	return defaultBase
}

// PinBase writes the shop's own currency down the first time prices are
// saved, so its prices keep their meaning whatever changes later.
func PinBase(st *store.Store) {
	if st.GetSetting(keyBase, "") == "" {
		st.SetSetting(keyBase, baseCode(st))
	}
}

// BaseForLang is the currency a new panel set up in lang starts in (the
// dollar when its owner's language is not known).
func BaseForLang(lang string) string {
	switch lang {
	case "fa":
		return "IRT"
	case "zh":
		return "CNY"
	case "ru":
		return "RUB"
	case "tr":
		return "TRY"
	case "ur":
		return "PKR"
	}
	return "USD"
}

// loadMoney fills the money part of s.
func loadMoney(st *store.Store, s *Settings) {
	json.Unmarshal([]byte(st.GetSetting(keyCustom, "[]")), &s.CustomCurrencies)
	if s.CustomCurrencies == nil {
		s.CustomCurrencies = []Currency{}
	}
	for i := range s.CustomCurrencies {
		s.CustomCurrencies[i].Custom = true
	}
	s.CurrencyCode = baseCode(st)
	s.Currencies = []string{s.CurrencyCode}
	for _, c := range strings.Split(st.GetSetting(keyEnabled, ""), ",") {
		c = strings.ToUpper(strings.TrimSpace(c))
		if _, ok := Lookup(c, s.CustomCurrencies); ok && c != s.CurrencyCode && !contains(s.Currencies, c) {
			s.Currencies = append(s.Currencies, c)
		}
	}
	if c, ok := Lookup(s.CurrencyCode, s.CustomCurrencies); ok && c.Custom && strings.TrimSpace(s.Currency) == "" {
		s.Currency = c.Symbol
	}
}

// checkMoney checks the money part of s and returns the settings to keep.
func checkMoney(s *Settings) (map[string]string, error) {
	var custom []Currency
	for _, c := range s.CustomCurrencies {
		c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
		c.Symbol = strings.TrimSpace(c.Symbol)
		switch {
		case c.Code == "":
			continue
		case !codeRe.MatchString(c.Code):
			return nil, fmt.Errorf("a currency code is 3 to 5 capital letters (%s)", c.Code)
		case c.Decimals < 0 || c.Decimals > 6:
			return nil, fmt.Errorf("a currency has 0 to 6 decimals (%s)", c.Code)
		}
		if _, ok := Lookup(c.Code, nil); ok {
			return nil, fmt.Errorf("%s is already a currency of the panel", c.Code)
		}
		if c.Symbol == "" {
			c.Symbol = c.Code
		}
		c.Custom = false
		custom = append(custom, c)
	}
	base := strings.ToUpper(strings.TrimSpace(s.CurrencyCode))
	if base == "" {
		base = defaultBase
	}
	if _, ok := Lookup(base, custom); !ok {
		return nil, fmt.Errorf("unknown currency %s", base)
	}
	enabled := []string{base}
	for _, c := range s.Currencies {
		c = strings.ToUpper(strings.TrimSpace(c))
		if _, ok := Lookup(c, custom); !ok {
			return nil, fmt.Errorf("unknown currency %s", c)
		}
		if !contains(enabled, c) {
			enabled = append(enabled, c)
		}
	}
	if custom == nil {
		custom = []Currency{}
	}
	cj, _ := json.Marshal(custom)
	return map[string]string{keyBase: base, keyEnabled: strings.Join(enabled, ","), keyCustom: string(cj)}, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Cur is a currency of the shop, the base one when code is "".
func (s Settings) Cur(code string) Currency {
	if code == "" {
		code = s.CurrencyCode
	}
	c, ok := Lookup(code, s.CustomCurrencies)
	if !ok {
		return Currency{Code: code, Symbol: code}
	}
	return c
}

// Price is what plan p costs in currency code, and whether it is sold in it.
func (s Settings) Price(p *store.Plan, code string) (int64, bool) {
	if code == "" || code == s.CurrencyCode {
		return p.Price, p.Price > 0
	}
	if !contains(s.Currencies, code) {
		return 0, false
	}
	v := p.Prices[code]
	return v, v > 0
}

// PlanCurrencies are the currencies plan p is sold in, the shop's own first.
func (s Settings) PlanCurrencies(p *store.Plan) []string {
	var out []string
	for _, c := range s.Currencies {
		if _, ok := s.Price(p, c); ok {
			out = append(out, c)
		}
	}
	return out
}

// MethodsFor lists the payment methods buyers can use now for an order in
// currency code: ZarinPal takes only Toman and Rial, USDT needs a price in
// dollars or a rate for the shop's own currency, and a card shows when it
// takes that currency.
func (s Settings) MethodsFor(code string) []string {
	if code == "" {
		code = s.CurrencyCode
	}
	var out []string
	if s.Card && len(s.CardsFor(code)) > 0 {
		out = append(out, store.PayCard)
	}
	if s.Zarinpal && s.ZarinpalMerchant != "" && (code == "IRT" || code == "IRR" || code == store.LegacyCurrency) {
		out = append(out, store.PayZarinpal)
	}
	usdt := code == "USD" || code == "USDT" || code == s.CurrencyCode && s.USDTRate > 0
	if s.USDT && s.USDTAddress != "" && usdt {
		out = append(out, store.PayUSDT)
	}
	if s.TONUSDT && s.TONAddress != "" && usdt {
		out = append(out, store.PayUSDTTON)
	}
	if s.TON && s.TONAddress != "" && code == s.CurrencyCode && s.TONRate > 0 {
		out = append(out, store.PayTON)
	}
	return out
}

// CardsFor are the cards that take money in currency code (a card with no
// currency takes the shop's own).
func (s Settings) CardsFor(code string) []Card {
	var out []Card
	for _, c := range s.Cards {
		cc := c.Currency
		if cc == "" {
			cc = s.CurrencyCode
		}
		if cc == code {
			out = append(out, c)
		}
	}
	return out
}
