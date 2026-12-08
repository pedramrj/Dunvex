package server

// Languages, calendars and time zones on the panel's side: the admin's own
// choice kept on the account, and the language the panel opens in before
// anyone has chosen one.

import (
	"net/http"
	"strings"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/i18n"
	"github.com/pedramrj/dunvex/internal/store"
)

// updatePrefs saves the admin's language, calendar or time zone; a field
// left out keeps its value.
func (s *Server) updatePrefs(w http.ResponseWriter, r *http.Request) {
	a := adminOf(r)
	var in struct {
		Lang     *string `json:"lang"`
		Calendar *string `json:"calendar"`
		TZ       *string `json:"tz"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	p := a.Prefs
	if in.Lang != nil {
		l := i18n.Normalize(*in.Lang)
		if l == "" && *in.Lang != "" {
			fail(w, 400, "unknown language")
			return
		}
		p.Lang = l
	}
	if in.Calendar != nil {
		switch *in.Calendar {
		case "", i18n.Persian, i18n.Gregory, i18n.Hijri:
			p.Calendar = *in.Calendar
		default:
			fail(w, 400, "unknown calendar")
			return
		}
	}
	if in.TZ != nil {
		if !i18n.ValidZone(*in.TZ) {
			fail(w, 400, "unknown time zone")
			return
		}
		p.TZ = *in.TZ
	}
	if err := s.St.SetAdminPrefs(a.ID, p); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

// panelLang is the language the panel opens in for a browser that has not
// chosen one: the owner's setting, else the one the browser asks for first.
func (s *Server) panelLang(r *http.Request) string {
	if l := i18n.Normalize(s.St.GetSetting(store.SettingPanelLang, "")); l != "" {
		return l
	}
	return i18n.FromAccept(r.Header.Get("Accept-Language"))
}

// withPageLang writes the language and its direction into the panel's page,
// so it does not flash the wrong way round before the script runs.
func withPageLang(html, lang string) string {
	l := i18n.MustGet(lang)
	if lang == "" {
		l = i18n.MustGet(i18n.Source)
	}
	return strings.Replace(html, `<html lang="fa" dir="rtl">`, `<html lang="`+l.Code+`" dir="`+l.Dir()+`">`, 1)
}

// worldStart sets a new panel up in its owner's language: the panel and the
// Telegram bot speak it, its shop sells in that country's money, and users'
// dates are in the owner's time zone. Anything already set stays.
func (s *Server) worldStart(lang, tz string, r *http.Request) {
	l := i18n.Normalize(lang)
	if l == "" {
		l = i18n.FromAccept(r.Header.Get("Accept-Language"))
	}
	keep := func(k, v string) {
		if v != "" && s.St.GetSetting(k, "") == "" {
			s.St.SetSetting(k, v)
		}
	}
	if l != "" {
		keep(store.SettingPanelLang, l)
		keep("tg_lang", l)
	}
	keep(store.SettingBaseCurrency, billing.BaseForLang(l))
	if tz != "" && i18n.ValidZone(tz) {
		keep(store.SettingDefaultTZ, tz)
	}
}
