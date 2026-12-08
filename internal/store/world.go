package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// AdminPrefs are an admin's own language, calendar and time zone. Empty
// fields mean "not chosen": the panel then follows the browser.
type AdminPrefs struct {
	Lang     string `json:"lang,omitempty"`
	Calendar string `json:"calendar,omitempty"`
	TZ       string `json:"tz,omitempty"`
}

// SetAdminPrefs saves an admin's language, calendar and time zone.
func (s *Store) SetAdminPrefs(id int64, p AdminPrefs) error {
	b, _ := json.Marshal(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`UPDATE admins SET prefs=? WHERE id=?`, string(b), id)
	return err
}

// SetUserLang saves the language a user picked on their own page or in the
// bot, so the pack and the bot's messages follow it.
func (s *Store) SetUserLang(id int64, lang string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`UPDATE users SET lang=? WHERE id=?`, lang, id)
	return err
}

// The settings that say which language, time zone and currency a panel
// starts from, for its admins and for its users.
const (
	SettingPanelLang = "panel_lang" // the panel's language before an admin picks one
	SettingUserLang  = "user_lang"  // the users' pages, pack and bot ("" = each visitor's own)
	SettingDefaultTZ = "default_tz" // the users' time zone ("" = UTC)
)

// olderPanel reports whether the database is a panel from before Dunvex
// spoke more than Persian and English: it has admins but not yet the
// columns this version adds. Ask before the columns are added.
func olderPanel(ctx context.Context, conn *sql.Conn) (bool, error) {
	var admins, cols int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM admins`).Scan(&admins); err != nil || admins == 0 {
		return false, err
	}
	err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema=current_schema() AND table_name='admins' AND column_name='prefs'`).Scan(&cols)
	return cols == 0, err
}

// worldDefaults runs once, when a panel made for Iran first starts with more
// languages: it keeps Persian, Tehran's clock and its Toman prices exactly
// as they were. A new panel starts from its owner's and its visitors'
// languages instead.
func worldDefaults(ctx context.Context, conn *sql.Conn) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := worldDefaultsTx(ctx, tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// worldDefaultsTx is worldDefaults inside a transaction already open (an
// import of an older panel's file sets them in the same one).
func worldDefaultsTx(ctx context.Context, tx *sql.Tx) error {
	for _, kv := range [][2]string{{SettingPanelLang, "fa"}, {SettingUserLang, "fa"}, {SettingDefaultTZ, "Asia/Tehran"}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return legacyCurrency(ctx, tx)
}

// The settings of the shop's money.
const (
	SettingBaseCurrency     = "bill_currency_code"     // the shop's own currency: plan prices, wallets, totals
	SettingCurrencies       = "bill_currencies"        // the currencies buyers can pay in (comma list, the base first)
	SettingCustomCurrencies = "bill_custom_currencies" // currencies the owner added (JSON)
	LegacyCurrency          = "XLC"                    // an older panel's own currency label, in whole units
)

// legacyCurrency names the money an older panel sold in, without changing a
// single amount. Its prices were whole Toman unless the owner wrote another
// label: Toman stays Toman (no decimals, as before), a Rial label becomes the
// Rial, and any other label («هزار تومان»…) becomes a currency of the panel's
// own that keeps the label and whole units. Orders from before get that currency too.
func legacyCurrency(ctx context.Context, tx *sql.Tx) error {
	var label string
	tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='bill_currency'`).Scan(&label)
	code := LegacyCurrencyCode(label)
	set := func(k, v string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, k, v)
		return err
	}
	if code == LegacyCurrency {
		b, _ := json.Marshal([]map[string]any{{"code": LegacyCurrency, "symbol": strings.TrimSpace(label), "decimals": 0}})
		if err := set(SettingCustomCurrencies, string(b)); err != nil {
			return err
		}
	}
	if err := set(SettingBaseCurrency, code); err != nil {
		return err
	}
	if err := set(SettingCurrencies, code); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE orders SET currency=? WHERE currency=''`, code)
	return err
}

// LegacyCurrencyCode is the currency an older panel's label stood for.
func LegacyCurrencyCode(label string) string {
	// only the plain names: a label such as «هزار تومان» (prices in thousands)
	// stays the panel's own currency, written as it was
	switch strings.ToLower(strings.Join(strings.Fields(label), " ")) {
	case "", "تومان", "toman", "irt":
		return "IRT"
	case "ریال", "rial", "irr":
		return "IRR"
	}
	return LegacyCurrency
}
