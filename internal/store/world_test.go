package store

import (
	"encoding/json"
	"testing"
)

// An older panel (admins, no prefs column yet) keeps Persian, Tehran's clock
// and its money exactly as it was; a new one gets none of that.
func TestWorldDefaults(t *testing.T) {
	cases := []struct {
		label, code string
		custom      bool
	}{
		{"تومان", "IRT", false},
		{"", "IRT", false},
		{"ریال", "IRR", false},
		{"هزار تومان", LegacyCurrency, true}, // prices in thousands: kept as written
	}
	for _, c := range cases {
		st := openTest(t)
		st.UpsertAdmin("boss", "hash")
		if c.label != "" {
			st.SetSetting("bill_currency", c.label)
		}
		o := &Order{Code: "A1B2C3", Token: "tok-" + c.code, Kind: OrderNew, Amount: 150000, Method: PayCard, Status: OrderPaid}
		if err := st.CreateOrder(o); err != nil {
			t.Fatal(err)
		}
		// make it look like a panel from before: no prefs column, no currency on its orders
		st.DB.Exec(`ALTER TABLE admins DROP COLUMN prefs`)
		st.DB.Exec(`UPDATE orders SET currency=''`)
		st.DB.Exec(`DELETE FROM settings WHERE key IN ('panel_lang','user_lang','default_tz','bill_currency_code','bill_currencies','bill_custom_currencies')`)
		if err := st.migrate(); err != nil {
			t.Fatal(err)
		}
		for k, want := range map[string]string{SettingPanelLang: "fa", SettingUserLang: "fa", SettingDefaultTZ: "Asia/Tehran", SettingBaseCurrency: c.code, SettingCurrencies: c.code} {
			if got := st.GetSetting(k, "?"); got != want {
				t.Errorf("label %q: %s = %q, want %q", c.label, k, got, want)
			}
		}
		if got, _ := st.OrderByID(o.ID); got.Currency != c.code || got.Amount != 150000 {
			t.Errorf("label %q: the old order is %d %q", c.label, got.Amount, got.Currency)
		}
		var custom []map[string]any
		json.Unmarshal([]byte(st.GetSetting(SettingCustomCurrencies, "[]")), &custom)
		if c.custom && (len(custom) != 1 || custom[0]["symbol"] != c.label || custom[0]["decimals"] != float64(0)) {
			t.Errorf("label %q: custom currency %v", c.label, custom)
		}
		// the second start changes nothing
		st.SetSetting(SettingUserLang, "")
		if err := st.migrate(); err != nil || st.GetSetting(SettingUserLang, "?") != "" {
			t.Errorf("label %q: the defaults ran again", c.label)
		}
	}

	// a new panel: no admins when it first starts, so nothing is set for Iran
	st := openTest(t)
	st.UpsertAdmin("owner", "hash")
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{SettingPanelLang, SettingUserLang, SettingDefaultTZ, SettingBaseCurrency} {
		if v := st.GetSetting(k, ""); v != "" {
			t.Errorf("a new panel got %s = %q", k, v)
		}
	}
}

// A user's language, time zone and countries are saved, read back and edited
// each in its own column; an owner's edit never touches the country the user
// was last seen in (only SetUserRegionSeen writes it).
func TestUserLanguageAndCountry(t *testing.T) {
	st := openTest(t)
	u := &User{Name: "a", UUID: "1", Password: "p", SubToken: "ta-0123456789", Enabled: true,
		Lang: "ru", TZ: "Europe/Moscow", Region: "RU", RegionSeen: "IR"}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}
	got, err := st.UserByName("a")
	if err != nil {
		t.Fatal(err)
	}
	if got.Lang != "ru" || got.TZ != "Europe/Moscow" || got.Region != "RU" || got.RegionSeen != "IR" {
		t.Fatalf("saved: lang %q tz %q region %q seen %q", got.Lang, got.TZ, got.Region, got.RegionSeen)
	}
	got.Lang, got.TZ, got.Region, got.RegionSeen = "zh", "Asia/Shanghai", "CN", "TR"
	if err := st.UpdateUser(got); err != nil {
		t.Fatal(err)
	}
	again, _ := st.UserByName("a")
	if again.Lang != "zh" || again.TZ != "Asia/Shanghai" || again.Region != "CN" || again.RegionSeen != "IR" {
		t.Fatalf("edited: lang %q tz %q region %q seen %q", again.Lang, again.TZ, again.Region, again.RegionSeen)
	}
}
