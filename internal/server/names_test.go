package server

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/front"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// Each protocol picks the names users get configs through.
func TestProtocolNameChoice(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("sub_title", "")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	domains.Save(st, domains.List{Domains: []domains.Domain{
		{Name: "panel.example.com", Role: domains.Direct, Configs: true},
		{Name: "cdn1.example.com", Role: domains.CDN, Configs: true},
		{Name: "cdn2.example.com", Role: domains.CDN, Configs: true},
	}})
	relay := &store.Node{Name: "iran", Address: "198.51.100.7", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward,
		Names: []store.NodeName{{Name: "ir1.example.org", Role: domains.Direct, Configs: true}, {Name: "ir2.example.org", Role: domains.Direct, Configs: true}}}
	if err := st.CreateNode(relay); err != nil {
		t.Fatal(err)
	}
	ws := &store.Inbound{Preset: "vless-ws-tls", Port: 2087, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-ws-tls"), nil, "panel.example.com")}
	st.CreateInbound(ws)
	u := &store.User{Name: "ali", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
	st.CreateUser(u)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}

	// every way to reach it is offered
	code, out := owner.do("GET", "/inbounds/"+strconv.FormatInt(ws.ID, 10)+"/names", nil)
	var keys []string
	for _, o := range out["options"].([]any) {
		keys = append(keys, o.(map[string]any)["key"].(string))
	}
	want := "@direct,cdn1.example.com,cdn2.example.com,@relay:" + strconv.FormatInt(relay.ID, 10) + ",ir1.example.org,ir2.example.org"
	if code != 200 || strings.Join(keys, ",") != want {
		t.Fatalf("options: %d %v", code, keys)
	}
	addrs := func() string {
		var got []string
		for _, c := range srv.configsFor(u) {
			if i := strings.Index(c.Link, "@"); i > 0 {
				got = append(got, c.Link[i+1:strings.IndexAny(c.Link[i:], ":")+i])
			}
		}
		return strings.Join(got, ",")
	}
	if a := addrs(); !strings.Contains(a, "cdn1.example.com") || !strings.Contains(a, "cdn2.example.com") || !strings.Contains(a, "ir2.example.org") {
		t.Fatalf("nothing picked gives every name: %s", a)
	}
	// one CDN name and one relay name only
	ws.Params["names"] = []any{"cdn2.example.com", "IR1.example.org"}
	st.UpdateInbound(ws)
	if a := addrs(); a != "cdn2.example.com,ir1.example.org" {
		t.Errorf("picked: %s", a)
	}
	// the subscription follows too
	links := strings.Join(srv.subLinks(nil, u, time.Now().Unix()), "\n")
	if strings.Contains(links, "cdn1.example.com") || strings.Contains(links, "198.51.100.7") || !strings.Contains(links, "@cdn2.example.com:") {
		t.Errorf("subscription: %s", links)
	}
	// saved through the API like any parameter
	code, _ = owner.do("PUT", "/inbounds/"+strconv.FormatInt(ws.ID, 10), map[string]any{"params": map[string]any{"names": []string{"@direct"}}})
	if in, _ := st.InboundByID(ws.ID); code != 200 || len(pickedNames(in)) != 1 {
		t.Errorf("saved: %d %v", code, in.Params["names"])
	}
}

// On the panel's port the panel's HTTPS server hands a CDN protocol's path to it.
func TestFrontOnPanelPort(t *testing.T) {
	var gotIP, gotPath, gotHost string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIP, gotPath, gotHost = r.Header.Get("CF-Connecting-IP"), r.URL.Path, r.Host
		io.WriteString(w, "protocol")
	}))
	defer backend.Close()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	srv.Mgr.Front.Apply(map[int][]front.Route{443: {{Path: "/abc", Addr: strings.TrimPrefix(backend.URL, "http://")}}}, 443, "", "")
	defer srv.Mgr.Front.Close()
	h := srv.Handler()

	req := httptest.NewRequest("GET", "https://cdn.example.com/abc/x?ed=2048", nil)
	req.TLS, req.RemoteAddr = &tls.ConnectionState{}, "203.0.113.9:5555"
	req.Header.Set("CF-Connecting-IP", "1.2.3.4") // not from Cloudflare: not believed
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Body.String() != "protocol" || gotPath != "/abc/x" || gotIP != "203.0.113.9" || gotHost != "cdn.example.com" {
		t.Errorf("proxied: %q path %s ip %s host %s", w.Body.String(), gotPath, gotIP, gotHost)
	}
	// the panel keeps every other path, and plain HTTP never reaches the protocol
	for _, r := range []*http.Request{httptest.NewRequest("GET", "https://cdn.example.com/abcd", nil), httptest.NewRequest("GET", "http://cdn.example.com/abc", nil)} {
		if r.URL.Scheme == "https" {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.String() == "protocol" {
			t.Errorf("%s reached the protocol", r.URL)
		}
	}
}
