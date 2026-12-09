package protocol

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/i18n"
)

// Every language marked complete has every preset text, with the same
// values and markup, in its own letters.
func TestPresetTranslations(t *testing.T) {
	src := presetTexts()
	if len(src) < 40 {
		t.Fatalf("only %d texts: the list is broken", len(src))
	}
	for _, l := range i18n.All {
		if l.Code == "fa" || l.Code == "en" {
			continue
		}
		m := presetMore[l.Code]
		missing := 0
		for en := range src {
			v, ok := m[en]
			if !ok {
				if i18n.KeptAsIs(en) { // a name, the same in every language
					continue
				}
				missing++
				if l.Complete {
					t.Errorf("%s: no translation of %q", l.Code, en)
				}
				continue
			}
			if p := l.CheckText(en, v); p != "" {
				t.Errorf("%s: %q: %s (%q)", l.Code, en, p, v)
			}
		}
		for en := range m {
			if !src[en] {
				t.Errorf("%s: %q is not a preset text (changed, or a typo)", l.Code, en)
			}
		}
		t.Logf("%s: %d of %d preset texts", l.Code, len(src)-missing, len(src))
	}
}
