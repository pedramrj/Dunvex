package engine

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/health"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestOpenVPNOnRealSingbox serves OpenVPN over UDP and TCP from a real
// sing-box, reaches it with sing-box's own OpenVPN client as each user, and
// checks that each user's traffic is counted as theirs (the tunnel addresses
// go round through the counting inbound), that a wrong password gets nowhere,
// and that a child and a user whose plan ended are not let in at all.
// Needs DUNVEX_TEST_BIN (sing-box 1.14+ with with_openvpn and with_v2ray_api).
func TestOpenVPNOnRealSingbox(t *testing.T) {
	src := os.Getenv("DUNVEX_TEST_BIN")
	if src == "" {
		t.Skip("DUNVEX_TEST_BIN not set")
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	raw, err := os.ReadFile(filepath.Join(src, "sing-box"+ext))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bin, "sing-box"+ext), raw, 0o755)
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	set := routing.Defaults()
	set.Kids = routing.Kids{On: true, Tag: "kid", Block: []string{"adult"}}
	set.Ended = routing.Ended{On: true, Days: 7}
	if _, err := routing.Save(st, set); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, tags ...string) *store.User {
		u := &store.User{Name: name, UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, Tags: tags}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	alice, bob, kid := mk("alice"), mk("bob"), mk("kiddo", "kid")
	ended := mk("ended")
	ended.ExpireAt = time.Now().Add(-24 * time.Hour).Unix() // ended yesterday: on the recharge notice
	if err := st.UpdateUser(ended); err != nil {
		t.Fatal(err)
	}

	port := freeUDP(38300)
	var ins []*store.Inbound
	for _, id := range []string{protocol.OvpnUDP, protocol.OvpnTCP} {
		p := protocol.Get(id)
		in := &store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		if err := protocol.CheckParams(p, in.Params); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		ins = append(ins, in)
		port = freeUDP(port + 1)
	}
	env := protocol.Env{Host: "127.0.0.1", Listen: "127.0.0.1"}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	m.SingBox.APIPort = nextFree(port + 1)
	defer m.SingBox.Stop()
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v | %v", err, m.SingBox.Logs())
	}
	if ie, _ := m.Errors(); len(ie) > 0 {
		t.Fatalf("inbounds: %v", ie)
	}

	// the config: both servers, only the users OpenVPN may serve, a slot per address
	var cfg struct {
		Endpoints []struct {
			Tag   string `json:"tag"`
			Users []struct {
				Username string `json:"username"`
			} `json:"users"`
			Address []string `json:"address"`
		} `json:"endpoints"`
		Route struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	b, _ := os.ReadFile(m.SingBox.ConfigPath)
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Endpoints) != 2 {
		t.Fatalf("endpoints: %+v", cfg.Endpoints)
	}
	for _, ep := range cfg.Endpoints {
		var names []string
		for _, u := range ep.Users {
			names = append(names, u.Username)
		}
		got := strings.Join(names, ",")
		if !strings.Contains(got, "alice") || !strings.Contains(got, "bob") || strings.Contains(got, "kiddo") || strings.Contains(got, "ended") {
			t.Errorf("%s users: %s", ep.Tag, got)
		}
	}
	if cfg.Endpoints[0].Address[0] == cfg.Endpoints[1].Address[0] {
		t.Errorf("the two servers share a tunnel network: %v", cfg.Endpoints[0].Address)
	}
	if n := len(cfg.Route.Rules); n < 2*protocol.OvpnClients {
		t.Errorf("%d rules", n)
	}
	// each server draws IPv6 into its tunnel, and refuses it before anything else
	for i, ep := range cfg.Endpoints {
		if len(ep.Address) != 2 || ep.Address[1] != netip.PrefixFrom(protocol.OvpnSubnet6(ins[i].ID).Addr().Next(), 64).String() {
			t.Errorf("%s addresses: %v", ep.Tag, ep.Address)
		}
	}
	if r := cfg.Route.Rules[0]; r["action"] != "reject" || r["source_ip_cidr"] == nil {
		t.Errorf("the first rule is %v", r)
	}

	target := func(in *store.Inbound, u *store.User) health.Target {
		_, items := protocol.SingboxOutbound(protocol.Get(in.Preset), in, u, env, "proxy")
		return health.Target{Kind: health.KindSingbox, Endpoints: items}
	}
	runner := &health.Runner{BinDir: bin, Dir: dir, Timeout: 40 * time.Second, Parallel: 1}
	one := func(name string, tg health.Target) bool { // one at a time: each run's page is one share of its user's bytes
		r := runner.Run(context.Background(), []health.Target{tg})[0]
		if r.Status == health.StatusOK {
			t.Logf("%s: a page in %d ms", name, r.MS)
		}
		return r.Status == health.StatusOK
	}
	for _, c := range []struct {
		name string
		tg   health.Target
	}{
		{"alice over UDP", target(ins[0], alice)}, {"alice over UDP again", target(ins[0], alice)},
		{"alice over TCP", target(ins[1], alice)}, {"bob over UDP", target(ins[0], bob)},
	} {
		if !one(c.name, c.tg) {
			t.Errorf("%s: no page", c.name)
		}
	}
	// nobody else gets in: a wrong password, a child, a finished plan
	wrong := *alice
	wrong.Password = "not-alice-password"
	runner.Timeout = 12 * time.Second
	for name, tg := range map[string]health.Target{"a wrong password": target(ins[0], &wrong), "the child": target(ins[0], kid), "the finished plan": target(ins[1], ended)} {
		if one(name, tg) {
			t.Errorf("%s got through", name)
		}
	}

	// every byte went to its user: alice opened three pages, bob one
	time.Sleep(500 * time.Millisecond)
	m.collect()
	a, _ := st.UserByName("alice")
	bb, _ := st.UserByName("bob")
	k, _ := st.UserByName("kiddo")
	t.Logf("alice %d/%d, bob %d/%d", a.UsedUp, a.UsedDown, bb.UsedUp, bb.UsedDown)
	if bb.UsedDown == 0 || bb.UsedUp == 0 {
		t.Errorf("bob was not counted: %d/%d", bb.UsedUp, bb.UsedDown)
	}
	if a.UsedDown < 5*bb.UsedDown/2 || a.UsedDown > 7*bb.UsedDown/2 {
		t.Errorf("alice's three pages against bob's one: %d against %d", a.UsedDown, bb.UsedDown)
	}
	if k.Used() != 0 {
		t.Errorf("the child was counted: %d", k.Used())
	}
	if t.Failed() {
		t.Logf("sing-box: %v", m.SingBox.Logs())
	}
}
