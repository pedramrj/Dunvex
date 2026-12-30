package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// fakeCloudflare answers WARP's registration API the way Cloudflare does.
func fakeCloudflare(t *testing.T) *httptest.Server {
	t.Helper()
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/reg":
			w.Write([]byte(`{"id":"dev-9","token":"tok-9","account":{"account_type":"free"},"config":{"client_id":"BAUG",
			"peers":[{"public_key":"bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=","endpoint":{"v4":"162.159.192.5:0","ports":[2408]}}],
			"interface":{"addresses":{"v4":"172.16.0.2","v6":"2606:4700:110:1::2"}}}}`))
		case r.Method == "PATCH" && r.URL.Path == "/reg/dev-9":
			w.Write([]byte(`{"warp_enabled":true,"config":{"peers":[{"public_key":"-----BEGIN PUBLIC KEY-----\nMFkw\n-----END PUBLIC KEY-----\n",
			"endpoint":{"v4":"162.159.198.2:0","v6":"[2606:4700:103::2]:0"}}],"interface":{"addresses":{"v4":"172.16.0.2","v6":"2606:4700:110:1::2"}}}}`))
		case r.Method == "DELETE" && r.URL.Path == "/reg/dev-9":
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cf.Close)
	return cf
}

// sentRouting is the routing a node is sent.
func sentRouting(t *testing.T, srv *Server, n *store.Node) routing.Settings {
	t.Helper()
	var set routing.Settings
	if raw := srv.desired(n).Settings["routing"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &set); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
	}
	return set
}

// Every server can turn WARP on or off on its own, with its own choice, or
// follow the one shared by all servers.
func TestWarpPerServer(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	srv.WarpAPI = fakeCloudflare(t).URL
	fra := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	hel := &store.Node{Name: "Helsinki", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	relay := &store.Node{Name: "Tehran", Address: "198.51.100.9", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward}
	for _, n := range []*store.Node{fra, hel, relay} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	// Frankfurt reports its own WARP device; Helsinki one that failed
	srv.hub().state(fra.ID).Status = &node.Status{Warp: &node.WarpState{Device: &routing.Device{Transport: "masque", AddressV4: "172.16.0.9"}}}
	srv.hub().state(hel.ID).Status = &node.Status{Warp: &node.WarpState{Error: "Cloudflare did not answer"}}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	servers := func(out map[string]any) map[float64]map[string]any {
		m := map[float64]map[string]any{}
		list, _ := out["servers"].([]any)
		for _, v := range list {
			s := v.(map[string]any)
			m[s["id"].(float64)] = s
		}
		return m
	}

	code, out := owner.do("GET", "/routing", nil)
	list := servers(out)
	if code != 200 || len(list) != 3 || list[0] == nil || list[float64(fra.ID)] == nil || list[float64(relay.ID)] != nil {
		t.Fatalf("the servers: %d %v", code, out["servers"])
	}
	if list[0]["own"] != nil || list[0]["device"] != nil || list[float64(fra.ID)]["own"] != nil {
		t.Errorf("at first every server follows the shared choice: %v", out["servers"])
	}
	if d, _ := list[float64(fra.ID)]["device"].(map[string]any); d == nil || d["addressV4"] != "172.16.0.9" {
		t.Errorf("Frankfurt's device: %v", list[float64(fra.ID)])
	}
	if list[float64(hel.ID)]["error"] != "Cloudflare did not answer" || list[float64(hel.ID)]["reported"] != true {
		t.Errorf("Helsinki's error: %v", list[float64(hel.ID)])
	}

	// everything through WARP on Frankfurt, Iranian sites through it on the
	// servers on the shared choice, WARP off here: this server needs no device
	code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "warp", "warp": "off"},
		"servers": map[string]any{"0": map[string]any{"warp": "off"}, itoa(fra.ID): map[string]any{"warp": "all", "directDomains": []string{"https://MyBank.com/"}}}})
	if code != 200 {
		t.Fatalf("WARP on one node: %d %v", code, out)
	}
	if own := servers(out)[float64(fra.ID)]["own"].(map[string]any); own["warp"] != "all" || own["directDomains"].([]any)[0] != "mybank.com" {
		t.Errorf("Frankfurt's own choice: %v", own)
	}
	if set := sentRouting(t, srv, fra); set.Warp != routing.WarpAll || set.Domestic != routing.DomesticWarp || set.DirectDomains[0] != "mybank.com" {
		t.Errorf("Frankfurt is sent %+v", set)
	}
	if set := sentRouting(t, srv, hel); set.Warp != routing.WarpOff || set.Domestic != routing.DomesticWarp {
		t.Errorf("Helsinki follows the shared choice: %+v", set)
	}
	if set := routing.For(st, 0); set.UsesWarp() || set.Domestic != routing.DomesticDirect {
		t.Errorf("WARP is off here, Iranian sites included: %+v", set)
	}
	// back on the shared choice, this server would send Iranian sites through
	// a WARP it does not have
	code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "warp", "warp": "off"},
		"servers": map[string]any{"0": nil, itoa(fra.ID): map[string]any{"warp": "all"}}})
	if code != 400 || !strings.Contains(out["error"].(string), "WARP on first") {
		t.Errorf("Iranian sites through WARP here without a device: %d %v", code, out)
	}
	code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct", "warp": "sites", "warpGroups": []string{"ai"}},
		"servers": map[string]any{"0": map[string]any{"warp": "off"}, "9999": map[string]any{"warp": "all"}, itoa(relay.ID): map[string]any{"warp": "all"}}})
	if code != 200 {
		t.Fatalf("WARP for every server but this one: %d %v", code, out)
	}
	if routing.For(st, 0).UsesWarp() || sentRouting(t, srv, fra).Warp != routing.WarpSites || sentRouting(t, srv, hel).Warp != routing.WarpSites {
		t.Errorf("shared sites, off here: %+v / %+v", routing.For(st, 0), sentRouting(t, srv, fra))
	}
	if ch := routing.Choices(st); len(ch) != 1 {
		t.Errorf("choices for servers that do not exist, or relays, were kept: %+v", ch)
	}
	if srv.desired(relay).Settings["routing"] != "" {
		t.Error("a relay was sent routing")
	}
	// a choice that cannot work is refused, and nothing is saved
	code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct", "warp": "off"},
		"servers": map[string]any{itoa(hel.ID): map[string]any{"warp": "sites"}}})
	if code != 400 || !strings.Contains(out["error"].(string), "Helsinki") || routing.Load(st).Warp != routing.WarpSites {
		t.Errorf("an empty choice: %d %v", code, out)
	}
	// without "servers" the choices stay as they are
	if code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct", "warp": "sites", "warpGroups": []string{"ai", "netflix"}}}); code != 200 || len(routing.Choices(st)) != 1 {
		t.Errorf("the choices were lost: %d %v", code, out)
	}

	// this server's device: turned on, then removed again; the others keep WARP
	if code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct", "warp": "sites", "warpGroups": []string{"ai"}}, "servers": map[string]any{}}); code != 400 {
		t.Errorf("following the shared choice without a device: %d %v", code, out)
	}
	if code, out = owner.do("POST", "/routing/warp", nil); code != 200 || servers(out)[0]["device"] == nil {
		t.Fatalf("register: %d %v", code, out)
	}
	if code, out = owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"iran": "direct", "warp": "sites", "warpGroups": []string{"ai"}}, "servers": map[string]any{}}); code != 200 || !routing.For(st, 0).UsesWarp() {
		t.Fatalf("every server on the shared choice: %d %v", code, out)
	}
	code, out = owner.do("DELETE", "/routing/warp", nil)
	set, _ := out["settings"].(map[string]any)
	if code != 200 || set["warp"] != "sites" || routing.For(st, 0).UsesWarp() || sentRouting(t, srv, fra).Warp != routing.WarpSites {
		t.Errorf("removing this server's device turns WARP off here only: %d %v / %+v", code, set, routing.Choices(st))
	}
	if own, _ := servers(out)[0]["own"].(map[string]any); own == nil || own["warp"] != "off" {
		t.Errorf("this server now has WARP off of its own: %v", servers(out)[0])
	}
}

// dnsOf stands for a server's resolver: its own DNS may have been chosen.
type dnsOf []string

func (d dnsOf) Port(string, map[int]bool) int { return 0 }
func (d dnsOf) State(choice string) resolver.State {
	switch choice {
	case resolver.HTTPS:
		return resolver.State{Secure: true}
	case resolver.System:
		return resolver.State{}
	}
	return resolver.State{Own: d}
}

// The Routing page shows which servers keep a DNS that may have been chosen,
// and its switch goes to all of them. Whoever does not know the switch, an
// older page or a script, leaves it as it is.
func TestHowTheServersLookNamesUp(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	dir := t.TempDir()
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	srv.Mgr.Names = dnsOf{"203.0.113.53"}
	fra := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	old := &store.Node{Name: "Helsinki", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	for _, n := range []*store.Node{fra, old} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	srv.hub().state(fra.ID).Status = &node.Status{Names: &resolver.State{Own: []string{"198.51.100.53"}}}
	srv.hub().state(old.ID).Status = &node.Status{}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	read := func(code int, out map[string]any) (choice any, names []string) {
		t.Helper()
		if code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		for _, v := range out["servers"].([]any) {
			b, _ := json.Marshal(v.(map[string]any)["names"])
			names = append(names, string(b))
		}
		set, _ := out["settings"].(map[string]any)
		return set["names"], names
	}
	put := func(names any) (any, []string) {
		t.Helper()
		set := map[string]any{"domestic": "direct", "warp": "off"}
		if names != nil {
			set["names"] = names
		}
		return read(owner.do("PUT", "/routing", map[string]any{"settings": set}))
	}
	choice, names := read(owner.do("GET", "/routing", nil))
	if want := []string{`{"own":["203.0.113.53"],"secure":false}`, `{"own":["198.51.100.53"],"secure":false}`, `null`}; choice != "" || !reflect.DeepEqual(names, want) {
		t.Errorf("before anybody chose: %v %v", choice, names)
	}
	if choice, names = put("https"); choice != "https" || names[0] != `{"secure":true}` || sentRouting(t, srv, fra).Names != "https" {
		t.Errorf("switched on: %v %v, Frankfurt is sent %q", choice, names, sentRouting(t, srv, fra).Names)
	}
	if choice, _ = put(nil); choice != "https" {
		t.Errorf("an older page changed the choice to %v", choice)
	}
	if code, out := owner.do("PUT", "/routing", map[string]any{"settings": map[string]any{"names": "maybe"}}); code != 400 {
		t.Errorf("an unknown choice: %d %v", code, out)
	}
	if choice, names = put("system"); choice != "system" || names[0] != `{"secure":false}` || sentRouting(t, srv, fra).Names != "system" {
		t.Errorf("switched off: %v %v", choice, names)
	}
	if choice, _ = put(""); choice != "" || sentRouting(t, srv, fra).Names != "" {
		t.Errorf("left to the servers again: %v", choice)
	}
}
