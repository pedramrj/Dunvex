package server

import (
	"fmt"
	"net"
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
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func eventually(t *testing.T, within time.Duration, ok func() bool) bool {
	t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return ok()
}

// a panel with its owner signed in. Its sampler knows no public address, so
// the panel's address is the test server's and never a guess from the
// internet (a CI machine has one, and nothing listens there).
func linkPanel(t *testing.T) (*Server, *store.Store, *httptest.Server, *client) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "127.0.0.1"} })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	st.SetSetting("panel_port", port) // the panel's own port, here a test server's
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	return srv, st, ts, owner
}

// makeJoin makes an install command for the server body describes and reads its join.
func makeJoin(t *testing.T, owner *client, body map[string]any) (id string, j node.Join) {
	t.Helper()
	code, out := owner.do("POST", "/nodes/joins", body)
	if code != 200 {
		t.Fatalf("make a join for %v: %d %v", body["name"], code, out)
	}
	cmd, _ := out["command"].(string)
	j, err := node.ParseJoin(strings.TrimPrefix(cmd, installNode+" "))
	if err != nil {
		t.Fatalf("the join in %q: %v", cmd, err)
	}
	return out["id"].(string), j
}

// a node that joins with j through its link alone: its own port never listens
func joiningNode(t *testing.T, j node.Join, host string) (fp string, st *store.Store, stop func()) {
	t.Helper()
	nst, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := node.Init(nst, filepath.Join(dir, "certs"), host, node.DefaultPort, false); err != nil {
		t.Fatal(err)
	}
	fp, unlink := linkNode(t, nst, dir, j, host)
	return fp, nst, func() { unlink(); nst.Close() }
}

// linkNode joins a node made in dir with j and keeps its link to the panel.
func linkNode(t *testing.T, nst *store.Store, dir string, j node.Join, host string) (fp string, stop func()) {
	t.Helper()
	agent := &node.Agent{Version: "test", St: nst, Sys: sysinfo.NewOfflineSampler(), Env: func() protocol.Env { return protocol.Env{Host: host} }}
	agent.Mgr = engine.NewManager(nst, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), agent.Env)
	if err := node.JoinWith(nst, j); err != nil {
		t.Fatal(err)
	}
	cert, fp, err := node.LoadOrCreateCert(filepath.Join(dir, "certs"), "agent", "dunvex-node")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: agent.Handler(), TLSConfig: agent.TLSConfig(cert)}
	done := make(chan struct{})
	go agent.RunLink(done, hs, fp)
	return fp, func() { close(done) }
}

// A server joins with the one-line command the panel gives: it dials the
// panel, the panel adds it as the admin described it and reaches it through
// its link alone, and the code works once.
func TestNodeJoinsThroughItsLink(t *testing.T) {
	srv, st, ts, owner := linkPanel(t)

	if code, _ := owner.do("POST", "/nodes/joins", map[string]any{"name": ""}); code != 400 {
		t.Fatalf("a join for a server with no name: %d", code)
	}
	code, out := owner.do("POST", "/nodes/joins", map[string]any{"name": "Falkenstein"})
	if code != 200 {
		t.Fatalf("make a join: %d %v", code, out)
	}
	cmd, _ := out["command"].(string)
	if !strings.HasPrefix(cmd, installNode+" dvxjoin1.") || !strings.HasPrefix(out["commandIran"].(string), "DUNVEX_NODE_PORT=2096 "+installNode) {
		t.Fatalf("the install command: %v", out)
	}
	j, err := node.ParseJoin(strings.TrimPrefix(cmd, installNode+" "))
	if err != nil || j.URL != ts.URL+"/dunvex/api/node-link" {
		t.Fatalf("the join: %+v %v", j, err)
	}
	if strings.Contains(st.GetSetting(keyJoins, ""), j.Code) {
		t.Fatal("the panel keeps the code itself, not only its hash")
	}
	id := out["id"].(string)
	if _, js := owner.do("GET", "/nodes/joins/"+id, nil); js["state"] != "waiting" {
		t.Fatalf("before the server comes: %v", js)
	}

	// nothing but a node gets the link
	res, err := http.Get(ts.URL + "/dunvex/api/node-link")
	if err != nil || res.StatusCode != 404 {
		t.Fatalf("a plain request to the link: %v %v", res.Status, err)
	}

	fp, nst, stop := joiningNode(t, j, "198.51.100.7")
	defer stop()
	var added *store.Node
	if !eventually(t, 20*time.Second, func() bool { added, _ = srv.nodeByFingerprint(fp); return added != nil }) {
		t.Fatal("the panel did not add the joining server")
	}
	if added.Name != "Falkenstein" || added.Address != "198.51.100.7" || added.AgentPort != node.DefaultPort || !added.Paired() || !added.Enabled {
		t.Fatalf("the server added: %+v", added)
	}
	if _, js := owner.do("GET", "/nodes/joins/"+id, nil); js["state"] != "joined" {
		t.Fatalf("after the server came: %v", js)
	}
	// the panel reaches it through the link, and its first push spends the code
	if !eventually(t, 20*time.Second, func() bool { l, _ := node.LoadLink(nst); return l.Code == "" && l.URL == j.URL }) {
		l, _ := node.LoadLink(nst)
		t.Fatalf("the panel's push did not arrive through the link: %+v %v", l, srv.hub().snapshot(added.ID).Error)
	}
	if v := srv.viewNode(added, nil); !v.Link {
		t.Fatal("the server's view does not say it is linked")
	}

	// a name in use is refused when the command is made, not when a server comes
	if code, out := owner.do("POST", "/nodes/joins", map[string]any{"name": "Falkenstein"}); code != 400 {
		t.Fatalf("a join for a name in use: %d %v", code, out)
	}

	// the code is spent: another server bringing it is not added
	fp2, _, stop2 := joiningNode(t, j, "198.51.100.8")
	defer stop2()
	// and a wrong code is refused while another join waits
	id2, j2 := makeJoin(t, owner, map[string]any{"name": "Helsinki"})
	j2.Code = strings.Repeat("w", 40)
	fp3, _, stop3 := joiningNode(t, j2, "198.51.100.9")
	defer stop3()
	time.Sleep(3 * time.Second)
	for _, f := range []string{fp2, fp3} {
		if n, _ := srv.nodeByFingerprint(f); n != nil {
			t.Fatalf("a server was added with a spent or wrong code: %+v", n)
		}
	}

	// closing the dialog takes a waiting code back
	if code, _ := owner.do("DELETE", "/nodes/joins/"+id2, nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	if _, js := owner.do("GET", "/nodes/joins/"+id2, nil); js["state"] != "expired" {
		t.Fatalf("a cancelled join: %v", js)
	}
}

// A relay that joins has everything it was described with, as one added with
// its token does: a reverse relay its tunnel secret, a Bridge relay its
// carriers and keys. The joins kept with the panel hold none of the secrets.
func TestRelaysJoinWithTheirTunnels(t *testing.T) {
	srv, st, _, owner := linkPanel(t)
	cases := []struct {
		body map[string]any
		ok   func(n *store.Node) bool
	}{
		{map[string]any{"name": "Tehran", "role": "relay", "relayMode": "reverse", "relayPort": 9443},
			func(n *store.Node) bool { return n.Reverse() && n.RelayPort == 9443 && len(n.RelaySecret) >= 32 }},
		{map[string]any{"name": "Mashhad", "role": "relay", "relayMode": "bridge",
			"bridge": map[string]any{"carriers": []map[string]any{{"kind": "faketcp", "on": true, "priority": 30, "port": 8443}}}},
			func(n *store.Node) bool {
				return n.IsBridge() && strings.Contains(n.BridgeJSON, `"faketcp"`) && n.BridgePriv != "" && n.BridgeDNSPriv != "" && n.RelaySecret != ""
			}},
	}
	var joined []*store.Node
	for i, c := range cases {
		_, j := makeJoin(t, owner, c.body)
		fp := strings.Repeat(fmt.Sprintf("%02x", 0x40+i), 32)
		n, err := srv.finishJoin(node.JoinReply{Code: j.Code, Host: "127.0.0.1", Port: 2096}, fp, "198.51.100.40")
		if err == nil && n.Address != "198.51.100.40" {
			t.Errorf("an older server that does not know its address is looked for at %s", n.Address)
		}
		if err != nil {
			t.Fatalf("%v could not join: %v", c.body["name"], err)
		}
		saved, err := st.NodeByID(n.ID)
		if err != nil || !c.ok(saved) {
			t.Fatalf("%v joined without its tunnel: %+v %v", c.body["name"], saved, err)
		}
		joined = append(joined, saved)
	}
	kept := st.GetSetting(keyJoins, "")
	for _, n := range joined {
		for _, secret := range []string{n.RelaySecret, n.BridgePriv, n.BridgeDNSPriv} {
			if secret != "" && strings.Contains(kept, secret) {
				t.Fatalf("the joins keep a secret of %s", n.Name)
			}
		}
	}
}

// Every server learns where the panel is from its pushes, a relay too: one in
// a data centre that filters what comes in is the server most likely to need
// its link.
func TestEveryServerLearnsWhereThePanelIs(t *testing.T) {
	srv, st, _, _ := linkPanel(t)
	const url, dial = "https://panel.example.com/p/api/node-link", "203.0.113.5:443"
	st.SetSetting(keyLinkURL, url)
	st.SetSetting(keyLinkDial, dial)
	server := &store.Node{Name: "Frankfurt", Address: "198.51.100.30", AgentPort: node.DefaultPort, Fingerprint: strings.Repeat("ab", 32), Enabled: true}
	relay := &store.Node{Name: "Tehran", Address: "198.51.100.31", AgentPort: 2096, Fingerprint: strings.Repeat("cd", 32), Enabled: true, Role: store.RoleRelay}
	for _, n := range []*store.Node{server, relay} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
		if l := srv.desired(n).Link; l == nil || l.URL != url || l.Dial != dial {
			t.Errorf("%s is not told where the panel is: %+v", n.Name, l)
		}
	}
}

// A server added by its token whose pairing never got through (its port was
// closed), then installed with a join command, is the same server: the join
// takes its entry over as the admin now describes it, and the dialog sees it
// arrive.
func TestJoinTakesOverAServerThatNeverPaired(t *testing.T) {
	srv, st, _, owner := linkPanel(t)

	nst, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer nst.Close()
	dir := t.TempDir()
	tok, err := node.Init(nst, filepath.Join(dir, "certs"), "198.51.100.20", node.DefaultPort, false)
	if err != nil {
		t.Fatal(err)
	}
	old := &store.Node{Name: "First try", Address: "198.51.100.20", AgentPort: 1, Fingerprint: tok.Fingerprint, Secret: tok.Secret, Enabled: true}
	if err := st.CreateNode(old); err != nil {
		t.Fatal(err)
	}

	id, j := makeJoin(t, owner, map[string]any{"name": "Nuremberg"})
	fp, stop := linkNode(t, nst, dir, j, "198.51.100.20")
	defer stop()
	if fp != tok.Fingerprint {
		t.Fatal("the node's certificate changed")
	}
	var n *store.Node
	if !eventually(t, 20*time.Second, func() bool { n, _ = st.NodeByID(old.ID); return n != nil && n.Paired() }) {
		t.Fatalf("the join did not take the server over: %+v", n)
	}
	if n.Name != "Nuremberg" || n.AgentPort != node.DefaultPort {
		t.Fatalf("the server taken over: %+v", n)
	}
	list, _ := st.Nodes()
	if len(list) != 1 {
		t.Fatalf("the server is there %d times", len(list))
	}
	if _, js := owner.do("GET", "/nodes/joins/"+id, nil); js["state"] != "joined" {
		t.Fatalf("the dialog's join: %v", js)
	}
	if !eventually(t, 20*time.Second, func() bool { l, _ := node.LoadLink(nst); return l.Code == "" }) {
		t.Fatalf("the panel's push did not arrive through the link: %v", srv.hub().snapshot(old.ID).Error)
	}
}
