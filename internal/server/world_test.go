package server

import (
	"net/http/httptest"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// A new panel starts in its owner's language: the panel and the Telegram bot
// speak it, the shop sells in that country's money and users' dates are in
// the owner's time zone. Without a language picked, the browser's; anything
// already set stays.
func TestWorldStart(t *testing.T) {
	start := func(lang, tz, accept string, before map[string]string) *store.Store {
		st, err := store.Open(pgtest.DSN(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		for k, v := range before {
			st.SetSetting(k, v)
		}
		r := httptest.NewRequest("POST", "/setup", nil)
		r.Header.Set("Accept-Language", accept)
		(&Server{Home: t.TempDir(), Version: "test", St: st}).worldStart(lang, tz, r)
		return st
	}
	check := func(st *store.Store, want map[string]string) {
		t.Helper()
		for k, v := range want {
			if got := st.GetSetting(k, ""); got != v {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
	}

	st := start("zh", "Asia/Shanghai", "en-US", nil)
	check(st, map[string]string{store.SettingPanelLang: "zh", "tg_lang": "zh", store.SettingBaseCurrency: "CNY", store.SettingDefaultTZ: "Asia/Shanghai"})

	st = start("", "Not/AZone", "ru-RU,ru;q=0.9,en;q=0.5", nil)
	check(st, map[string]string{store.SettingPanelLang: "ru", "tg_lang": "ru", store.SettingBaseCurrency: "RUB", store.SettingDefaultTZ: ""})

	st = start("tr", "Europe/Istanbul", "", map[string]string{"tg_lang": "fa", store.SettingDefaultTZ: "Asia/Tehran"})
	check(st, map[string]string{store.SettingPanelLang: "tr", "tg_lang": "fa", store.SettingDefaultTZ: "Asia/Tehran"})
}
