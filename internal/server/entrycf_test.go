package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// edgeFake is Cloudflare's API as far as the tunnel and the Worker use it.
type edgeFake struct {
	mu      sync.Mutex
	tunnels []map[string]any
	records []cdn.Record
	scripts map[string]string
	dev     []string // scripts with workers.dev on
	domains []map[string]any
}

func fakeCloudflareEdge(t *testing.T) (*httptest.Server, *edgeFake) {
	f := &edgeFake{scripts: map[string]string{}}
	ok := func(w http.ResponseWriter, result any) {
		json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": result})
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-token" {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []any{map[string]any{"code": 10000, "message": "Authentication error"}}})
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/client/v4")
		switch {
		case r.Method == "GET" && p == "/zones":
			if r.URL.Query().Get("name") == "example.com" {
				ok(w, []map[string]any{{"id": "z1", "name": "example.com", "status": "active"}})
			} else {
				ok(w, []any{})
			}
		case r.Method == "GET" && p == "/zones/z1":
			ok(w, map[string]any{"id": "z1", "account": map[string]any{"id": "acc1"}})
		case r.Method == "GET" && p == "/accounts":
			ok(w, []map[string]any{{"id": "acc1"}})
		case r.Method == "POST" && p == "/accounts/acc1/cfd_tunnel":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.tunnels = append(f.tunnels, body)
			ok(w, map[string]any{"id": "tun-1", "name": body["name"]})
		case r.Method == "GET" && p == "/accounts/acc1/cfd_tunnel/tun-1":
			ok(w, map[string]any{"id": "tun-1"})
		case r.Method == "GET" && p == "/zones/z1/dns_records":
			var out []cdn.Record
			for _, rec := range f.records {
				if rec.Name == r.URL.Query().Get("name") {
					out = append(out, rec)
				}
			}
			ok(w, out)
		case r.Method == "POST" && p == "/zones/z1/dns_records":
			var rec cdn.Record
			json.NewDecoder(r.Body).Decode(&rec)
			rec.ID = "rec-" + rec.Name
			f.records = append(f.records, rec)
			ok(w, rec)
		case r.Method == "PUT" && strings.HasPrefix(p, "/accounts/acc1/workers/scripts/"):
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("the script is not a form: %v", err)
			}
			var meta map[string]any
			json.Unmarshal([]byte(r.FormValue("metadata")), &meta)
			if meta["main_module"] != "worker.js" {
				t.Errorf("metadata %v", meta)
			}
			if fh := r.MultipartForm.File["worker.js"]; len(fh) == 1 {
				fd, _ := fh[0].Open()
				b, _ := io.ReadAll(fd)
				fd.Close()
				f.scripts[strings.TrimPrefix(p, "/accounts/acc1/workers/scripts/")] = string(b)
			}
			ok(w, map[string]any{})
		case r.Method == "GET" && p == "/accounts/acc1/workers/subdomain":
			ok(w, map[string]any{"subdomain": "team"})
		case r.Method == "POST" && strings.HasSuffix(p, "/subdomain"):
			f.dev = append(f.dev, strings.TrimSuffix(strings.TrimPrefix(p, "/accounts/acc1/workers/scripts/"), "/subdomain"))
			ok(w, map[string]any{})
		case r.Method == "PUT" && p == "/accounts/acc1/workers/domains":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.domains = append(f.domains, body)
			ok(w, map[string]any{})
		default:
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []any{map[string]any{"code": 7003, "message": "no route " + r.Method + " " + p}}})
		}
	}))
	t.Cleanup(ts.Close)
	return ts, f
}

// The tunnel and the Worker give plain configs at Cloudflare's names to every
// app, and cloudflared gets a route per protocol path (or one protocol, for a
// quick tunnel).
func TestEntryEdge(t *testing.T) {
	install := installCloudflared
	installCloudflared = func(string) error { return errors.New("no downloads in tests") }
	defer func() { installCloudflared = install }()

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
	// a certificate of the owner's own: the Worker reaches the server by name
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(cert, []byte("cert"), 0o600)
	os.WriteFile(key, []byte("key"), 0o600)
	st.SetSetting("cert_file", cert)
	st.SetSetting("key_file", key)
	st.SetSetting("cert_mode", "manual")
	cf, fake := fakeCloudflareEdge(t)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), CloudflareAPI: cf.URL + "/client/v4"}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	add := func(preset string) *store.Inbound {
		code, out := owner.do("POST", "/inbounds", map[string]any{"preset": preset, "nodeId": 0, "params": map[string]any{}})
		if code != 200 {
			t.Fatalf("%s: %d %v", preset, code, out)
		}
		in, err := st.InboundByID(int64(out["inbound"].(map[string]any)["id"].(float64)))
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	ws, grpc, xh := add("vless-ws-tls"), add("vless-grpc-tls"), add("vless-xhttp-tls")
	add("vless-reality-vision")
	st.CreateUser(&store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789",
		Enabled: true, ResetPeriod: "none"})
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
	links := func(ua, through string) []string {
		b, err := base64.StdEncoding.DecodeString(get(ua, ""))
		if err != nil {
			t.Fatalf("%s: not base64", ua)
		}
		var out []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if strings.Contains(l, through) {
				out = append(out, l)
			}
		}
		return out
	}
	put := func(nets map[string]any) (int, map[string]any) {
		return owner.do("PUT", "/entries", map[string]any{"nets": nets})
	}

	// no token yet: the named tunnel says where to put one
	if code, out := put(map[string]any{"tunnel": map[string]any{"on": true, "mode": "named", "host": "tunnel.example.com"}}); code != 400 || !strings.Contains(out["error"].(string), "Domains page") {
		t.Fatalf("a named tunnel without a token: %d %v", code, out)
	}
	if code, _ := put(map[string]any{"tunnel": map[string]any{"on": true, "mode": "named", "host": "not a name"}}); code != 400 {
		t.Error("a tunnel name that is no name was taken")
	}
	st.SetSetting(cfTokenSetting, "cf-token")
	if code, out := put(map[string]any{
		"tunnel": map[string]any{"on": true, "mode": "named", "host": "Tunnel.Example.com"},
		"worker": map[string]any{"on": true},
	}); code != 200 {
		t.Fatalf("tunnel and Worker: %d %v", code, out)
	}

	t.Run("made at Cloudflare", func(t *testing.T) {
		if len(fake.tunnels) != 1 || fake.tunnels[0]["config_src"] != "local" || fake.tunnels[0]["tunnel_secret"] == "" {
			t.Fatalf("tunnels: %v", fake.tunnels)
		}
		if len(fake.records) != 1 || fake.records[0].Type != "CNAME" || fake.records[0].Name != "tunnel.example.com" ||
			fake.records[0].Content != "tun-1.cfargotunnel.com" || !fake.records[0].Proxied {
			t.Errorf("records: %+v", fake.records)
		}
		m := srv.edgeMade()
		script := fake.scripts[m.Worker]
		if !strings.Contains(script, `const ORIGIN = "vpn.example.com";`) || !strings.Contains(script, "X-Forwarded-For") {
			t.Errorf("worker %q: %s", m.Worker, script)
		}
		if len(fake.dev) != 1 || fake.dev[0] != m.Worker || m.WHost != m.Worker+".team.workers.dev" {
			t.Errorf("workers.dev: %v %+v", fake.dev, m)
		}
		// saving again changes nothing at Cloudflare
		put(map[string]any{"tunnel": map[string]any{"on": true, "mode": "named", "host": "tunnel.example.com"}, "worker": map[string]any{"on": true}})
		if len(fake.tunnels) != 1 || len(fake.records) != 1 || len(fake.scripts) != 1 {
			t.Errorf("made again: %d tunnels, %d records, %d scripts", len(fake.tunnels), len(fake.records), len(fake.scripts))
		}
		// the panel never sees the tunnel's secret
		code, view := owner.do("GET", "/entries", nil)
		raw, _ := json.Marshal(view)
		if code != 200 || strings.Contains(string(raw), m.Secret) {
			t.Errorf("the entries view shows the secret: %s", raw)
		}
		edge, _ := view["edge"].(map[string]any)
		if tun, _ := edge["tunnel"].(map[string]any); tun["host"] != "tunnel.example.com" {
			t.Errorf("edge view: %v", edge)
		}
	})

	t.Run("plain configs in every app", func(t *testing.T) {
		host := srv.edgeMade().WHost
		for _, ua := range []string{"v2rayNG/1.10.29", "HiddifyNext/5.9.15 (android) like ClashMeta v2ray sing-box", "Streisand/1.6", "Happ/3.1"} {
			tun := links(ua, "@tunnel.example.com:443")
			if len(tun) != 3 {
				t.Errorf("%s: %d configs through the tunnel, want 3 (WebSocket, gRPC, XHTTP):\n%s", ua, len(tun), strings.Join(tun, "\n"))
			}
			for _, l := range tun {
				if strings.Contains(l, " -> ") || !strings.Contains(l, "sni=tunnel.example.com") || !strings.Contains(l, "Tunnel") {
					t.Errorf("%s: %s", ua, l)
				}
			}
			wk := links(ua, "@"+host+":443")
			if len(wk) != 1 || !strings.Contains(wk[0], "path=%2F"+itoa(int64(ws.Port))+"%2F") || !strings.Contains(wk[0], "type=ws") {
				t.Errorf("%s: through the Worker: %v", ua, wk)
			}
		}
		var prof struct {
			Outbounds []map[string]any `json:"outbounds"`
		}
		json.Unmarshal([]byte(get("SFA/1.12.4 (Android 14; sing-box 1.12.4)", "")), &prof)
		n := 0
		for _, o := range prof.Outbounds {
			if o["server"] == "tunnel.example.com" {
				n++
				if o["detour"] != nil {
					t.Errorf("a tunnel config with a first hop: %v", o)
				}
			}
		}
		if n == 0 {
			t.Error("sing-box has no config through the tunnel")
		}
		if body := get("mihomo/1.19.34", ""); !strings.Contains(body, `"server":"tunnel.example.com"`) {
			t.Error("Clash has no config through the tunnel")
		}
		if page := get("Mozilla/5.0 (Linux; Android 14) Chrome/130.0 Mobile", ""); !strings.Contains(page, "Cloudflare Tunnel") && !strings.Contains(page, "تونل کلادفلر") {
			t.Error("the user page says nothing of the tunnel configs")
		}
	})

	t.Run("cloudflared routes", func(t *testing.T) {
		run := filepath.Join(dir, "run")
		args, files, why := srv.tunnelArgs(srv.entryNets()[entryTunnel], run)
		if why != "" || len(args) != 5 || args[0] != "tunnel" || args[2] != "--config" || args[4] != "run" {
			t.Fatalf("named flags: %v (%s)", args, why)
		}
		var cfg struct {
			Tunnel  string           `json:"tunnel"`
			Creds   string           `json:"credentials-file"`
			Ingress []map[string]any `json:"ingress"`
		}
		if err := json.Unmarshal(files[args[3]], &cfg); err != nil || cfg.Tunnel != "tun-1" {
			t.Fatalf("config %s: %v", files[args[3]], err)
		}
		var cred map[string]string
		json.Unmarshal(files[cfg.Creds], &cred)
		if cred["TunnelID"] != "tun-1" || cred["AccountTag"] != "acc1" || cred["TunnelSecret"] == "" {
			t.Errorf("credentials: %v", cred)
		}
		if len(cfg.Ingress) != 4 || cfg.Ingress[3]["service"] != "http_status:404" {
			t.Fatalf("ingress: %v", cfg.Ingress)
		}
		// two protocols may share a TLS port (the front sends each on by path)
		byPath := func(in *store.Inbound, key string) map[string]any {
			want := strings.Trim(in.Str(key), "/")
			for _, r := range cfg.Ingress[:3] {
				if r["hostname"] != "tunnel.example.com" || r["service"] != "https://127.0.0.1:"+itoa(int64(in.Port)) {
					continue
				}
				if p := r["path"].(string); p == "^/"+want+"(/.*)?$" {
					return r
				}
			}
			return nil
		}
		wsRule := byPath(ws, "path")
		if wsRule == nil || wsRule["originRequest"].(map[string]any)["noTLSVerify"] != true || wsRule["originRequest"].(map[string]any)["originServerName"] != "vpn.example.com" {
			t.Errorf("WebSocket rule: %v in %v", wsRule, cfg.Ingress)
		}
		if g := byPath(grpc, "serviceName"); g == nil || g["originRequest"].(map[string]any)["http2Origin"] != true {
			t.Errorf("gRPC rule: %v in %v", g, cfg.Ingress)
		}
		if x := byPath(xh, "path"); x == nil {
			t.Errorf("no XHTTP rule in %v", cfg.Ingress)
		}
	})

	t.Run("a protocol's switch", func(t *testing.T) {
		owner.do("PUT", "/inbounds/"+itoa(ws.ID)+"/entries", map[string]any{"off": []string{"tunnel"}})
		defer owner.do("PUT", "/inbounds/"+itoa(ws.ID)+"/entries", map[string]any{"off": []string{}})
		if tun := links("v2rayNG/1.10.29", "@tunnel.example.com:443"); len(tun) != 2 {
			t.Errorf("%d configs through the tunnel after the WebSocket's was turned off", len(tun))
		}
		_, view := owner.do("GET", "/entries", nil)
		copies, _ := view["copies"].(map[string]any)
		raw, _ := json.Marshal(copies[itoa(ws.ID)])
		if !strings.Contains(string(raw), `"id":"tunnel","name":"Tunnel","on":false`) || !strings.Contains(string(raw), `"id":"worker"`) {
			t.Errorf("WebSocket's copies: %s", raw)
		}
	})

	t.Run("quick tunnel", func(t *testing.T) {
		if code, out := put(map[string]any{"tunnel": map[string]any{"on": true}}); code != 200 {
			t.Fatalf("quick: %d %v", code, out)
		}
		if tun := links("v2rayNG/1.10.29", "trycloudflare.com"); len(tun) != 0 {
			t.Errorf("configs before the tunnel has a name: %v", tun)
		}
		run := filepath.Join(dir, "run")
		args, _, _ := srv.tunnelArgs(srv.entryNets()[entryTunnel], run)
		if strings.Join(args[4:], " ") != "--url https://127.0.0.1:"+itoa(int64(ws.Port))+" --no-tls-verify --origin-server-name vpn.example.com" {
			t.Errorf("quick flags: %v", args)
		}
		srv.tunnelCore().OnLine("2026-12-03T10:00:00Z INF |  https://fancy-words-here.trycloudflare.com                                 |")
		tun := links("v2rayNG/1.10.29", "@fancy-words-here.trycloudflare.com:443")
		if len(tun) != 1 || !strings.Contains(tun[0], "type=ws") {
			t.Errorf("through the quick tunnel: %v", tun)
		}
		put(map[string]any{"tunnel": map[string]any{"on": true, "inbound": xh.ID}})
		if args, _, _ := srv.tunnelArgs(srv.entryNets()[entryTunnel], run); !strings.Contains(strings.Join(args, " "), ":"+itoa(int64(xh.Port))) {
			t.Errorf("the quick tunnel does not carry the chosen XHTTP: %v", args)
		}
		put(map[string]any{"tunnel": map[string]any{"on": true, "inbound": grpc.ID}}) // gRPC cannot go: the first that can
		if args, _, _ := srv.tunnelArgs(srv.entryNets()[entryTunnel], run); !strings.Contains(strings.Join(args, " "), ":"+itoa(int64(ws.Port))) {
			t.Errorf("a quick tunnel for gRPC: %v", args)
		}
	})
}

func TestQuickTunnelName(t *testing.T) {
	for line, want := range map[string]string{
		"2026-12-03T10:00:00Z INF |  https://some-words-1.trycloudflare.com   |":       "some-words-1.trycloudflare.com",
		"2026-12-03T10:00:00Z INF Requesting new quick Tunnel on trycloudflare.com...": "",
		"POST https://api.trycloudflare.com/tunnel":                                    "",
	} {
		got := ""
		if m := quickRe.FindStringSubmatch(line); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}
