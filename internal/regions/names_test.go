package regions

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/i18n"
)

// Every profile is named in every language the users' pages and the
// emergency pack speak, so no page shows a country in English by mistake.
func TestNames(t *testing.T) {
	for _, p := range All() {
		for _, l := range i18n.All {
			if l.Code == "fa" || l.Code == "en" {
				continue
			}
			if names[p.Code][l.Code] == "" {
				t.Errorf("%s has no name in %s", p.Code, l.Code)
			}
		}
	}
	for code := range names {
		if Get(code) == nil {
			t.Errorf("names has %s, which has no profile", code)
		}
	}
}
