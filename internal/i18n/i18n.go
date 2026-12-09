// Package i18n is the list of languages Dunvex speaks and what each one needs
// to be written well: its name in itself, its direction, its digits and
// separators, its calendars, and the dates and numbers written its way. The
// panel keeps the same list in web/src/lib/langs.ts; a test checks that the
// two agree.
//
// Every page Dunvex writes on the server (the subscription page, the shop,
// the bot, the emergency pack) picks its language here, so a language added
// to All reaches all of them, and the tests of each one fail until its texts
// are there.
package i18n

import (
	"sort"
	"strconv"
	"strings"
)

// Lang is one language.
type Lang struct {
	Code    string `json:"code"`    // ISO 639-1: fa, en, zh…
	Name    string `json:"name"`    // in itself, as a language picker shows it
	English string `json:"english"` // in English
	RTL     bool   `json:"rtl"`
	Script  string `json:"script"` // ISO 15924 of its letters: Arab, Latn, Hans, Cyrl, Mymr
	Tag     string `json:"tag"`    // BCP 47, for the browser's formats
	// Numerals is the numbering system its numbers are written in (CLDR's
	// default for the language): latn, arabext (Persian), arab
	// (Arabic-Indic) or mymr (Myanmar).
	Numerals string `json:"numerals"`
	// Calendars it can show dates in, the default first: persian, gregory,
	// islamic-civil (the tabular Hijri calendar, the same in every browser).
	Calendars []string `json:"calendars"`
	// Wave is when it came: 0 for the first two, then 1, 2…
	Wave int `json:"wave"`
	// Complete: every text of every surface is in this language. A language
	// still being translated falls back to English where a text is missing,
	// and says so in the picker.
	Complete bool `json:"complete"`
	// Reviewed: a native speaker has checked the translation. Until then the
	// picker marks it "needs a native speaker's review" (docs/LANGUAGES.md).
	Reviewed bool `json:"reviewed"`
}

// The calendars.
const (
	Persian  = "persian"
	Gregory  = "gregory"
	Hijri    = "islamic-civil"
	Source   = "en" // the language every other one falls back to
	Original = "fa" // the panel's first language, the default of an existing panel
)

// All is every language, in the order a picker lists them.
var All = []Lang{
	{Code: "fa", Name: "فارسی", English: "Persian", RTL: true, Script: "Arab", Tag: "fa-IR", Numerals: "arabext",
		Calendars: []string{Persian, Gregory}, Complete: true, Reviewed: true},
	{Code: "en", Name: "English", English: "English", Script: "Latn", Tag: "en-GB", Numerals: "latn",
		Calendars: []string{Gregory}, Complete: true, Reviewed: true},
	{Code: "zh", Name: "简体中文", English: "Chinese (Simplified)", Script: "Hans", Tag: "zh-CN", Numerals: "latn",
		Calendars: []string{Gregory}, Wave: 1, Complete: true},
	{Code: "ru", Name: "Русский", English: "Russian", Script: "Cyrl", Tag: "ru-RU", Numerals: "latn",
		Calendars: []string{Gregory}, Wave: 1, Complete: true},
	{Code: "ar", Name: "العربية", English: "Arabic", RTL: true, Script: "Arab", Tag: "ar", Numerals: "arab",
		Calendars: []string{Gregory, Hijri}, Wave: 1, Complete: true},
	{Code: "tr", Name: "Türkçe", English: "Turkish", Script: "Latn", Tag: "tr-TR", Numerals: "latn",
		Calendars: []string{Gregory}, Wave: 1, Complete: true},
	{Code: "ur", Name: "اردو", English: "Urdu", RTL: true, Script: "Arab", Tag: "ur-PK", Numerals: "latn",
		Calendars: []string{Gregory}, Wave: 2},
	{Code: "my", Name: "မြန်မာ", English: "Burmese", Script: "Mymr", Tag: "my-MM", Numerals: "mymr",
		Calendars: []string{Gregory}, Wave: 2},
	{Code: "tk", Name: "Türkmen dili", English: "Turkmen", Script: "Latn", Tag: "tk-TM", Numerals: "latn",
		Calendars: []string{Gregory}, Wave: 2},
}

// Codes lists every language code in order.
func Codes() []string {
	out := make([]string, len(All))
	for i, l := range All {
		out[i] = l.Code
	}
	return out
}

// Get finds a language by its code ("ar", "AR", "ar-SA" and "ar_EG" all find
// Arabic).
func Get(code string) (Lang, bool) {
	c := Normalize(code)
	for _, l := range All {
		if l.Code == c {
			return l, true
		}
	}
	return Lang{}, false
}

// MustGet is Get, falling back to English for an unknown code.
func MustGet(code string) Lang {
	if l, ok := Get(code); ok {
		return l
	}
	l, _ := Get(Source)
	return l
}

// Normalize turns a BCP 47 tag into one of the codes, or "" when Dunvex does
// not speak it. Chinese in the traditional script is not Simplified Chinese:
// it is left out rather than shown in a script its reader did not ask for.
func Normalize(tag string) string {
	t := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(tag, "_", "-")))
	if t == "" {
		return ""
	}
	base, rest, _ := strings.Cut(t, "-")
	switch base {
	case "zh":
		for _, p := range strings.Split(rest, "-") {
			switch p {
			case "hant", "tw", "hk", "mo":
				return ""
			}
		}
		return "zh"
	case "prs": // Dari is written the Persian way
		return "fa"
	}
	for _, l := range All {
		if l.Code == base {
			return base
		}
	}
	return ""
}

// FromAccept picks the language a browser asks for first (Accept-Language),
// or "" when it asks for none Dunvex speaks.
func FromAccept(header string) string {
	type pref struct {
		code string
		q    float64
		i    int
	}
	var prefs []pref
	for i, part := range strings.Split(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		if c := Normalize(tag); c != "" && q > 0 {
			prefs = append(prefs, pref{c, q, i})
		}
	}
	sort.SliceStable(prefs, func(a, b int) bool { return prefs[a].q > prefs[b].q })
	if len(prefs) == 0 {
		return ""
	}
	return prefs[0].code
}

// countryLang is the language a country's people most often read, of the
// ones Dunvex speaks.
var countryLang = map[string]string{
	"IR": "fa", "AF": "fa",
	"CN": "zh", "SG": "zh",
	"RU": "ru", "BY": "ru", "KZ": "ru", "KG": "ru", "TJ": "ru", "UZ": "ru", "AM": "ru", "AZ": "ru",
	"TM": "tk",
	"TR": "tr",
	"PK": "ur",
	"MM": "my",
	"SA": "ar", "AE": "ar", "EG": "ar", "IQ": "ar", "SY": "ar", "JO": "ar", "LB": "ar", "KW": "ar", "QA": "ar",
	"BH": "ar", "OM": "ar", "YE": "ar", "LY": "ar", "DZ": "ar", "MA": "ar", "TN": "ar", "SD": "ar", "PS": "ar",
}

// ForCountry is the language for people in a country (ISO 3166 alpha-2),
// English when none of Dunvex's languages is theirs.
func ForCountry(cc string) string {
	if c, ok := countryLang[strings.ToUpper(strings.TrimSpace(cc))]; ok {
		return c
	}
	return Source
}

// HasCalendar reports whether the language can show dates in cal.
func (l Lang) HasCalendar(cal string) bool {
	for _, c := range l.Calendars {
		if c == cal {
			return true
		}
	}
	return false
}

// Calendar is cal when the language has it, else the language's default.
func (l Lang) Calendar(cal string) string {
	if l.HasCalendar(cal) {
		return cal
	}
	if len(l.Calendars) > 0 {
		return l.Calendars[0]
	}
	return Gregory
}

// Dir is "rtl" or "ltr".
func (l Lang) Dir() string {
	if l.RTL {
		return "rtl"
	}
	return "ltr"
}
