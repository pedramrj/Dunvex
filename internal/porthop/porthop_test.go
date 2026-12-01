package porthop

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"":              "0-0",
		"20000-50000":   "20000-50000",
		" 20000:50000":  "20000-50000",
		"30000 - 30100": "30000-30100",
	} {
		f, to, err := Parse(in)
		if err != nil || strings.Join([]string{itoa(f), itoa(to)}, "-") != want {
			t.Errorf("%q: %d %d %v", in, f, to, err)
		}
	}
	for _, bad := range []string{"abc", "80-90", "50000-20000", "20000-20005", "60000-70000", "1-x"} {
		if _, _, err := Parse(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestSplitRule(t *testing.T) {
	got := splitRule(`PREROUTING -p udp -m comment --comment "dunvex-hop" -j REDIRECT --to-ports 4444`)
	if len(got) != 11 || got[6] != "dunvex-hop" || got[10] != "4444" {
		t.Errorf("%q", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}
