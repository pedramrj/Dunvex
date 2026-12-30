package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
	"github.com/pedramrj/dunvex/internal/warp"
)

// routingSetup makes a manager whose Xray folder holds small site lists.
func routingSetup(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	geodata.WriteSite(filepath.Join(bin, "geosite.dat"), map[string][]geodata.Domain{
		"category-ir":      {{Kind: geodata.Suffix, Value: "aparat.com"}, {Kind: geodata.Full, Value: "www.digikala.com"}},
		"category-ads-all": {{Kind: geodata.Suffix, Value: "doubleclick.net"}, {Kind: geodata.Regex, Value: `^ad\d+\.x\.com$`}},
		"category-ai-!cn":  {{Kind: geodata.Suffix, Value: "chat.example"}, {Kind: geodata.Keyword, Value: "askme"}},
		"netflix":          {{Kind: geodata.Suffix, Value: "netflix.com"}},
	})
	geodata.WriteIP(filepath.Join(bin, "geoip.dat"), map[string][]string{"ir": {"2.144.0.0/14", "5.22.0.0/17"}, "private": {"10.0.0.0/8"}})
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.5"} })
	m.WarpClient = &warp.Client{Base: "http://127.0.0.1:1"} // never Cloudflare from a test
	return m, st
}

func fakeAccount() *warp.Account {
	priv, _ := util.WireGuardKeys()
	_, peer := util.WireGuardKeys()
	return &warp.Account{ID: "d", Token: "t", PrivateKey: priv, PeerKey: peer, AddressV4: "172.16.0.2", Endpoint: "162.159.192.1:2408", Reserved: []int{1, 2, 3}}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestRoutingDefaults(t *testing.T) {
	m, _ := routingSetup(t)
	rp := m.routePlan()
	rules, outs, ins, strategy := rp.xrayRouting(true, true)
	if strategy != "AsIs" || len(outs) != 2 || len(ins) != 0 || len(rules) != 2 {
		t.Fatalf("defaults: %s %s %s %s", strategy, js(rules), js(outs), js(ins))
	}
	if rp.useRouter() {
		t.Error("Mieru and TrustTunnel are sent through Xray without any rule")
	}
	srules, sets, eps, _, final, resolver, err := m.singboxRouting(rp, true)
	// sniff, BitTorrent, look the name up, private addresses
	if err != nil || len(sets) != 0 || len(eps) != 0 || final != "direct" || !resolver || len(srules) != 4 {
		t.Errorf("sing-box defaults: %v %s %s", err, js(srules), js(sets))
	}
}

func TestRoutingRules(t *testing.T) {
	m, st := routingSetup(t)
	routing.SaveAccount(st, fakeAccount())
	if _, err := routing.Save(st, routing.Settings{BlockAds: true, Domestic: routing.DomesticBlock, Warp: routing.WarpSites,
		WarpGroups: []string{"ai", "netflix"}, WarpDomains: []string{"x.example"}, BlockDomains: []string{"example.org"}, DirectDomains: []string{"bank.com"}}); err != nil {
		t.Fatal(err)
	}
	rp := m.routePlan()
	rules, outs, ins, strategy := rp.xrayRouting(false, true)
	all := js(rules)
	for _, want := range []string{
		`{"inboundTag":["warp-test"],"outboundTag":"warp"}`,
		`{"ip":["geoip:private"],"outboundTag":"block"}`,
		`{"domain":["geosite:category-ads-all","domain:example.org"],"outboundTag":"block"}`,
		`{"domain":["domain:bank.com"],"outboundTag":"direct"}`,
		`{"domain":["geosite:category-ir","domain:ir","domain:xn--mgba3a4f16a"],"outboundTag":"block"}`,
		`{"ip":["geoip:ir"],"outboundTag":"block"}`,
		`{"domain":["geosite:category-ai-!cn","geosite:netflix","domain:x.example"],"outboundTag":"warp"}`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing rule %s in\n%s", want, all)
		}
	}
	if strings.Contains(all, "bittorrent") {
		t.Error("BitTorrent blocked although it was turned off")
	}
	if strategy != "IPIfNonMatch" || outs[0]["tag"] != "direct" || outs[2]["tag"] != "warp" || len(ins) != 2 {
		t.Errorf("strategy %s outbounds %s inbounds %s", strategy, js(outs), js(ins))
	}
	if ins[1]["tag"] != "router" || ins[1]["port"] != m.RouterPort || ins[0]["port"] != m.WarpTestPort {
		t.Errorf("loopback inbounds %s", js(ins))
	}

	srules, sets, eps, _, final, resolver, err := m.singboxRouting(rp, true)
	if err != nil {
		t.Fatal(err)
	}
	sall := js(srules)
	for _, want := range []string{
		`{"action":"reject","rule_set":["site-category-ads-all"]}`,
		`{"action":"reject","domain_suffix":["example.org"]}`,
		`{"domain_suffix":["bank.com"],"outbound":"direct"}`,
		`{"action":"reject","rule_set":["site-category-ir"]}`,
		`{"action":"reject","domain_suffix":["ir","xn--mgba3a4f16a"]}`,
		`{"domain_suffix":["x.example"],"outbound":"warp","rule_set":["site-category-ai-not-cn","site-netflix"]}`,
		`{"action":"reject","rule_set":["ip-ir"]}`,
		`{"action":"reject","protocol":["bittorrent"]}`,
	} {
		if !strings.Contains(sall, want) {
			t.Errorf("sing-box: missing %s in\n%s", want, sall)
		}
	}
	if strings.Count(sall, `"resolve"`) != 1 || strings.Index(sall, `"rule_set":["ip-ir"]`) < strings.Index(sall, `"resolve"`) {
		t.Errorf("sing-box: Iran's addresses are checked before the name is looked up:\n%s", sall)
	}
	if final != "direct" || !resolver || len(eps) != 1 || eps[0]["tag"] != "warp" || len(sets) != 5 {
		t.Errorf("final %s resolver %v endpoints %s sets %s", final, resolver, js(eps), js(sets))
	}
	files := map[string]string{}
	for _, s := range sets {
		b, err := os.ReadFile(s["path"].(string))
		if err != nil {
			t.Fatal(err)
		}
		files[s["tag"].(string)] = string(b)
	}
	if f := files["site-category-ir"]; !strings.Contains(f, `"domain_suffix":["aparat.com"]`) || !strings.Contains(f, `"domain":["www.digikala.com"]`) {
		t.Errorf("Iran's list: %s", f)
	}
	if f := files["site-category-ads-all"]; !strings.Contains(f, `"domain_regex":["^ad\\d+\\.x\\.com$"]`) {
		t.Errorf("ads list: %s", f)
	}
	if f := files["ip-ir"]; f != `{"rules":[{"ip_cidr":["2.144.0.0/14","5.22.0.0/17"]}],"version":3}` {
		t.Errorf("Iran's addresses: %s", f)
	}
	if f := files["site-category-ai-not-cn"]; !strings.Contains(f, `"domain_keyword":["askme"]`) {
		t.Errorf("the list of a group: %s", f)
	}
}

// Every served country's own sites follow the domestic choice: the lists the
// .dat files have, the countries' own domains, and only the address lists
// that exist (a missing one would stop Xray).
func TestRoutingServedCountries(t *testing.T) {
	m, st := routingSetup(t)
	st.SetSetting(regions.ServedKey, "TR,IR,RU")
	if _, err := routing.Save(st, routing.Settings{Domestic: routing.DomesticBlock}); err != nil {
		t.Fatal(err)
	}
	rp := m.routePlan()
	rules, _, _, strategy := rp.xrayRouting(false, false)
	all := js(rules)
	if !strings.Contains(all, `{"domain":["geosite:category-ir","domain:ir","domain:xn--mgba3a4f16a","domain:ru","domain:su","domain:xn--p1ai","domain:tr"],"outboundTag":"block"}`) ||
		!strings.Contains(all, `{"ip":["geoip:ir"],"outboundTag":"block"}`) || strings.Contains(all, "geosite:category-ru") ||
		strings.Contains(all, "geoip:tr") || strategy != "IPIfNonMatch" {
		t.Errorf("Xray: %s %s", strategy, all)
	}
	srules, sets, _, _, _, _, err := m.singboxRouting(rp, false)
	sall := js(srules)
	if err != nil || !strings.Contains(sall, `{"action":"reject","domain_suffix":["ir","xn--mgba3a4f16a","ru","su","xn--p1ai","tr"]}`) ||
		!strings.Contains(sall, `{"action":"reject","rule_set":["ip-ir"]}`) || len(sets) != 2 {
		t.Errorf("sing-box: %v %s %s", err, sall, js(sets))
	}

	// a panel that serves only Turkey: its domain, no lists this server has
	st.SetSetting(regions.ServedKey, "TR")
	rp = m.routePlan()
	rules, _, _, strategy = rp.xrayRouting(false, false)
	if all = js(rules); !strings.Contains(all, `{"domain":["domain:tr"],"outboundTag":"block"}`) || strings.Contains(all, "geoip:tr") || strings.Contains(all, "geoip:ir") ||
		strings.Contains(all, "category-ir") || strategy == "IPIfNonMatch" {
		t.Errorf("Turkey alone: %s %s", strategy, all)
	}
}

func TestRoutingEverythingThroughWarp(t *testing.T) {
	m, st := routingSetup(t)
	routing.SaveAccount(st, fakeAccount())
	routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpAll})
	rp := m.routePlan()
	rules, outs, _, strategy := rp.xrayRouting(true, false)
	// what no rule matches leaves through the first outbound: WARP; Iran stays direct
	if outs[0]["tag"] != "warp" || strategy != "IPIfNonMatch" ||
		!strings.Contains(js(rules), `{"domain":["geosite:category-ir","domain:ir","domain:xn--mgba3a4f16a"],"outboundTag":"direct"}`) {
		t.Errorf("outbounds %s rules %s", js(outs), js(rules))
	}
	if strings.Contains(js(rules), `"router"`) {
		t.Error("a router inbound without Mieru or TrustTunnel")
	}
	_, _, _, _, final, _, _ := m.singboxRouting(rp, true)
	if final != "warp" {
		t.Errorf("sing-box final %s", final)
	}
}

func TestWarpDeviceWithoutRules(t *testing.T) {
	m, st := routingSetup(t)
	routing.SaveAccount(st, fakeAccount())
	rp := m.routePlan()
	rules, outs, ins, strategy := rp.xrayRouting(true, true)
	// just turned on: nothing is routed to WARP, but the panel can check it
	if len(outs) != 3 || outs[0]["tag"] != "direct" || outs[2]["tag"] != "warp" || len(ins) != 1 || ins[0]["tag"] != "warp-test" || strategy != "AsIs" {
		t.Errorf("outbounds %s inbounds %s", js(outs), js(ins))
	}
	if r := js(rules); strings.Count(r, `"warp"`) != 1 || !strings.Contains(r, `{"inboundTag":["warp-test"],"outboundTag":"warp"}`) {
		t.Errorf("rules %s", r)
	}
	if rp.useRouter() {
		t.Error("Mieru and TrustTunnel go through Xray although no rule is on")
	}
}

func TestRoutingWithoutWarpDevice(t *testing.T) {
	m, st := routingSetup(t)
	routing.Save(st, routing.Settings{Domestic: routing.DomesticWarp, Warp: routing.WarpAll})
	rp := m.routePlan()
	rules, outs, ins, strategy := rp.xrayRouting(true, true)
	// no device yet: nothing is routed to a WARP that does not exist
	if strings.Contains(js(outs), "wireguard") || strings.Contains(js(rules), `"warp"`) || strategy != "AsIs" || len(ins) != 1 {
		t.Errorf("rules %s outbounds %s", js(rules), js(outs))
	}
}

func TestMieruAndTrustTunnelLeaveThroughXray(t *testing.T) {
	m, st := routingSetup(t)
	u := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, ResetPeriod: "none"}
	st.CreateUser(u)
	for _, preset := range []string{"mieru", "trusttunnel"} {
		p := protocol.Get(preset)
		if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 31000 + len(preset), Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	if b.xray != nil || strings.Contains(string(b.mita), "egress") || strings.Contains(string(b.tt.Main), "socks5") {
		t.Fatal("routing off, yet Mieru or TrustTunnel go through Xray")
	}
	routing.Save(st, routing.Settings{BlockAds: true, Domestic: routing.DomesticDirect, Warp: routing.WarpOff})
	if b, err = m.build(); err != nil {
		t.Fatal(err)
	}
	addr := "127.0.0.1:" + js(m.RouterPort)
	if !strings.Contains(string(b.mita), `"SOCKS5_PROXY_PROTOCOL"`) || !strings.Contains(string(b.mita), js(m.RouterPort)) {
		t.Errorf("mita egress:\n%s", b.mita)
	}
	if !strings.Contains(string(b.tt.Main), "[forward_protocol.socks5]\naddress = \""+addr+"\"") {
		t.Errorf("TrustTunnel forward:\n%s", b.tt.Main)
	}
	if !strings.Contains(string(b.xray), `"tag": "router"`) {
		t.Errorf("Xray runs without its routing inbound:\n%s", b.xray)
	}
}

func TestWarpOverMasque(t *testing.T) {
	m, st := routingSetup(t)
	a := fakeAccount()
	a.Transport, a.MasqueKey, a.MasquePeer, a.MasqueV4 = warp.MASQUE, "a2V5", "-----BEGIN PUBLIC KEY-----", "162.159.198.2"
	routing.SaveAccount(st, a)
	routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpSites, WarpDomains: []string{"example.com"}})
	p := protocol.Get("vless-reality-vision")
	st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 2443, Enabled: true, Params: protocol.Defaults(p, nil, "")})
	rp := m.routePlan()
	_, outs, _, _ := rp.xrayRouting(true, false)
	want := `{"protocol":"socks","settings":{"address":"127.0.0.1","port":` + js(m.Usque.APIPort) + `},"tag":"warp"}`
	if js(outs[2]) != want {
		t.Errorf("Xray's WARP outbound %s, want %s", js(outs[2]), want)
	}
	_, _, eps, souts, _, _, _ := m.singboxRouting(rp, true)
	if len(eps) != 0 || len(souts) != 1 || js(souts[0]) != `{"server":"127.0.0.1","server_port":`+js(m.Usque.APIPort)+`,"tag":"warp","type":"socks","version":"5"}` {
		t.Errorf("sing-box: endpoints %s outbounds %s", js(eps), js(souts))
	}
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	var u map[string]string
	if json.Unmarshal(b.usque, &u) != nil || u["endpoint_v4"] != "162.159.198.2" || u["private_key"] != "a2V5" {
		t.Errorf("usque config: %s", b.usque)
	}
	// a WireGuard device needs no usque
	routing.SaveAccount(st, fakeAccount())
	if b, _ = m.build(); b.usque != nil {
		t.Error("usque runs for a WireGuard device")
	}
}

// mustBlock are the private ranges that a name may never reach once it is
// looked up (localtest.me is 127.0.0.1 and ::1).
var mustBlock = []string{"127.0.0.0/8", "::1/128", "0.0.0.0/8", "::/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"169.254.0.0/16", "100.64.0.0/10", "fc00::/7", "fe80::/10"}

// A name that resolves to a private address must not reach the server itself
// (Xray's API, usque, the panel), in every routing mode. Xray's rules see the
// name, not its address, so the direct outbound checks the address after the
// lookup; sing-box looks the name up before its private-address rule, and no
// rule sends traffic anywhere before that.
func TestPrivateAddressesRefusedAfterLookup(t *testing.T) {
	for _, c := range []struct {
		name string
		geo  bool
		warp bool
		set  routing.Settings
	}{
		{"defaults", true, false, routing.Defaults()},
		{"no site lists", false, false, routing.Settings{Domestic: routing.DomesticDirect, BlockDomains: []string{"example.org"}}},
		{"everything through WARP", true, true, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpAll, DirectDomains: []string{"bank.com"}}},
		{"sites through WARP", true, true, routing.Settings{BlockAds: true, Domestic: routing.DomesticBlock, Warp: routing.WarpSites,
			WarpDomains: []string{"x.example"}, DirectDomains: []string{"bank.com"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, st := routingSetup(t)
			if !c.geo {
				os.Remove(filepath.Join(m.Xray.BinDir, "geosite.dat"))
				os.Remove(filepath.Join(m.Xray.BinDir, "geoip.dat"))
			}
			if c.warp {
				routing.SaveAccount(st, fakeAccount())
			}
			if _, err := routing.Save(st, c.set); err != nil {
				t.Fatal(err)
			}
			rp := m.routePlan()
			if (rp.dat != "") != c.geo || rp.warp() != c.warp {
				t.Fatalf("plan: dat %q warp %v", rp.dat, rp.warp())
			}

			rules, outs, _, _ := rp.xrayRouting(true, true)
			var direct obj
			for _, o := range outs {
				if o["tag"] == "direct" {
					direct = o
				}
			}
			settings, _ := direct["settings"].(obj)
			fr, _ := settings["finalRules"].([]obj)
			if direct == nil || len(fr) != 1 || fr[0]["action"] != "block" || fr[0]["network"] != nil || fr[0]["port"] != nil {
				t.Fatalf("Xray's direct outbound does not refuse private addresses after the lookup: %s", js(direct))
			}
			ips, _ := fr[0]["ip"].([]string)
			if c.geo {
				if js(ips) != `["geoip:private"]` {
					t.Errorf("with the site lists: %s", js(ips))
				}
			} else {
				for _, n := range mustBlock {
					if !strings.Contains(js(ips), `"`+n+`"`) {
						t.Errorf("without the site lists %s is not refused: %s", n, js(ips))
					}
				}
			}
			// literal addresses are refused by the rules too, whichever way out
			if !strings.Contains(js(rules), `{"ip":`+js(ips)+`,"outboundTag":"block"}`) {
				t.Errorf("no rule blocks %s: %s", js(ips), js(rules))
			}

			srules, _, _, _, _, resolver, err := m.singboxRouting(rp, true)
			if err != nil {
				t.Fatal(err)
			}
			resolve, private := -1, -1
			for i, r := range srules {
				if _, routes := r["outbound"]; routes && private < 0 {
					t.Errorf("sing-box sends traffic away (%s) before the private-address rule", js(r))
				}
				switch {
				case r["action"] == "resolve" && resolve < 0:
					resolve = i
				case r["ip_is_private"] == true:
					private = i
					if r["action"] != "reject" {
						t.Errorf("private rule %s", js(r))
					}
					for _, n := range mustBlock {
						if !strings.Contains(js(r["ip_cidr"]), `"`+n+`"`) {
							t.Errorf("sing-box does not refuse %s: %s", n, js(r))
						}
					}
				}
			}
			if resolve < 0 || private < resolve || !resolver {
				t.Errorf("sing-box must look names up before its private-address rule (resolve %d, private %d, resolver %v): %s",
					resolve, private, resolver, js(srules))
			}
		})
	}
}

// A relay (or a server with no protocols yet) never registers WARP, even when
// the panel's routing asks for it.
func TestNoWarpWithoutProtocols(t *testing.T) {
	m, st := routingSetup(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.Error(w, "no", 500) }))
	defer srv.Close()
	m.WarpClient = &warp.Client{Base: srv.URL, HTTP: srv.Client()}
	warpReg.Lock()
	warpReg.last = time.Time{} // no wait from an earlier test
	warpReg.Unlock()
	routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpAll})
	if rp := m.routePlan(); rp.serves {
		t.Fatal("an empty server counted as serving")
	}
	time.Sleep(300 * time.Millisecond)
	if calls != 0 {
		t.Errorf("an empty server asked Cloudflare for a WARP device %d time(s)", calls)
	}
}

// This server's own WARP choice (made on the panel) applies here, and another
// server's changes nothing here.
func TestOwnWarpChoiceApplies(t *testing.T) {
	m, st := routingSetup(t)
	routing.SaveAccount(st, fakeAccount())
	routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpOff})
	routing.SaveChoices(st, map[int64]routing.Choice{0: {Warp: routing.WarpAll}})
	if _, outs, _, _ := m.routePlan().xrayRouting(true, false); outs[0]["tag"] != "warp" {
		t.Errorf("this server's own choice sends everything through WARP: %s", js(outs))
	}
	routing.SaveChoices(st, map[int64]routing.Choice{7: {Warp: routing.WarpAll}})
	if _, outs, _, _ := m.routePlan().xrayRouting(true, false); outs[0]["tag"] != "direct" {
		t.Errorf("another server's choice changed this one: %s", js(outs))
	}
}

// A registration that failed is kept until one works, so the panel can show
// why a server has no WARP.
func TestWarpRegistrationErrorKept(t *testing.T) {
	m, st := routingSetup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer srv.Close()
	m.WarpClient = &warp.Client{Base: srv.URL, HTTP: srv.Client()}
	warpReg.Lock()
	warpReg.last, warpReg.err = time.Time{}, ""
	warpReg.Unlock()
	p := protocol.Get("vless-reality-vision")
	st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 8443, Enabled: true, Params: protocol.Defaults(p, nil, "")})
	routing.Save(st, routing.Settings{Domestic: routing.DomesticDirect, Warp: routing.WarpAll})
	if m.WarpError() != "" {
		t.Fatal("an error before anything was tried")
	}
	m.routePlan()
	for end := time.Now().Add(5 * time.Second); m.WarpError() == "" && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if e := m.WarpError(); !strings.Contains(e, "500") && !strings.Contains(e, "no") {
		t.Fatalf("the failed registration: %q", e)
	}
	routing.SaveAccount(st, fakeAccount())
	if m.WarpError() != "" {
		t.Error("the error outlived the device")
	}
}
