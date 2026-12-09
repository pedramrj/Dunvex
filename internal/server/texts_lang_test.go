package server

import (
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/i18n"
)

// userTexts are every sentence users read on their page, in the shop and in
// the emergency pack, in English, under the keys their translations use.
func userTexts() map[string]string {
	src := map[string]string{}
	add := func(table string, m map[string][2]string) {
		for k, v := range m {
			if strings.TrimSpace(v[1]) != "" {
				src[table+"."+k] = v[1]
			}
		}
	}
	add("page", pageText)
	add("shop", shopText)
	add("pack", packText)
	add("kind", kindLabel)
	for k, v := range methodText {
		if v[1].Name != "" {
			src["method."+k+".name"] = v[1].Name
		}
		if v[1].Note != "" {
			src["method."+k+".note"] = v[1].Note
		}
	}
	for k, v := range statusText {
		src["status."+k] = v[1]
	}
	for _, a := range subApps {
		if a.Note[1] != "" {
			src["app."+a.ID+".note"] = a.Note[1]
		}
		if a.Form[1] != "" {
			src["app."+a.ID+".form"] = a.Form[1]
		}
	}
	return src
}

// counted are the pack's sentences with a number, which each language
// writes in every plural form it has (pack.nLines_one, _few…).
var counted = []string{"nLines"}

// Every language marked complete has every sentence users read, with the
// same values and markup, in its own letters. Every other language has at
// least the whole emergency pack: it is what users have when nothing else
// loads.
func TestUserTextTranslations(t *testing.T) {
	src := userTexts()
	for _, c := range counted {
		delete(src, "pack."+c) // translated in its plural forms below
	}
	if len(src) < 400 {
		t.Fatalf("only %d sentences: the list is broken", len(src))
	}
	for _, l := range i18n.All {
		if l.Code == "fa" || l.Code == "en" {
			continue
		}
		m := moreText[l.Code]
		missing := 0
		for k, en := range src {
			v, ok := m[k]
			if !ok {
				if i18n.KeptAsIs(en) { // a name, the same in every language
					continue
				}
				missing++
				if l.Complete || strings.HasPrefix(k, "pack.") {
					t.Errorf("%s: no %s (%q)", l.Code, k, en)
				}
				continue
			}
			if p := l.CheckText(en, v); p != "" && !(p == "empty" && splitKey(k)) {
				t.Errorf("%s: %s: %s (%q)", l.Code, k, p, v)
			}
		}
		for _, c := range counted {
			for _, form := range l.PluralForms() {
				k := "pack." + c + "_" + form
				v, ok := m[k]
				if !ok {
					t.Errorf("%s: no %s", l.Code, k) // a pack sentence: every language has it
					continue
				}
				en := packText[c][1]
				if l.Exact(form) && !strings.Contains(v, "{n}") {
					en = strings.Replace(en, "{n}", "", 1) // the number said in words
				}
				if p := l.CheckText(en, v); p != "" {
					t.Errorf("%s: %s: %s (%q)", l.Code, k, p, v)
				}
			}
		}
	next:
		for k := range m {
			if _, ok := src[k]; ok {
				continue
			}
			for _, c := range counted {
				if strings.HasPrefix(k, "pack."+c+"_") {
					continue next
				}
			}
			t.Errorf("%s: %s is not a sentence users read (removed, or a typo)", l.Code, k)
		}
		t.Logf("%s: %d of %d sentences", l.Code, len(src)-missing, len(src))
	}
}

// splitKey is a sentence split around a value ("pausedA", "pausedB"): in
// another word order one of its halves is rightly empty.
func splitKey(k string) bool {
	return strings.HasSuffix(k, "A") || strings.HasSuffix(k, "B")
}

// A page sentence a right-to-left language lacks shows in English isolated
// left to right, so its punctuation stays in place; a translated sentence,
// Persian and the left-to-right languages are left as they are.
func TestPageFallbackIsolated(t *testing.T) {
	const lri, pdi = "\u2066", "\u2069"
	var missing string
	for k := range pageText {
		if _, ok := moreText["ur"]["page."+k]; !ok && pageText[k][1] != "" {
			missing = k
			break
		}
	}
	if missing == "" {
		t.Skip("Urdu has every page sentence")
	}
	en := pageText[missing][1]
	if got := (pageLang{c: "ur"}).texts()[missing]; got != lri+en+pdi {
		t.Errorf("ur %s = %q, want %q isolated", missing, got, en)
	}
	if got := (pageLang{c: "ur"}).t(missing); got != en {
		t.Errorf("ur t(%s) = %q: only the page's own table is isolated", missing, got)
	}
	for _, c := range []string{"fa", "en", "ar", "my", "tk"} {
		for k, v := range (pageLang{c: c}).texts() {
			if strings.Contains(v, lri) {
				t.Errorf("%s %s isolated: %q", c, k, v)
			}
		}
	}
	for k, v := range (pageLang{c: "ur"}).shopTexts() {
		if _, ok := moreText["ur"]["shop."+k]; !ok && shopText[k][1] != "" && v != lri+shopText[k][1]+pdi {
			t.Errorf("ur shop %s = %q, want the English isolated", k, v)
		}
	}
}
