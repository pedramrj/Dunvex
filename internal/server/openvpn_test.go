package server

import (
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestOpenVPNWhereItRuns: OpenVPN is made only where it can run (sing-box
// 1.14 with its OpenVPN; on a node, a Dunvex that knows it), and reaches users
// as an .ovpn file, one per route: on their page and for download, never in
// the lists of links or a Clash profile, in a sing-box profile only for the
// apps that open it, and not at all for a child or a finished plan.
func TestOpenVPNWhereItRuns(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("host", "203.0.113.7")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	cores := func(singbox string) []engine.Status {
		return []engine.Status{{Name: "xray", Version: "26.11.9", Installed: true}, {Name: "sing-box", Version: singbox, Installed: true}}
	}
	fresh := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	old := &store.Node{Name: "Helsinki", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	oldCore := &store.Node{Name: "Paris", Address: "198.51.100.11", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	quiet := &store.Node{Name: "Oslo", Address: "198.51.100.12", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	relay := &store.Node{Name: "iran", Address: "198.51.100.7", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward}
	for _, n := range []*store.Node{fresh, old, oldCore, quiet, relay} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	srv.hub().state(fresh.ID).Status = &node.Status{Version: ovpnDunvex, Cores: cores("1.14.4")}
	srv.hub().state(old.ID).Status = &node.Status{Version: "v1.44.1", Cores: cores("1.14.4")}
	srv.hub().state(oldCore.ID).Status = &node.Status{Version: ovpnDunvex, Cores: cores("1.13.2")}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	add := func(preset string, nodeID int64) (int64, int, map[string]any) {
		code, out := owner.do("POST", "/inbounds", map[string]any{"preset": preset, "nodeId": nodeID})
		if code != 200 {
			return 0, code, out
		}
		return int64(out["inbound"].(map[string]any)["id"].(float64)), code, out
	}

	// where it may run: here (sing-box is not installed yet, so its install
	// decides), and on a node with a Dunvex and a sing-box new enough
	udp, code, out := add(protocol.OvpnUDP, 0)
	if code != 200 {
		t.Fatalf("OpenVPN on this server: %d %v", code, out)
	}
	tcp, code, out := add(protocol.OvpnTCP, 0)
	if code != 200 {
		t.Fatalf("OpenVPN over TCP on this server: %d %v", code, out)
	}
	onFresh, code, out := add(protocol.OvpnTCP, fresh.ID)
	if code != 200 {
		t.Fatalf("OpenVPN on a node that can run it: %d %v", code, out)
	}
	for _, c := range []struct {
		n   *store.Node
		why string
	}{
		{old, "Dunvex " + ovpnDunvex},
		{oldCore, "sing-box " + protocol.OvpnSingbox},
		{quiet, "not reported"},
	} {
		if _, code, out := add(protocol.OvpnUDP, c.n.ID); code != 400 || !strings.Contains(out["error"].(string), c.why) {
			t.Errorf("OpenVPN on %s: %d %v", c.n.Name, code, out)
		}
	}
	// nor moved there, nor copied there
	if code, out := owner.do("PUT", "/inbounds/"+itoa(onFresh), map[string]any{"nodeId": old.ID}); code != 400 || !strings.Contains(out["error"].(string), ovpnDunvex) {
		t.Errorf("moved to an older node: %d %v", code, out)
	}
	if code, out := owner.do("PUT", "/inbounds/"+itoa(udp), map[string]any{"servers": []int64{fresh.ID, oldCore.ID}}); code != 200 {
		t.Fatalf("copies: %d %v", code, out)
	}
	if copies := srv.copiesOf(udp); copies[fresh.ID] == nil || copies[oldCore.ID] != nil {
		t.Errorf("copies on %v", copies)
	}
	ports := map[int64]int{}
	ins, _ := st.Inbounds()
	for _, in := range ins {
		ports[in.ID] = in.Port
	}

	sara := &store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789", Enabled: true, ResetPeriod: "none"}
	if err := st.CreateUser(sara); err != nil {
		t.Fatal(err)
	}
	get := func(path string, hdr ...string) (int, http.Header, string) {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header, string(b)
	}
	sub := "/sub/sara-token-0123456789"

	// the file, straight to each server and through the relay
	code, h, ovpn := get(sub + "/conf?i=" + itoa(udp))
	if code != 200 || h.Get("Content-Type") != "application/x-openvpn-profile" {
		t.Fatalf("the .ovpn: %d %q", code, h.Get("Content-Type"))
	}
	if cd := h.Get("Content-Disposition"); cd != `attachment; filename="dunvex-`+itoa(udp)+`.ovpn"` {
		t.Errorf("file name: %q", cd)
	}
	for _, want := range []string{"\nproto udp\n", fmt.Sprintf("\nremote 203.0.113.7 %d\n", ports[udp]), "\nauth-user-pass\n",
		"\nexplicit-exit-notify 1\n", "<ca>\n-----BEGIN CERTIFICATE-----", "<tls-crypt>\n-----BEGIN OpenVPN Static key V1-----"} {
		if !strings.Contains(ovpn, want) {
			t.Errorf("the .ovpn has no %q:\n%s", want, ovpn)
		}
	}
	if strings.Contains(ovpn, sara.Password) || strings.Contains(ovpn, "PRIVATE KEY") {
		t.Errorf("the .ovpn carries a secret:\n%s", ovpn)
	}
	if _, _, f := get(sub + "/conf?i=" + itoa(tcp)); !strings.Contains(f, "\nproto tcp\n") || strings.Contains(f, "explicit-exit-notify") {
		t.Errorf("the TCP .ovpn:\n%s", f)
	}
	if _, _, f := get(sub + "/conf?i=" + itoa(onFresh)); !strings.Contains(f, fmt.Sprintf("\nremote 198.51.100.8 %d\n", ports[onFresh])) {
		t.Errorf("the node's .ovpn:\n%s", f)
	}
	_, h, f := get(sub + "/conf?i=" + itoa(udp) + "&r=" + itoa(relay.ID))
	if cd := h.Get("Content-Disposition"); cd != `attachment; filename="dunvex-`+itoa(udp)+"r"+itoa(relay.ID)+`.ovpn"` || !strings.Contains(f, fmt.Sprintf("\nremote 198.51.100.7 %d\n", ports[udp])) {
		t.Errorf("through the relay %q:\n%s", cd, f)
	}

	// one file per route, each with the sign-in and no QR code (the panel
	// would draw one from a URL holding the whole profile)
	routes := map[string]bool{}
	for _, c := range srv.configsFor(sara) {
		key := fmt.Sprint(c.InboundID, "/", c.RelayID)
		if !strings.HasSuffix(c.File, ".ovpn") || c.QR != "" || c.Note != "Username: sara\nPassword: sara-pass-0123456789" || routes[key] {
			t.Errorf("config %q: file %q, qr %d bytes, note %q, again %v", c.Name, c.File, len(c.QR), c.Note, routes[key])
		}
		routes[key] = true
	}
	// UDP and TCP straight and through the relay, the node's TCP and the UDP copy there
	if len(routes) != 6 {
		t.Errorf("%d routes: %v", len(routes), routes)
	}

	// never among the links VPN apps import, nor in Clash; in sing-box from 1.14
	_, _, body := get(sub, "User-Agent", "v2rayNG/1.10.29")
	if links, _ := base64.StdEncoding.DecodeString(body); strings.Contains(string(links), "auth-user-pass") || strings.Contains(string(links), "<ca>") {
		t.Errorf("an .ovpn among the links:\n%s", links)
	}
	if _, _, clash := get(sub, "User-Agent", "mihomo/1.19.26"); strings.Contains(strings.ToLower(clash), "openvpn") {
		t.Errorf("OpenVPN in the Clash profile:\n%s", clash)
	}
	for ua, want := range map[string]bool{
		"SFA/1.14.4 (Android 14; sing-box 1.14.4)":           true,
		"SFI/1.14.4 (Build 1; sing-box 1.14.4; language en)": true,
		"sing-box 1.14.0":                          true,
		"SFA/1.13.2 (Android 14; sing-box 1.13.2)": false,
	} {
		if _, _, p := get(sub, "User-Agent", ua); strings.Contains(p, `"openvpn-client"`) != want {
			t.Errorf("%s: OpenVPN in the sing-box profile = %v", ua, !want)
		}
	}

	// the user's page: a download, the hint and the sign-in; no QR code
	_, _, page := get(sub+"?lang=en", "Accept", "text/html", "User-Agent", "Mozilla/5.0")
	page = html.UnescapeString(page)
	for _, want := range []string{`download="dunvex-` + itoa(udp) + `.ovpn"`, "Import the file in OpenVPN Connect", "Username: sara\nPassword: sara-pass-0123456789"} {
		if !strings.Contains(page, want) {
			t.Errorf("the user page has no %q", want)
		}
	}
	if strings.Contains(page, `class="qr" data-qr`) {
		t.Error("the user page offers a QR code for an .ovpn")
	}
	// and its button says so (sara has only .ovpn lines)
	if !strings.Contains(page, `<use href="#i-doc"/></svg><span>Details</span>`) || strings.Contains(page, "QR and details") {
		t.Error("the .ovpn line's button promises a QR code")
	}

	// a relay given only by its names gets its file at the first of them
	relay.Names, relay.NamesOnly = []store.NodeName{{Name: "r1.example.org", Role: "direct", Configs: true}, {Name: "r2.example.org", Role: "direct", Configs: true}}, true
	if err := st.UpdateNode(relay); err != nil {
		t.Fatal(err)
	}
	if _, _, f := get(sub + "/conf?i=" + itoa(udp) + "&r=" + itoa(relay.ID)); !strings.Contains(f, fmt.Sprintf("\nremote r1.example.org %d\n", ports[udp])) {
		t.Errorf("through the relay's name:\n%s", f)
	}

	// a child and a finished plan never get it
	set := routing.Defaults()
	set.Kids = routing.Kids{On: true, Tag: "kid", Block: []string{"adult"}}
	set.Ended = routing.Ended{On: true, Days: 7}
	if _, err := routing.Save(st, set); err != nil {
		t.Fatal(err)
	}
	kid := &store.User{Name: "kiddo", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, Tags: []string{"kid"}}
	ended := &store.User{Name: "ended", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true,
		ExpireAt: time.Now().Add(-24 * time.Hour).Unix()}
	for _, u := range []*store.User{kid, ended} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		if cs := srv.configsFor(u); len(cs) != 0 {
			t.Errorf("%s gets %d OpenVPN configs", u.Name, len(cs))
		}
	}
	if code, _, _ := get("/sub/" + kid.SubToken + "/conf?i=" + itoa(udp)); code != 404 {
		t.Errorf("the child's .ovpn: %d", code)
	}
}
