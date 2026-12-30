package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
	"github.com/pedramrj/dunvex/internal/warp"
)

// Which network carries which protocol: never a file config, a Telegram proxy
// or a DNS or ICMP tunnel; over Psiphon, Tor and a local port only TCP; over
// Psiphon and Tor, which only Hiddify chains, only what Hiddify opens.
func TestEntryCarries(t *testing.T) {
	socks := entryNet{On: true, Link: "socks://proxy.example.net:1080"}
	vless := entryNet{On: true, Link: "vless://00000000-0000-0000-0000-000000000000@proxy.example.net:443?security=tls#x"}
	for _, c := range []struct {
		preset, net string
		n           entryNet
		want        bool
	}{
		// Reality on Xray: Hiddify cannot reach it, the Clash and Xray apps can
		{"vless-reality-vision", entryPsiphon, entryNet{}, false},
		{"vless-reality-vision", entryTor, entryNet{}, false},
		{"trojan-reality", entryPsiphon, entryNet{}, false},
		{"vless-reality-vision", entryWARP, entryNet{}, true},
		{"vless-reality-vision", entryMASQUE, entryNet{}, true},
		{"vless-reality-vision", entryLocal, entryNet{}, true},
		{"vless-reality-vision", entryCustom, vless, true},
		{"vless-reality-universal", entryPsiphon, entryNet{}, true},
		{"vless-reality-universal", entryTor, entryNet{}, true},
		// VLESS Encryption: Hiddify only from 5.6.0, later than its chains
		{"vless-enc-xhttp", entryPsiphon, entryNet{}, false},
		{"vless-enc-xhttp", entryWARP, entryNet{}, true},
		{"hysteria2", entryPsiphon, entryNet{}, false},
		{"hysteria2", entryTor, entryNet{}, false},
		{"hysteria2", entryLocal, entryNet{}, false},
		{"hysteria2", entryWARP, entryNet{}, true},
		{"hysteria2", entryMASQUE, entryNet{}, true},
		{"hysteria2", entryCustom, socks, false},
		{"hysteria2", entryCustom, vless, true},
		{"tuic", entryTor, entryNet{}, false},
		{"vmess-kcp", entryWARP, entryNet{}, true},
		{"vmess-kcp", entryPsiphon, entryNet{}, false},
		{"wireguard", entryWARP, entryNet{}, false},
		{"amneziawg", entryWARP, entryNet{}, false},
		{"mtproto", entryWARP, entryNet{}, false},
		{"dnstt", entryWARP, entryNet{}, false},
		{"vless-xdns", entryWARP, entryNet{}, false},
		{"vless-xicmp", entryWARP, entryNet{}, false},
		{"trojan-ws-tls", entryPsiphon, entryNet{}, true},
		{"ssh", entryTor, entryNet{}, true},
		{"trusttunnel", entryPsiphon, entryNet{}, false},
		{"trusttunnel", entryWARP, entryNet{}, false},
	} {
		if got := entryCarries(c.net, c.n, protocol.Get(c.preset), &store.Inbound{Preset: c.preset}); got != c.want {
			t.Errorf("%s over %s: %v, want %v", c.preset, c.net, got, c.want)
		}
	}
	for id, n := range map[string]entryNet{
		entryLocal:   {On: true, Kind: "socks", Port: 70000},
		entryCustom:  {On: true, Link: "hello"},
		entryPsiphon: {On: true, Region: "Germany"},
	} {
		if entryCheck(id, n) == "" {
			t.Errorf("%s %+v passed the check", id, n)
		}
	}
	if got := renameLink("trojan://pw@h.example.net:443?security=tls#old", "Hop §hide§"); got != "trojan://pw@h.example.net:443?security=tls#Hop%20%C2%A7hide%C2%A7" {
		t.Errorf("renamed: %s", got)
	}
	vm := renameLink("vmess://"+base64.StdEncoding.EncodeToString([]byte(`{"add":"h.example.net","port":"443","id":"x","ps":"old"}`)), "Hop §hide§")
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(vm, "vmess://"))
	if !strings.Contains(string(raw), `"ps":"Hop §hide§"`) {
		t.Errorf("VMess renamed: %s", raw)
	}
}

// The kinds every Hiddify that runs a chain opens: the version that brought
// the chains (4.0.5), or 5 for WARP MASQUE.
func TestHiddifyChains(t *testing.T) {
	for _, c := range []struct {
		kind, net string
		want      bool
	}{
		{"reality", entryWARP, true},
		{"vless", entryPsiphon, true},
		{"xhttp", entryLocal, true},
		{"reality-xray", entryWARP, false}, // it cannot reach Reality on Xray
		{"reality-xray", entryTor, false},
		{"tt", entryCustom, false},
		{"vlessenc", entryWARP, false},   // from 5.6.0, after the chains came in 4.0.5
		{"vlessenc", entryMASQUE, false}, // from 5.6.0, after 5
		{"hy2gecko", entryWARP, false},   // from 5.0.0
		{"hy2gecko", entryMASQUE, true},  // from 5.0.0, as WARP MASQUE itself
		{"", entryWARP, false},           // a protocol no app is known to open
	} {
		if got := hiddifyChains(c.kind, c.net); got != c.want {
			t.Errorf("%q through %s: %v", c.kind, c.net, got)
		}
	}
}

// An entry network's addresses count as one device.
func TestEntryNetworkDevices(t *testing.T) {
	for ip, want := range map[string]string{
		"104.28.12.5": "cloudflare", "162.158.1.1": "cloudflare", "2a09:bac1::5": "cloudflare",
		"2a06:98c0:3600::103": "cloudflare", "5.6.7.8": "", "not an ip": "",
	} {
		if got := engine.EntryNetwork(ip); got != want {
			t.Errorf("%s: %q, want %q", ip, got, want)
		}
	}
	engine.SetTorExits([]string{"185.220.101.1", "2001:db8::77"})
	defer engine.SetTorExits(nil)
	if engine.EntryNetwork("185.220.101.1") != "tor" || engine.EntryNetwork("2001:db8::77") != "tor" {
		t.Error("a Tor exit is not known as one")
	}
}

func TestEntryNetworks(t *testing.T) {
	gap, list := entryRegGap, torExitList
	entryRegGap, torExitList = 0, ""
	defer func() { entryRegGap, torExitList = gap, list }()

	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("host", "203.0.113.7")
	st.SetSetting("domain", "vpn.example.com")
	st.SetSetting("sub_info_entry", "false")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	srv.WarpAPI = fakeCloudflare(t).URL
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	add := func(preset string) int64 {
		code, out := owner.do("POST", "/inbounds", map[string]any{"preset": preset, "nodeId": 0, "params": map[string]any{}})
		if code != 200 {
			t.Fatalf("%s: %d %v", preset, code, out)
		}
		return int64(out["inbound"].(map[string]any)["id"].(float64))
	}
	vless, hy2 := add("vless-reality-universal"), add("hysteria2")
	xr := add("vless-reality-vision") // Reality on Xray, which Hiddify cannot reach (apps.go)
	add("trojan-tls")
	user := &store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none", IPLimit: 2}
	st.CreateUser(user)
	get := func(ua, query string) string {
		req, _ := http.NewRequest("GET", ts.URL+"/sub/sara-token-0123456789"+query, nil)
		req.Header.Set("User-Agent", ua)
		if strings.HasPrefix(ua, "Mozilla") {
			req.Header.Set("Accept", "text/html")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	links := func(ua string) []string {
		b, err := base64.StdEncoding.DecodeString(get(ua, ""))
		if err != nil {
			t.Fatalf("%s: not base64: %.300s", ua, get(ua, ""))
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}

	// nothing is on: no entry configs anywhere
	if ls := links("HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box"); strings.Contains(strings.Join(ls, "\n"), " -> ") {
		t.Fatalf("entry configs while every network is off:\n%s", strings.Join(ls, "\n"))
	}
	if code, out := owner.do("PUT", "/entries", map[string]any{"nets": map[string]any{"local": map[string]any{"on": true, "kind": "socks", "port": 0}}}); code != 400 {
		t.Errorf("a local port of 0 was taken: %d %v", code, out)
	}
	nets := map[string]any{
		"psiphon": map[string]any{"on": true},
		"warp":    map[string]any{"on": true},
		"masque":  map[string]any{"on": true},
		"tor":     map[string]any{"on": true},
		"local":   map[string]any{"on": true, "kind": "socks", "port": 8086},
		"custom":  map[string]any{"on": true, "link": "socks://proxy.example.net:1080", "label": "Office"},
	}
	if code, out := owner.do("PUT", "/entries", map[string]any{"nets": nets}); code != 200 {
		t.Fatalf("entries: %d %v", code, out)
	}

	t.Run("Hiddify", func(t *testing.T) {
		all := strings.Join(links("HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box"), "\n")
		for _, want := range []string{
			"%C2%B7%20Psiphon -> psiphon://?#Psiphon%20%C2%A7hide%C2%A7",
			" -> warp://dvx-" + itoa(user.ID) + "-" + itoa(vless) + "@auto?mode=wg#WARP%20%C2%A7hide%C2%A7",
			" -> warp://dvx-" + itoa(user.ID) + "-" + itoa(vless) + "-m@auto?mode=masque#WARP%20MASQUE%20%C2%A7hide%C2%A7",
			" -> tor://#Tor%20%C2%A7hide%C2%A7",
			" -> socks://127.0.0.1:8086#Oblivion%20%C2%A7hide%C2%A7",
			" -> socks://proxy.example.net:1080#Office%20%C2%A7hide%C2%A7",
			" -> warp://dvx-" + itoa(user.ID) + "-" + itoa(hy2) + "@auto?mode=wg",
		} {
			if !strings.Contains(all, want) {
				t.Errorf("no %q in\n%s", want, all)
			}
		}
		for _, l := range strings.Split(all, "\n") {
			if strings.HasPrefix(l, "hy") && (strings.Contains(l, "psiphon://") || strings.Contains(l, "tor://") || strings.Contains(l, "127.0.0.1:8086")) {
				t.Errorf("a UDP protocol over a TCP-only network: %s", l)
			}
		}
		older := strings.Join(links("HiddifyNext/4.0.5 (android) like ClashMeta v2ray sing-box"), "\n")
		if !strings.Contains(older, "psiphon://") || strings.Contains(older, "mode=masque") {
			t.Errorf("Hiddify 4.0.5 gets Psiphon but not MASQUE:\n%s", older)
		}
		for _, ua := range []string{"HiddifyNext/2.5.7 (android) like ClashMeta v2ray sing-box", "v2rayNG/1.10.29", "Hiddify"} {
			if l := strings.Join(links(ua), "\n"); strings.Contains(l, " -> ") {
				t.Errorf("%s got chains it cannot read:\n%s", ua, l)
			}
		}
	})

	t.Run("Reality on Xray", func(t *testing.T) {
		// Hiddify cannot open it: no line through Psiphon or Tor, which only
		// Hiddify chains, and no Hiddify line through any other network; the
		// Clash and Xray apps open it and keep their copies
		var name, plain string // the straight config's name, and its link without the name
		lines := map[int64][]string{}
		for _, c := range srv.configsFor(user) {
			if c.InboundID == xr && c.Via == "" {
				name, plain = c.Name, strings.SplitN(c.Link, "#", 2)[0]
			}
			if id, ok := strings.CutPrefix(c.Via, entryVia); ok {
				lines[c.InboundID] = append(lines[c.InboundID], id)
			}
		}
		if name == "" {
			t.Fatal("no straight config of Reality on Xray on the user page")
		}
		if len(lines[xr]) != 0 || len(lines[vless]) != 6 {
			t.Errorf("Hiddify lines on the user page: on Reality on Xray %v, on the universal %v", lines[xr], lines[vless])
		}
		for _, l := range links("HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box") {
			if strings.HasPrefix(l, plain+"#") && strings.Contains(l, " -> ") {
				t.Errorf("Hiddify got a chain it cannot open: %s", l)
			}
		}
		if clash := get("mihomo/1.19.34", ""); !strings.Contains(clash, name+" · WARP") {
			t.Errorf("the Clash profile, which opens Reality on Xray, has no %q through WARP:\n%.600s", name, clash)
		}
		var cfgs []map[string]any
		if err := json.Unmarshal([]byte(get("v2rayNG/1.10.29", "?format=xray")), &cfgs); err != nil {
			t.Fatal(err)
		}
		warpCopy := false
		for _, c := range cfgs {
			warpCopy = warpCopy || c["remarks"] == name+" · WARP"
		}
		if !warpCopy {
			t.Errorf("the Xray JSON subscription has no %q through WARP", name)
		}
		code, out := owner.do("GET", "/entries", nil)
		if code != 200 {
			t.Fatal(code)
		}
		copies, _ := json.Marshal(out["copies"].(map[string]any)[itoa(xr)])
		for _, id := range []string{"warp", "masque", "local", "custom"} {
			if !strings.Contains(string(copies), `"id":"`+id+`"`) {
				t.Errorf("no copy through %s: %s", id, copies)
			}
		}
		if strings.Contains(string(copies), `"id":"psiphon"`) || strings.Contains(string(copies), `"id":"tor"`) {
			t.Errorf("copies through Psiphon or Tor, which only Hiddify chains: %s", copies)
		}
	})

	t.Run("the health check", func(t *testing.T) {
		// an entry config's first hop is in the app: the check probes the
		// straight configs only
		straight := false
		for _, tg := range srv.healthTargets(user) {
			if strings.HasPrefix(tg.Config.Via, entryVia) {
				t.Errorf("the check probes %s (%s)", tg.Config.Name, tg.Config.Via)
			}
			straight = straight || (tg.Config.InboundID == xr && tg.Config.Via == "")
		}
		if !straight {
			t.Error("the check has no straight Reality on Xray")
		}
	})

	t.Run("an app's own address", func(t *testing.T) {
		// the app the address is for decides (apps.go), not who fetches it
		own := func(ua, app string) string {
			body := get(ua, "/app/"+app)
			if b, err := base64.StdEncoding.DecodeString(body); err == nil {
				return string(b)
			}
			return body
		}
		hiddify := "HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box"
		if l := own(hiddify, "hiddify"); !strings.Contains(l, " -> psiphon://") || !strings.Contains(l, "mode=masque") {
			t.Errorf("Hiddify's own address has no chains:\n%s", l)
		}
		if l := own(hiddify, "v2rayng"); strings.Contains(l, " -> ") {
			t.Errorf("v2rayNG's address, fetched by Hiddify, has chains:\n%s", l)
		}
		if l := own("HiddifyNext/4.0.4 (android) like ClashMeta v2ray sing-box", "hiddify"); strings.Contains(l, " -> ") {
			t.Errorf("Hiddify 4.0.4 got chains:\n%s", l)
		}
		if body := own("mihomo/1.19.34", "stash"); strings.Contains(body, "dialer-proxy") {
			t.Errorf("Stash's own address has chains:\n%.400s", body)
		}
		if body := own("mihomo/1.19.34", "flclash"); !strings.Contains(body, `"dialer-proxy":"⤷ WARP"`) {
			t.Errorf("FlClash's own address has no chains:\n%.400s", body)
		}
	})

	t.Run("Clash", func(t *testing.T) {
		body := get("mihomo/1.19.34", "")
		for _, want := range []string{`"dialer-proxy":"⤷ WARP"`, `"type":"wireguard"`, `"amnezia-wg-option"`,
			`"dialer-proxy":"⤷ WARP MASQUE"`, `"type":"masque"`, `"public-key":"MFkw"`, `"server":"162.159.198.2"`,
			`"dialer-proxy":"⤷ Oblivion"`, `"type":"socks5"`, `"server":"proxy.example.net"`} {
			if !strings.Contains(body, want) {
				t.Errorf("no %s in\n%s", want, body)
			}
		}
		if strings.Contains(body, "· Psiphon") || strings.Contains(body, "· Tor") {
			t.Errorf("Psiphon or Tor in a Clash profile:\n%s", body)
		}
		if body := get("mihomo/1.19.10", ""); strings.Contains(body, "masque") || !strings.Contains(body, "· WARP") {
			t.Errorf("an older mihomo: WARP without MASQUE:\n%s", body)
		}
		if body := get("Stash/2.4.1 Clash/1.9.0", ""); strings.Contains(body, "dialer-proxy") {
			t.Errorf("Stash has no dialer-proxy:\n%s", body)
		}
	})

	var singKey string
	t.Run("sing-box", func(t *testing.T) {
		var prof struct {
			Outbounds []map[string]any `json:"outbounds"`
			Endpoints []map[string]any `json:"endpoints"`
		}
		if err := json.Unmarshal([]byte(get("SFA/1.12.4 (Android 14; sing-box 1.12.4)", "")), &prof); err != nil {
			t.Fatal(err)
		}
		detours := map[string]bool{}
		for _, o := range append(prof.Outbounds, prof.Endpoints...) {
			if d, _ := o["detour"].(string); d != "" {
				detours[d] = true
			}
			if o["tag"] == "⤷ WARP" {
				singKey, _ = o["private_key"].(string)
			}
			if o["type"] == "selector" {
				for _, tag := range o["outbounds"].([]any) {
					if strings.HasPrefix(tag.(string), "⤷") {
						t.Errorf("a first hop in the selector: %v", tag)
					}
				}
			}
		}
		if !detours["⤷ WARP"] || !detours["⤷ Oblivion"] || !detours["⤷ Office"] || singKey == "" {
			var tags []any
			for _, o := range append(prof.Outbounds, prof.Endpoints...) {
				tags = append(tags, o["tag"], o["detour"])
			}
			t.Errorf("detours %v, WARP endpoint key %q, tags %v", detours, singKey, tags)
		}
	})

	t.Run("Xray JSON", func(t *testing.T) {
		var cfgs []map[string]any
		if err := json.Unmarshal([]byte(get("v2rayNG/1.10.29", "?format=xray")), &cfgs); err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, c := range cfgs {
			name, _ := c["remarks"].(string)
			outs := c["outbounds"].([]any)
			proxy := outs[0].(map[string]any)
			dp := ""
			if ss, ok := proxy["streamSettings"].(map[string]any); ok {
				if so, ok := ss["sockopt"].(map[string]any); ok {
					dp, _ = so["dialerProxy"].(string)
				}
			}
			switch {
			case strings.HasSuffix(name, "· WARP"):
				found++
				b, _ := json.Marshal(outs)
				if dp != "entry" || !strings.Contains(string(b), `"protocol":"wireguard"`) || !strings.Contains(string(b), `"noises"`) {
					t.Errorf("%s: %s", name, b)
				}
			case strings.HasSuffix(name, "· Office"), strings.HasSuffix(name, "· Oblivion"):
				found++
				if dp != "entry" {
					t.Errorf("%s dials straight", name)
				}
			case strings.Contains(name, "Psiphon"), strings.Contains(name, "· Tor"), strings.Contains(name, "MASQUE"):
				t.Errorf("Xray cannot run %s", name)
			}
		}
		if found < 4 {
			t.Errorf("%d entry configs in the Xray subscription", found)
		}
	})

	t.Run("a WARP device per app", func(t *testing.T) {
		wg, _ := st.EntryWarps(user.ID, warp.WireGuard)
		mq, _ := st.EntryWarps(user.ID, warp.MASQUE)
		if len(wg) != 2 || len(mq) != 1 {
			t.Fatalf("%d WireGuard and %d MASQUE devices (three apps, a limit of two devices)", len(wg), len(mq))
		}
		if wg[0].Account == wg[1].Account {
			t.Error("two apps got one device")
		}
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("User-Agent", "SFA/1.12.4 (Android 14; sing-box 1.12.4)")
		mine := false
		for _, e := range wg {
			var a warp.Account
			json.Unmarshal([]byte(e.Account), &a)
			mine = mine || (e.Client == entryClient(req) && a.PrivateKey == singKey)
		}
		if !mine {
			t.Errorf("sing-box's WARP is not the device handed to it")
		}
		var again struct {
			Endpoints []map[string]any `json:"endpoints"`
		}
		json.Unmarshal([]byte(get("SFA/1.12.4 (Android 14; sing-box 1.12.4)", "")), &again)
		for _, e := range again.Endpoints {
			if e["tag"] == "⤷ WARP" && e["private_key"] != singKey {
				t.Error("the same app got another device on the next update")
			}
		}
		if wg2, _ := st.EntryWarps(user.ID, warp.WireGuard); len(wg2) != 2 {
			t.Errorf("the pool grew past the device limit: %d", len(wg2))
		}
	})

	t.Run("a protocol's switch", func(t *testing.T) {
		if code, out := owner.do("PUT", "/inbounds/"+itoa(vless)+"/entries", map[string]any{"off": []string{"psiphon", "nonsense"}}); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		var psiphon, tor, others bool
		for _, l := range links("HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box") {
			if strings.HasPrefix(l, "vless://") {
				psiphon = psiphon || strings.Contains(l, "psiphon://")
				tor = tor || strings.Contains(l, "tor://")
			} else {
				others = others || strings.Contains(l, "psiphon://")
			}
		}
		if psiphon || !tor || !others {
			t.Errorf("VLESS through Psiphon %v (turned off), through Tor %v; another protocol through Psiphon %v", psiphon, tor, others)
		}
		code, out := owner.do("GET", "/entries", nil)
		if code != 200 {
			t.Fatal(code)
		}
		copies, _ := json.Marshal(out["copies"].(map[string]any)[itoa(vless)])
		if !strings.Contains(string(copies), `{"id":"psiphon","name":"Psiphon","on":false}`) || !strings.Contains(string(copies), `{"id":"tor","name":"Tor","on":true}`) {
			t.Errorf("copies: %s", copies)
		}
		hy, _ := json.Marshal(out["copies"].(map[string]any)[itoa(hy2)])
		if strings.Contains(string(hy), "psiphon") || !strings.Contains(string(hy), "warp") {
			t.Errorf("Hysteria2's copies: %s", hy)
		}
	})

	t.Run("user page", func(t *testing.T) {
		page := get("Mozilla/5.0 (Linux; Android 14) Chrome/130.0 Mobile", "")
		if !strings.Contains(page, "Connects to Cloudflare WARP first") && !strings.Contains(page, "اول به WARP کلادفلر وصل می‌شود") {
			t.Error("the page does not say which apps open an entry config")
		}
	})

	// no form of an outbound is read by every Xray: before 25.10.15 only the one
	// with a list of servers, from 26.12.22 on only the flat one
	t.Run("Xray JSON of old and new apps", func(t *testing.T) {
		for ua, nested := range map[string]bool{
			"v2rayNG/1.10.23": true, "v2rayNG/1.8.5": true, "v2rayN/7.14.12": true,
			"v2rayNG/1.10.24": false, "v2rayNG/2.4.9": false, "v2rayN/7.15.4": false, "v2rayN/8.0.1": false, "Streisand": false, "": false,
		} {
			var cfgs []struct {
				Outbounds []struct {
					Protocol string         `json:"protocol"`
					Settings map[string]any `json:"settings"`
				} `json:"outbounds"`
			}
			if err := json.Unmarshal([]byte(get(ua, "?format=xray")), &cfgs); err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, c := range cfgs {
				for _, o := range c.Outbounds {
					list := map[string]string{"vless": "vnext", "vmess": "vnext", "trojan": "servers", "shadowsocks": "servers", "socks": "servers", "http": "servers"}[o.Protocol]
					if list == "" {
						continue
					}
					seen[o.Protocol] = true
					if (o.Settings[list] != nil) != nested || (o.Settings["address"] != nil) == nested {
						t.Errorf("%q cannot read its %s: %v", ua, o.Protocol, o.Settings)
					}
				}
			}
			if !seen["vless"] || !seen["socks"] {
				t.Errorf("the test needs a VLESS config and a SOCKS entry: %v", seen)
			}
		}

	})
}
