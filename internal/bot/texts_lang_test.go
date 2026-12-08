package bot

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/i18n"
)

// Every language marked complete has every message of the bot, with the
// same values and markup, in its own letters.
func TestBotTranslations(t *testing.T) {
	en := texts["en"]
	if len(en) < 100 {
		t.Fatalf("only %d English messages: the table is broken", len(en))
	}
	for k := range texts["fa"] {
		if _, ok := en[k]; !ok {
			t.Errorf("%s is in Persian but not in English", k)
		}
	}
	for _, l := range i18n.All {
		if l.Code == "fa" || l.Code == "en" {
			continue
		}
		m := texts[l.Code]
		missing := 0
		for k, src := range en {
			v, ok := m[k]
			if !ok {
				missing++
				if l.Complete {
					t.Errorf("%s: no %s (%q)", l.Code, k, src)
				}
				continue
			}
			if p := l.CheckText(src, v); p != "" {
				t.Errorf("%s: %s: %s (%q)", l.Code, k, p, v)
			}
		}
		for k := range m {
			if _, ok := en[k]; !ok {
				t.Errorf("%s: %s is not a message of the bot (removed, or a typo)", l.Code, k)
			}
		}
		t.Logf("%s: %d of %d messages", l.Code, len(en)-missing, len(en))
	}
}
