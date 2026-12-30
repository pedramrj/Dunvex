package server

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// Each profile read the way its app reads it, and asked one thing: can a
// question for a foreign name, port 53, port 853 or IPv6 leave outside the VPN?

// leakServer serves users in Iran, Russia and China, each country with a list
// of sites and addresses of its own, over one line whose server has a name.
func leakServer(t *testing.T) (*Server, map[string]*store.User) {
	t.Helper()
	srv, st := iranServer(t)
	bin := filepath.Join(srv.Home, "bin")
	os.MkdirAll(bin, 0o755)
	geodata.WriteSite(filepath.Join(bin, "geosite.dat"), map[string][]geodata.Domain{
		"category-ir": {{Kind: geodata.Suffix, Value: "aparat.com"}},
		"category-ru": {{Kind: geodata.Suffix, Value: "vk.com"}},
		"cn":          {{Kind: geodata.Suffix, Value: "baidu.com"}},
	})
	geodata.WriteIP(filepath.Join(bin, "geoip.dat"), map[string][]string{"ir": {"2.144.0.0/14"}, "ru": {"5.8.0.0/16"}, "cn": {"1.0.1.0/24", "223.5.5.0/24", "1.12.12.0/24"}})
	srv.Mgr = engine.NewManager(st, bin, filepath.Join(srv.Home, "run"), func() protocol.Env { return srv.Env() })
	st.SetSetting("host", "vpn.example.com")
	st.SetSetting(regions.ServedKey, "IR,CN,RU")
	p := protocol.Get("vless-reality-universal") // the one that every kind of app opens
	if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 8443, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	users := map[string]*store.User{}
	for _, cc := range []string{"IR", "RU", "CN"} {
		u := &store.User{Name: "u" + cc, UUID: util.UUID(), Password: cc + "-pass-0123456789", SubToken: cc + "-token-0123456789", Enabled: true, ResetPeriod: "none", Region: cc}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		users[cc] = u
	}
	return srv, users
}

// reqAs is a subscription request from the app with this User-Agent.
func reqAs(ua string) *http.Request {
	r := httptest.NewRequest("GET", "/sub/x", nil)
	r.Header.Set("User-Agent", ua)
	return r
}

// domesticSite is a site on each country's own list.
var domesticSite = map[string]string{"IR": "www.aparat.com", "RU": "m.vk.com", "CN": "www.baidu.com"}

// ------------------------------------------------------------------- Clash

// clashView is a Clash profile as a core reads it.
type clashView struct {
	core  string // "mihomo", "stash" or "old" (a Clash that routes no DNS)
	dns   map[string][]string
	rules []string
}

func readClash(t *testing.T, core, profile string) clashView {
	t.Helper()
	v := clashView{core: core, dns: map[string][]string{}}
	part := ""
	for _, l := range strings.Split(profile, "\n") {
		switch {
		case l == "":
		case l[0] != ' ':
			part, _, _ = strings.Cut(l, ":")
		case part == "rules":
			v.rules = append(v.rules, strings.TrimPrefix(l, "  - "))
		case part == "dns":
			k, val, _ := strings.Cut(strings.TrimSpace(l), ": ")
			for _, x := range strings.Split(strings.Trim(val, "[]"), ", ") {
				v.dns[strings.Trim(k, `"`)] = append(v.dns[strings.Trim(k, `"`)], strings.Trim(x, `"`))
			}
		}
	}
	if len(v.rules) == 0 || len(v.dns["nameserver"]) == 0 {
		t.Fatalf("not a profile:\n%s", profile)
	}
	return v
}

// geoOf is the country of the addresses these tests use.
func geoOf(ip string) string {
	switch {
	case strings.HasPrefix(ip, "223.5.5."), strings.HasPrefix(ip, "1.12.12."), strings.HasPrefix(ip, "1.0.1."):
		return "CN"
	case strings.HasPrefix(ip, "2.144."):
		return "IR"
	case strings.HasPrefix(ip, "5.8."):
		return "RU"
	}
	return "US"
}

// route walks the rules for a name or an address, as every Clash does: where
// it goes, and whether an address rule had the name looked up on the way.
func (v clashView) route(host string) (target string, looked bool) {
	_, err := netip.ParseAddr(host)
	isIP := err == nil
	for _, r := range v.rules {
		f := strings.Split(r, ",")
		noResolve := slices.Contains(f, "no-resolve")
		switch f[0] {
		case "MATCH":
			return f[1], looked
		case "DOMAIN-SUFFIX":
			if !isIP && (host == f[1] || strings.HasSuffix(host, "."+f[1])) {
				return f[2], looked
			}
		case "DOMAIN":
			if host == f[1] {
				return f[2], looked
			}
		case "GEOIP", "IP-CIDR":
			if !isIP {
				if noResolve {
					continue
				}
				looked = true // a foreign name: its address is in none of the lists
				continue
			}
			if f[0] == "GEOIP" && geoOf(host) == f[1] {
				return f[2], looked
			}
		}
	}
	return "", looked
}

// ask is where a question for name goes: the resolvers, each with how it is
// reached. why is what the core needs the address for: "rule" and "udp" (a UDP
// or QUIC connection through the VPN), "direct" (a site opened directly) or
// "server" (the VPN server's own name).
func (v clashView) ask(name, why string) (out []string) {
	list, routed := v.dns["nameserver"], v.core == "mihomo" && slices.Contains(v.dns["respect-rules"], "true") || v.core == "stash" && slices.Contains(v.dns["follow-rule"], "true")
	switch {
	case why == "server" && v.core != "old" && len(v.dns["proxy-server-nameserver"]) > 0:
		list, routed = v.dns["proxy-server-nameserver"], false
	case why == "direct" && v.core == "mihomo" && len(v.dns["direct-nameserver"]) > 0:
		list, routed = v.dns["direct-nameserver"], false
	case v.core == "stash" && strings.HasSuffix(name, "baidu.com") && len(v.dns["geosite:cn"]) > 0:
		list = v.dns["geosite:cn"]
	}
	for _, s := range list {
		ip := strings.TrimSuffix(strings.TrimPrefix(s, "https://"), "/dns-query")
		how := "DIRECT"
		if routed {
			how, _ = v.route(ip)
		}
		out = append(out, ip+" "+how)
	}
	return out
}

// In a Clash profile the VPN carries the questions for foreign names, a
// country's own sites and the server's name are asked directly, and nothing
// foreign ever reaches a Chinese resolver.
func TestClashAsksForeignNamesThroughTheVPN(t *testing.T) {
	srv, users := leakServer(t)
	readers := map[string]string{
		"clash.meta": "mihomo", "mihomo/1.19.26": "mihomo", "clash-verge/v2.2.3": "mihomo", "FlClash/v0.8.80 clash-verge Platform/android": "mihomo",
		"ClashMetaForAndroid/2.11.6.Meta": "mihomo", "mihomo.party/v1.8.0 (clash.meta)": "mihomo", "ClashX Meta/v1.4.10": "mihomo",
		"Stash/3.6.0 Clash/1.9.0": "stash", "Stash/3.7.1 Clash/1.9.0": "stash", "Stash/4.3.0 Clash/1.9.0": "stash", "Stash/5.1.0 Clash/1.9.0": "stash",
	}
	const group = "🚀 Dunvex"
	for ua, core := range readers {
		for cc, u := range users {
			v := readClash(t, core, string(srv.clashProfile(reqAs(ua), u, time.Now().Unix())))
			to, looked := v.route("www.youtube.com")
			if to != group {
				t.Errorf("%s in %s: a foreign site goes to %s", ua, cc, to)
			}
			why := []string{"udp"}
			if looked {
				why = append(why, "rule")
			}
			for _, w := range why {
				for _, a := range v.ask("www.youtube.com", w) {
					if !strings.HasSuffix(a, " "+group) || geoOf(a) == "CN" {
						t.Errorf("%s in %s: a foreign name (%s) is asked at %s", ua, cc, w, a)
					}
				}
			}
			if to, _ := v.route(domesticSite[cc]); to != "DIRECT" {
				t.Errorf("%s in %s: %s goes to %s", ua, cc, domesticSite[cc], to)
			}
			for _, a := range v.ask(domesticSite[cc], "direct") {
				if cc == "CN" && (geoOf(a) != "CN" || !strings.HasSuffix(a, " DIRECT")) {
					t.Errorf("%s in China: a Chinese site is asked at %s: its CDN would answer with an address abroad", ua, a)
				}
			}
			for _, a := range v.ask("vpn.example.com", "server") {
				if !strings.HasSuffix(a, " DIRECT") {
					t.Errorf("%s in %s: the server's own name is asked at %s, through the line that needs it", ua, cc, a)
				}
				if cc == "CN" && geoOf(a) != "CN" {
					t.Errorf("%s in China: the server's name is asked at %s, which is blocked there", ua, a)
				}
			}
		}
	}
}

// A Clash that routes no DNS keeps the resolvers it could reach until now, and
// goes on finding a site of the country that is on no list by its address: a
// bank there may refuse everybody from abroad. It asks over HTTPS, so nobody on
// the way reads the names; in China the lists know the sites. Stash is one of them
// before iOS 3.6 and macOS 4.3 (the Mac went from 3.2 to 4.0): it would send
// its questions by the rules, the one for the server's own name with them.
func TestOldClashStillResolves(t *testing.T) {
	srv, users := leakServer(t)
	for _, ua := range []string{"ClashX/1.118.0", "ClashforWindows/0.20.39", "mihomo/1.18.1", "clash.meta/v1.16.0", "clash-verge/v1.3.8", "ClashMetaForAndroid/2.10.1.Meta", "",
		"Stash/2.7.1 Clash/1.11.0", "Stash/3.1.1 Clash/1.9.0", "Stash/3.5.2 Clash/1.9.0", "Stash/4.0.0 Clash/1.9.0", "Stash/4.2.1 Clash/1.9.0", "Stash", "Stash/beta Clash/1.9.0"} {
		for cc, u := range users {
			v := readClash(t, "old", string(srv.clashProfile(reqAs(ua), u, time.Now().Unix())))
			for _, k := range []string{"follow-rule", "respect-rules", "proxy-server-nameserver"} {
				if len(v.dns[k]) > 0 {
					t.Errorf("%q in %s: %s, which it has only half of", ua, cc, k)
				}
			}
			if _, looked := v.route("shop.example"); looked != (cc != "CN") {
				t.Errorf("%q in %s: the address of a site on no list is looked up for the country's rule: %v", ua, cc, looked)
			}
			for _, r := range v.dns["nameserver"] {
				if !strings.HasPrefix(r, "https://") {
					t.Errorf("%q in %s: names are asked at %s, for everybody on the way to read", ua, cc, r)
				}
			}
			for _, a := range v.ask("www.youtube.com", "udp") {
				if cc == "CN" && geoOf(a) != "CN" {
					t.Errorf("%q in China: names are asked at %s, which is blocked there", ua, a)
				}
			}
		}
	}
}

// With nothing to go through (a cut subscription) the only name asked is the
// renewal page's, and it is asked directly.
func TestCutClashAsksOnlyForTheRenewalPage(t *testing.T) {
	srv, users := leakServer(t)
	u := users["IR"]
	u.Enabled = false
	r := reqAs("clash.meta")
	r.Host = "panel.example.com"
	v := readClash(t, "mihomo", string(srv.clashProfile(r, u, time.Now().Unix())))
	if to, looked := v.route("www.youtube.com"); to != "🚀 Dunvex" || looked {
		t.Errorf("a foreign site: %s, looked up %v", to, looked)
	}
	for _, a := range v.ask("panel.example.com", "direct") {
		if !strings.HasSuffix(a, " DIRECT") {
			t.Errorf("the renewal page's name is asked at %s, and that way is closed", a)
		}
	}
}
