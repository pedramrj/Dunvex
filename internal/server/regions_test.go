package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// regionGeo gives the server a small country file: 198.51.100.0/24 is in
// Russia, 203.0.113.0/24 in China and 192.0.2.0/24 in Turkey.
func regionGeo(t *testing.T, srv *Server) {
	t.Helper()
	b := geoip.NewBuilder()
	b.Add(net.ParseIP("192.0.2.0"), net.ParseIP("192.0.2.255"), "TR")
	b.Add(net.ParseIP("198.51.100.0"), net.ParseIP("198.51.100.255"), "RU")
	b.Add(net.ParseIP("203.0.113.0"), net.ParseIP("203.0.113.255"), "CN")
	f, err := os.Create(filepath.Join(srv.Home, coremgr.GeoIPFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Build("test", time.Now()).Write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// reqFrom is a subscription fetch from ip.
func reqFrom(ip string) *http.Request {
	r := httptest.NewRequest("GET", "/sub/x", nil)
	r.RemoteAddr = net.JoinHostPort(ip, "40000")
	return r
}

func TestRegionsSettings(t *testing.T) {
	srv, st := iranServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	code, out := owner.do("GET", "/regions", nil)
	countries, _ := out["countries"].([]any)
	if code != 200 || fmt.Sprint(out["served"]) != "[IR]" || out["default"] != "IR" || len(countries) != len(regions.All()) {
		t.Fatalf("defaults: %d %v", code, out)
	}
	if c := countries[0].(map[string]any); c["code"] != "IR" || c["served"] != true || c["flag"] != lionSun || c["nameFa"] != "ایران" {
		t.Fatalf("Iran first: %v", c)
	}

	code, out = owner.do("PUT", "/regions", map[string]any{"served": []string{"ru", "IR", " cn "}, "default": "ru", "tags": map[string]string{" VIP ": "cn", "plain": ""}})
	if code != 200 || fmt.Sprint(out["served"]) != "[IR CN RU]" || out["default"] != "RU" || fmt.Sprint(out["tags"]) != "map[VIP:CN]" {
		t.Fatalf("saved: %d %v", code, out)
	}
	if got := regions.Served(st.GetSetting); strings.Join(got, ",") != "IR,CN,RU" {
		t.Fatalf("stored: %v", got)
	}
	for _, bad := range []map[string]any{
		{"served": []string{"XX"}},
		{"served": []string{}},
		{"default": "TR"}, // not served
		{"tags": map[string]string{"vip": "ZZ"}},
	} {
		if code, _ := owner.do("PUT", "/regions", bad); code != 400 {
			t.Errorf("accepted %v", bad)
		}
	}
	// a served list without the default moves the default to the first served
	if code, out = owner.do("PUT", "/regions", map[string]any{"served": []string{"TR", "CN"}}); code != 200 || out["default"] != "CN" {
		t.Fatalf("default follows: %v", out)
	}
	if events := st.Events(5); len(events) == 0 || events[0].Kind != "settings" || events[0].Message != "countries served: CN,TR (default CN)" {
		t.Fatalf("event: %+v", events)
	}
}

// A user's country: the one set for the user, for a tag, the served country
// the subscription is fetched from, the one it was last fetched from, and the
// default, in that order.
func TestUserRegion(t *testing.T) {
	srv, st := iranServer(t)
	regionGeo(t, srv)
	st.SetSetting(regions.ServedKey, "IR,RU,CN")
	st.SetSetting(regions.TagsKey, `{"VIP":"CN"}`)
	set := &store.User{Name: "set", Region: "RU", Tags: []string{"vip"}}
	tagged := &store.User{Name: "tagged", Tags: []string{"family", "vip"}}
	plain := &store.User{Name: "plain"}
	for _, c := range []struct {
		r    *http.Request
		u    *store.User
		code string
		from string
	}{
		{reqFrom("203.0.113.5"), set, "RU", regionFromUser},
		{nil, tagged, "CN", regionFromTag},
		{reqFrom("198.51.100.7"), plain, "RU", regionFromDetected},
		{reqFrom("192.0.2.9"), plain, "IR", regionFromDefault}, // Turkey is not served
		{nil, plain, "IR", regionFromDefault},
	} {
		p, from := srv.userRegion(c.r, c.u)
		if p == nil || p.Code != c.code || from != c.from {
			t.Errorf("%s: %v %s, want %s %s", c.u.Name, p, from, c.code, c.from)
		}
	}

	// a fetch from a served country is kept for a later fetch through the VPN
	if err := st.CreateUser(&store.User{Name: "sara", UUID: util.UUID(), SubToken: util.RandomString(20), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	sara, _ := st.UserByName("sara")
	srv.noteRegion(reqFrom("198.51.100.7"), sara)
	srv.noteRegion(reqFrom("192.0.2.9"), sara) // not served: kept as it was
	again, _ := st.UserByName("sara")
	if again.RegionSeen != "RU" {
		t.Fatalf("seen: %q", again.RegionSeen)
	}
	if p, from := srv.userRegion(reqFrom("8.8.8.8"), again); p.Code != "RU" || from != regionFromSeen {
		t.Fatalf("through the VPN: %v %s", p, from)
	}
	// the panel's default changes nothing for a user found otherwise
	st.SetSetting(regions.DefaultKey, "CN")
	if p, _ := srv.userRegion(nil, plain); p.Code != "CN" {
		t.Fatalf("default: %v", p)
	}
}

// Each user's subscription follows the user's country: its own sites go
// direct, China's resolvers answer the names, and the configs its profile
// prefers come first while nothing is known about the user's operator.
func TestSubscriptionByCountry(t *testing.T) {
	srv, st := iranServer(t)
	bin := filepath.Join(srv.Home, "bin")
	os.MkdirAll(bin, 0o755)
	geodata.WriteSite(filepath.Join(bin, "geosite.dat"), map[string][]geodata.Domain{
		"category-ir": {{Kind: geodata.Suffix, Value: "aparat.com"}},
		"cn":          {{Kind: geodata.Suffix, Value: "baidu.com"}},
	})
	geodata.WriteIP(filepath.Join(bin, "geoip.dat"), map[string][]string{"ir": {"2.144.0.0/14"}, "cn": {"1.0.1.0/24"}})
	srv.Mgr = engine.NewManager(st, bin, filepath.Join(srv.Home, "run"), func() protocol.Env { return srv.Env() })
	st.SetSetting("host", "198.18.0.10")
	st.SetSetting(regions.ServedKey, "IR,CN,RU")
	for _, id := range []string{"shadowsocks", "vless-reality-vision"} { // the panel's order
		p := protocol.Get(id)
		port := 8388
		if id != "shadowsocks" {
			port = 8443
		}
		if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(name, region string) *store.User {
		u := &store.User{Name: name, UUID: util.UUID(), Password: name + "-pass-0123456789", SubToken: name + "-token-0123456789", Enabled: true, ResetPeriod: "none", Region: region}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	ir, cn, ru := mk("ir", "IR"), mk("cn", "CN"), mk("ru", "RU")
	now := time.Now().Unix()

	order := func(u *store.User) string {
		var ids []string
		for _, c := range srv.orderedConfigs(nil, u) {
			ids = append(ids, c.Preset)
		}
		return strings.Join(ids, ",")
	}
	if got := order(ir); got != "shadowsocks,vless-reality-vision" {
		t.Errorf("Iran keeps the panel's order: %s", got)
	}
	if got := order(cn); got != "vless-reality-vision,shadowsocks" {
		t.Errorf("China puts Reality first and Shadowsocks last: %s", got)
	}
	st.SetSetting(ispOrderSetting, "false")
	if got := order(cn); got != "shadowsocks,vless-reality-vision" {
		t.Errorf("with the order off: %s", got)
	}
	st.SetSetting(ispOrderSetting, "true")

	clashOf := func(u *store.User) string {
		return string(srv.clashProfile(httptest.NewRequest("GET", "/sub/x", nil), u, now))
	}
	c := clashOf(cn)
	for _, want := range []string{"nameserver: [https://223.5.5.5/dns-query, https://1.12.12.12/dns-query]", "  - DOMAIN-SUFFIX,cn,DIRECT\n",
		"  - DOMAIN-SUFFIX,baidu.com,DIRECT\n", "  - GEOIP,CN,DIRECT,no-resolve\n"} {
		if !strings.Contains(c, want) {
			t.Errorf("China's Clash lacks %q:\n%s", want, c)
		}
	}
	if strings.Contains(c, "DOMAIN-SUFFIX,ir,") || strings.Contains(c, "aparat.com") {
		t.Error("China's Clash sends Iran's sites direct")
	}
	c = clashOf(ru)
	if !strings.Contains(c, "  - DOMAIN-SUFFIX,ru,DIRECT\n") || !strings.Contains(c, "  - DOMAIN-SUFFIX,xn--p1ai,DIRECT\n") ||
		!strings.Contains(c, "  - GEOIP,RU,DIRECT,no-resolve\n") || !strings.Contains(c, "nameserver: [https://1.1.1.1/dns-query, https://8.8.8.8/dns-query]") {
		t.Errorf("Russia's Clash:\n%s", c)
	}
	if c = clashOf(ir); !strings.Contains(c, "  - DOMAIN-SUFFIX,aparat.com,DIRECT\n") || !strings.Contains(c, "  - GEOIP,IR,DIRECT,no-resolve\n") {
		t.Errorf("Iran's Clash:\n%s", c)
	}

	var sb struct {
		Route struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	json.Unmarshal(srv.singboxProfile(httptest.NewRequest("GET", "/sub/x", nil), cn, now), &sb)
	rules, _ := json.Marshal(sb.Route.Rules)
	if !strings.Contains(string(rules), `"domain_suffix":["cn","xn--fiqs8s","xn--fiqz9s","baidu.com"],"outbound":"direct"`) ||
		!strings.Contains(string(rules), `{"ip_cidr":["1.0.1.0/24"],"outbound":"direct"}`) {
		t.Errorf("China's sing-box: %s", rules)
	}
	x := string(srv.xrayProfile(httptest.NewRequest("GET", "/sub/x", nil), ru, now))
	if !strings.Contains(x, `"domain:ru"`) || strings.Contains(x, `"domain:ir"`) {
		t.Errorf("Russia's Xray profile: %s", x)
	}
}

// The Dunvex app's own format carries the user's country, its sites and
// addresses to send direct with the resolvers for them, and the sites the
// app's network watch tries there.
func TestAppCountry(t *testing.T) {
	srv, st := iranServer(t)
	regionGeo(t, srv)
	bin := filepath.Join(srv.Home, "bin")
	os.MkdirAll(bin, 0o755)
	geodata.WriteSite(filepath.Join(bin, "geosite.dat"), map[string][]geodata.Domain{
		"cn": {{Kind: geodata.Suffix, Value: "baidu.com"}, {Kind: geodata.Full, Value: "www.qq.com"}},
	})
	geodata.WriteIP(filepath.Join(bin, "geoip.dat"), map[string][]string{"cn": {"1.0.1.0/24"}})
	srv.Mgr = engine.NewManager(st, bin, filepath.Join(srv.Home, "run"), func() protocol.Env { return srv.Env() })
	st.SetSetting(regions.ServedKey, "IR,CN")
	plain := &store.User{Name: "plain"}

	a := srv.appCountry(reqFrom("203.0.113.5"), plain) // fetched from China
	if a.Region != (appRegion{Code: "CN", From: regionFromDetected, SeenFrom: "CN"}) {
		t.Fatalf("China's region: %+v", a.Region)
	}
	if d := a.Direct; d == nil || strings.Join(d.Suffix, ",") != "cn,xn--fiqs8s,xn--fiqz9s,baidu.com" || strings.Join(d.Full, ",") != "www.qq.com" ||
		strings.Join(d.CIDR4, ",") != "1.0.1.0/24" || strings.Join(d.DNS, ",") != "https://223.5.5.5/dns-query,https://1.12.12.12/dns-query" {
		t.Fatalf("China's direct lists: %+v", a.Direct)
	}
	if a.Probes["domestic"][0] != "https://www.baidu.com/" || strings.Contains(fmt.Sprint(a.Probes["foreign"]), "google") {
		t.Fatalf("China's probes: %v", a.Probes)
	}
	b, _ := json.Marshal(struct {
		Region appRegion  `json:"region"`
		Direct *appDirect `json:"direct,omitempty"`
	}{a.Region, a.Direct})
	if !strings.Contains(string(b), `"region":{"code":"CN","from":"detected","seenFrom":"CN"},"direct":{"suffix":["cn",`) ||
		!strings.Contains(string(b), `"cidr4":["1.0.1.0/24"],"dns":["https://223.5.5.5/dns-query"`) || strings.Contains(string(b), "keyword") {
		t.Fatalf("the app's JSON: %s", b)
	}

	// fetched from Turkey, which the panel does not serve: counted in the default
	a = srv.appCountry(reqFrom("192.0.2.9"), plain)
	if a.Region != (appRegion{Code: "IR", From: regionFromDefault, SeenFrom: "TR"}) || a.Direct == nil || a.Direct.DNS != nil ||
		strings.Join(a.Direct.Suffix, ",") != "ir,xn--mgba3a4f16a" || a.Probes["domestic"][0] != "https://www.aparat.com/" {
		t.Fatalf("Iran's: %+v %+v %v", a.Region, a.Direct, a.Probes)
	}

	// direct routing turned off in Routing: no lists, the rest as before
	rs := routing.Load(st)
	rs.ClientDomestic = false
	if _, err := routing.Save(st, rs); err != nil {
		t.Fatal(err)
	}
	if a = srv.appCountry(nil, plain); a.Direct != nil || a.Region != (appRegion{Code: "IR", From: regionFromDefault}) || len(a.Probes["foreign"]) != 4 {
		t.Fatalf("without direct routing: %+v %+v %v", a.Region, a.Direct, a.Probes)
	}
}

// A relay stands in the country the owner set, else the served one its
// address is in, else the default; its network watch tries that country's
// sites, its emergency configs are named for it, and a panel serving several
// countries gives each user only those of the user's own and lists the
// configs through other countries' relays after the rest.
func TestRelayCountry(t *testing.T) {
	srv, st := shutdownServer(t)
	regionGeo(t, srv)
	st.SetSetting(regions.ServedKey, "IR,RU")
	p := protocol.Get("vless-reality-universal")
	if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 443, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	tehran := bridgeRelay(t, srv, "Tehran", "192.0.2.9", func(bs *store.BridgeSettings) { // Turkey by its address: not served
		bs.Shutdown.EmergencyDomain = "relay.example.ir"
		bs.Shutdown.EmergencyPort = 9443
	})
	moscow := bridgeRelay(t, srv, "Moscow", "198.51.100.20", func(bs *store.BridgeSettings) {
		bs.Shutdown.EmergencyDomain = "relay.example.ru"
		bs.Shutdown.EmergencyPort = 9444
	})
	if a, b := srv.relayRegion(tehran).Code, srv.relayRegion(moscow).Code; a != "IR" || b != "RU" {
		t.Fatalf("relay countries %s %s", a, b)
	}
	moscow.Country = "IR" // the owner's word wins
	if srv.relayRegion(moscow).Code != "IR" {
		t.Fatal("the owner's country")
	}
	moscow.Country = ""

	if nc := srv.netConfig(moscow); nc == nil || nc.Domestic[0] != regions.Get("RU").Domestic[0] || nc.Foreign[0] != regions.Get("RU").Foreign[0] {
		t.Fatalf("Moscow's watch: %+v", nc)
	}
	if nc := srv.netConfig(tehran); nc.Domestic[0] != relay.DefaultDomestic[0] {
		t.Fatalf("Tehran's watch: %+v", nc)
	}

	alice := &store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true}
	ivan := &store.User{Name: "ivan", UUID: util.UUID(), Password: "pw-ivan", SubToken: util.RandomString(20), Enabled: true, Region: "RU"}
	for _, u := range []*store.User{alice, ivan} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	names := func(u *store.User) string {
		var out []string
		for _, e := range srv.emergencyFor(u) {
			out = append(out, e.name)
		}
		return strings.Join(out, " | ")
	}
	// each relay has two: the sealed one first, then the one from before
	if got := names(alice); got != EmergencyPrefix+"Tehran · HTTPS 🔒 | "+EmergencyPrefix+"Tehran · HTTPS" {
		t.Errorf("alice (Iran): %s", got)
	}
	if got := names(ivan); got != SOSPrefix+"Moscow · HTTPS 🔒 | "+SOSPrefix+"Moscow · HTTPS" {
		t.Errorf("ivan (Russia): %s", got)
	}
	// the configs through a relay in another country come after the user's own
	// (the last two are the emergency configs)
	via := func(u *store.User) string {
		where := map[int64]string{0: "direct", tehran.ID: "Tehran", moscow.ID: "Moscow"}
		var out []string
		for _, c := range srv.orderedConfigs(nil, u) {
			out = append(out, where[c.RelayID])
		}
		return strings.Join(out, ",")
	}
	if got := via(alice); got != "direct,Tehran,Moscow,Tehran,Tehran" {
		t.Errorf("alice's order (Iran): %s", got)
	}
	if got := via(ivan); got != "direct,Moscow,Tehran,Moscow,Moscow" {
		t.Errorf("ivan's order (Russia): %s", got)
	}
	// one country served: every relay's configs in the panel's order, the sealed ones first
	st.SetSetting(regions.ServedKey, "IR")
	if got := names(ivan); !strings.Contains(got, "Tehran") || !strings.Contains(got, "Moscow") {
		t.Errorf("one country: %s", got)
	}
	if got := via(ivan); got != "direct,Tehran,Moscow,Tehran,Moscow,Tehran,Moscow" {
		t.Errorf("one country's order: %s", got)
	}

	// the emergency domain's example names the relay's country
	st.SetSetting(regions.ServedKey, "IR,RU")
	bad := *moscow
	bs := bad.Bridge()
	bs.Shutdown.EmergencyDomain = "not a name"
	bad.SetBridge(bs)
	if msg := srv.settleShutdown(&bad); !strings.Contains(msg, "relay.example.ru") {
		t.Errorf("example: %s", msg)
	}
}

// The pack names the user's country and gives its tips.
func TestPackCountry(t *testing.T) {
	srv, st := shutdownServer(t)
	st.SetSetting(regions.ServedKey, "IR,RU,CN")
	p := protocol.Get("vless-reality-universal")
	st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 443, Enabled: true, Params: protocol.Defaults(p, nil, "")})
	pack := func(region, lang string) string {
		u := &store.User{Name: "u" + region + "-" + lang, UUID: util.UUID(), Password: "pw-" + region, SubToken: util.RandomString(20), Enabled: true, Region: region}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		b, err := srv.renderPack(nil, u, pageLang{c: lang}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Russia: whitelists, mobile shutdowns and a poor CDN; no QUIC blocking reported
	ru := pack("RU", "en")
	for _, want := range []string{"In Russia", "In Russia the internet has at times been cut down to a whitelist",
		"In Russia mobile data is usually cut sooner", "In Russia lines through Cloudflare are often blocked or slowed down"} {
		if !strings.Contains(ru, want) {
			t.Errorf("Russia's pack lacks %q", want)
		}
	}
	if strings.Contains(ru, "UDP and QUIC traffic") || strings.Contains(ru, "{country}") || strings.Contains(ru, "{tld}") {
		t.Error("Russia's pack has a tip it should not, or a placeholder")
	}
	ir := pack("IR", "fa")
	if !strings.Contains(ir, "در ایران") || !strings.Contains(ir, "فهرست سفیدی") || strings.Contains(ir, "{country}") {
		t.Error("Iran's pack")
	}
	// China: QUIC filtered by name; no whitelist or shutdown on record
	cn := pack("CN", "en")
	if !strings.Contains(cn, "In China UDP and QUIC traffic is sometimes blocked") || strings.Contains(cn, "cut down to a whitelist") ||
		strings.Contains(cn, "has cut the internet off entirely before") {
		t.Error("China's pack")
	}
	// in the user's own language the country is named in it too
	if ruRU := pack("RU", "ru"); !strings.Contains(ruRU, "В стране «Россия»") || strings.Contains(ruRU, "Russia") || strings.Contains(ruRU, "{country}") {
		t.Error("Russia's pack in Russian does not name Russia in Russian")
	}
}

// OONI's view is off until the owner turns it on; on, it looks each name up
// for each served country and logs a name that turns blocked.
func TestOONI(t *testing.T) {
	srv, st := iranServer(t)
	var calls atomic.Int32
	var blocked atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/aggregation" || q.Get("since") == "" || q.Get("until") == "" {
			http.Error(w, "bad", 400)
			return
		}
		ok, anomaly := 40, 1
		if q.Get("domain") == "www.speedtest.net" && q.Get("probe_cc") == "RU" && blocked.Load() {
			ok, anomaly = 3, 30
		}
		fmt.Fprintf(w, `{"v":0,"dimension_count":0,"result":{"anomaly_count":%d,"confirmed_count":0,"failure_count":2,"ok_count":%d,"measurement_count":%d}}`, anomaly, ok, ok+anomaly+2)
	}))
	defer api.Close()
	oldBase, oldPause := ooniBase, ooniPause
	ooniBase, ooniPause = api.URL, 0
	defer func() { ooniBase, ooniPause = oldBase, oldPause }()

	st.SetSetting("host", "198.18.0.10")
	st.SetSetting(regions.ServedKey, "IR,RU")
	p := protocol.Get("vless-reality-vision")
	params := protocol.Defaults(p, nil, "")
	params["sni"] = "www.speedtest.net"
	if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: 8443, Enabled: true, Params: params}); err != nil {
		t.Fatal(err)
	}
	srv.ooniTick()
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 0 || srv.ooniView().On {
		t.Fatal("OONI was asked while off")
	}
	names := srv.ooniNames()
	if len(names) == 0 || !strings.Contains(strings.Join(names, ","), "www.speedtest.net") {
		t.Fatalf("names %v", names)
	}
	st.SetSetting(ooniOnSetting, "true")
	srv.ooniRefresh()
	v := srv.ooniView()
	if !v.On || len(v.Rows) != 2*len(names) || v.Rows[0].Status != "ok" || v.Error != "" {
		t.Fatalf("first round: %+v", v)
	}
	if srv.ooniDue(time.Hour) {
		t.Fatal("due right after a round")
	}
	blocked.Store(true)
	srv.ooniRefresh()
	found := false
	for _, r := range srv.ooniView().Rows {
		if r.CC == "RU" && r.Name == "www.speedtest.net" {
			found = r.Status == "blocked"
		}
	}
	var ooniEvents []string
	for _, e := range healthEvents(st) {
		if strings.HasPrefix(e, "OONI: ") {
			ooniEvents = append(ooniEvents, e)
		}
	}
	if !found || len(ooniEvents) != 1 || !strings.Contains(ooniEvents[0], "www.speedtest.net looks blocked in Russia (30 of 33 measurements") {
		t.Fatalf("blocked: %v %v", srv.ooniView().Rows, ooniEvents)
	}
	if ooniStatus(ooniRow{Measured: 3}) != "none" || ooniStatus(ooniRow{Measured: 10, Confirmed: 2}) != "some" {
		t.Fatal("status")
	}
}
