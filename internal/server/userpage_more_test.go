package server

import (
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// TestWorldIn: the page's map carries only its region's coastlines, small
// enough for a slow mobile network, and path data a browser can draw.
func TestWorldIn(t *testing.T) {
	tx, ty := neXY(51.4, 35.7)
	fx, fy := neXY(8.7, 50.1)
	r := routeClip([]wpt{{tx, ty}, {fx, fy}})
	if r[0] > fx || r[2] < tx || r[1] > fy || r[3] < ty {
		t.Fatalf("the region %v leaves out a route's end", r)
	}
	if r[2]-r[0] < 160 || r[3]-r[1] < r[2]-r[0]-20 {
		t.Errorf("the region should be at least 160 wide and about square: %v", r)
	}
	land, borders := worldIn(r)
	t.Logf("region %v: land %d bytes, borders %d bytes", r, len(land), len(borders))
	if len(land) < 1000 || len(land)+len(borders) > 48_000 {
		t.Errorf("land %d + borders %d bytes", len(land), len(borders))
	}
	if strings.Trim(land, "Ml0123456789.,- z") != "" || strings.Count(land, "M") != strings.Count(land, "z") {
		t.Errorf("land is not closed M/l rings: %.80s", land)
	}
	if strings.Contains(borders, "z") || !strings.HasPrefix(borders, "M") {
		t.Errorf("borders should be open lines: %.80s", borders)
	}
	if again, _ := worldIn(r); again != land {
		t.Errorf("the same region should give the same land")
	}
	// a lone point still gets its surroundings
	if r := routeClip([]wpt{{tx, ty}}); r[2]-r[0] < 160 {
		t.Errorf("lone point: %v", r)
	}
}

func TestTenths(t *testing.T) {
	for v, want := range map[int]string{0: "0", 12: "1.2", -3: "-.3", 40: "4", -10: "-1", 5: ".5", 1234: "123.4"} {
		if got := tenths(v); got != want {
			t.Errorf("tenths(%d) = %q, want %q", v, got, want)
		}
	}
}

func TestLinkAddr(t *testing.T) {
	cases := map[string][2]string{
		"vless://uuid@de.example.com:8443?security=reality#Frankfurt":  {"de.example.com", "8443"},
		"trojan://pw@1.2.3.4:443?sni=x#a":                              {"1.2.3.4", "443"},
		"vmess://eyJhZGQiOiJ2bS5leGFtcGxlLmNvbSIsInBvcnQiOiIyMDUzIn0=": {"vm.example.com", "2053"},
		"hysteria2://pw@[2001:db8::1]:9443?sni=x#h":                    {"2001:db8::1", "9443"},
		"not a link": {"", ""},
	}
	for link, want := range cases {
		if h, p := linkAddr(link); h != want[0] || p != want[1] {
			t.Errorf("linkAddr(%q) = %q %q, want %q %q", link, h, p, want[0], want[1])
		}
	}
}

// TestTagRepeats: cards with the same name say what tells them apart; unique
// names say nothing more.
func TestTagRepeats(t *testing.T) {
	lines := []pageLine{{Name: "DE · gRPC"}, {Name: "DE · gRPC"}, {Name: "Solo"}}
	entries := []ConfigEntry{{Link: "vless://u@de.example.com:443#a"}, {Link: "vless://u@de.example.com:2053#b"}, {Link: "vless://u@x.example.com:443#c"}}
	tagRepeats(lines, entries)
	if lines[0].Tag != ":443" || lines[1].Tag != ":2053" || lines[2].Tag != "" {
		t.Errorf("by port: %q %q %q", lines[0].Tag, lines[1].Tag, lines[2].Tag)
	}
	lines = []pageLine{{Name: "X"}, {Name: "X"}}
	entries = []ConfigEntry{{Link: "vless://u@a.example.com:443#a"}, {Link: "vless://u@b.example.com:443#b"}}
	tagRepeats(lines, entries)
	if lines[0].Tag != "a.example.com" || lines[1].Tag != "b.example.com" {
		t.Errorf("by address: %q %q", lines[0].Tag, lines[1].Tag)
	}
	lines = []pageLine{{Name: "Y", Relay: "Tehran"}, {Name: "Y"}}
	entries = []ConfigEntry{{Link: "vless://u@a.example.com:443#a"}, {Link: "vless://u@a.example.com:443#b"}}
	tagRepeats(lines, entries)
	if lines[0].Tag != "Tehran" || lines[1].Tag != ":443" {
		t.Errorf("by relay: %q %q", lines[0].Tag, lines[1].Tag)
	}
}

func TestPageEnding(t *testing.T) {
	now := time.Now().Unix()
	gb := int64(1 << 30)
	cases := []struct {
		u    store.User
		want bool
	}{
		{store.User{ExpireAt: now + 2*86400}, true},
		{store.User{ExpireAt: now + 9*86400, DataLimit: 60 * gb, UsedDown: 30 * gb}, false},
		{store.User{DataLimit: 60 * gb, UsedDown: 55 * gb}, true},
		{store.User{}, false},
		{store.User{ExpireAt: now - 86400}, false}, // ended: the cut states say so
	}
	for i, c := range cases {
		if got := pageEnding(&c.u, now); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}

func TestCityName(t *testing.T) {
	fa := pageLang{}
	for in, want := range map[string]string{"Tehrān": "تهران", "Eşfahān": "اصفهان", "Bandar ‘Abbās": "بندرعباس",
		"Shahr-e Kord": "شهرکرد", "Frankfurt am Main": "فرانکفورت", "Nowhere": ""} {
		if got := fa.cityName(in); got != want {
			t.Errorf("cityName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := (pageLang{en: true}).cityName("Tehrān"); got != "Tehrān" {
		t.Errorf("the English page keeps the data's name: %q", got)
	}
}

func TestOperatorName(t *testing.T) {
	fa, en := pageLang{}, pageLang{en: true}
	cases := []struct {
		asn  uint32
		org  string
		l    pageLang
		want string
	}{
		{44244, "Iran Cell Service and Communication Company", fa, "ایرانسل"},
		{44244, "", en, "Irancell"},
		{202468, "Noyan Abr Arvan Co. ( Private Joint Stock)", fa, "ابر آروان"},
		{1, "Noyan Abr Arvan Co. ( Private Joint Stock)", fa, "Noyan Abr Arvan"},
		{2, "Example Networks Ltd.", en, "Example Networks"},
		{3, "", fa, ""},
	}
	for _, c := range cases {
		if got := operatorName(c.asn, c.org, c.l); got != c.want {
			t.Errorf("operatorName(%d, %q) = %q, want %q", c.asn, c.org, got, c.want)
		}
	}
}
