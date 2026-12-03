package engine

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/health"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestMasqueOnRealXray passes real traffic through Xray's MASQUE server as
// Dunvex sets it up, two of them on one server: Xray clients opened from the
// links reach each over HTTP/3 and HTTP/2 on its one port, with the
// self-signed certificate pinned. A wrong password or an unknown name gets
// nothing through; usage is counted per user and devices show under their
// tunnel address; a user added while Xray runs gets in without a restart, and
// one taken out is cut off. Needs DUNVEX_TEST_BIN (Xray 26.9.30 or newer).
func TestMasqueOnRealXray(t *testing.T) {
	src := os.Getenv("DUNVEX_TEST_BIN")
	if src == "" {
		t.Skip("DUNVEX_TEST_BIN not set")
	}
	exe := "xray"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	raw, err := os.ReadFile(filepath.Join(src, exe))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bin, exe), raw, 0o755)

	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mk := func(name string) *store.User {
		u := &store.User{Name: name, UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	alice := mk("alice")
	p := protocol.Get("masque")
	var ins []*store.Inbound
	port := freeUDP(37600)
	for _, alpn := range []string{"h3", "h2"} {
		in := &store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, map[string]any{"protocol": alpn}, "example.com")}
		if err := protocol.CheckParams(p, in.Params); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		ins = append(ins, in)
		port = freeUDP(port + 1)
	}
	cert, key, _ := util.SelfSignedCert(filepath.Join(dir, "certs"), "example.com")
	env := protocol.Env{Host: "127.0.0.1", Domain: "example.com", CertFile: cert, KeyFile: key, SelfSigned: true, CertSHA256: util.CertSHA256(cert), Listen: "127.0.0.1"}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	m.Xray.APIPort = nextFree(port + 1)
	defer m.Xray.Stop()
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v | xray %v", err, m.Xray.Logs())
	}
	if ie, _ := m.Errors(); len(ie) > 0 {
		t.Fatalf("inbounds: %v | xray %v", ie, m.Xray.Logs())
	}
	defer func() {
		if t.Failed() {
			t.Logf("xray: %v", m.Xray.Logs())
		}
	}()
	pid := func() int { m.Xray.mu.Lock(); defer m.Xray.mu.Unlock(); return m.Xray.cmd.Process.Pid }
	first := pid()

	// link is u's link to in over HTTP version alpn (the port takes both)
	link := func(in *store.Inbound, u *store.User, alpn string) string {
		v := *in
		v.Params = maps.Clone(in.Params)
		v.Params["protocol"] = alpn
		return protocol.Link(p, &v, u, env, "x")
	}
	runner := &health.Runner{BinDir: bin, Dir: dir, Timeout: 30 * time.Second, Parallel: 2}
	try := func(links map[string]string) map[string]health.Result {
		var names []string
		var targets []health.Target
		for name, l := range links {
			o, err := protocol.XrayOutbound(l, "proxy")
			if err != nil {
				t.Fatalf("%s: %v (%s)", name, err, l)
			}
			names = append(names, name)
			targets = append(targets, health.Target{Kind: health.KindXray, Xray: o})
		}
		out := map[string]health.Result{}
		for i, r := range runner.Run(context.Background(), targets) {
			out[names[i]] = r
		}
		return out
	}
	pass := func(links map[string]string) {
		t.Helper()
		for name, r := range try(links) {
			if r.Status != health.StatusOK {
				t.Errorf("%s: %s %s", name, r.Status, r.Error)
			} else {
				t.Logf("%s: a page in %d ms", name, r.MS)
			}
		}
	}
	refused := func(links map[string]string) {
		t.Helper()
		runner.Timeout = 12 * time.Second
		defer func() { runner.Timeout = 30 * time.Second }()
		for name, r := range try(links) {
			if r.Status == health.StatusOK {
				t.Errorf("%s got through", name)
			} else {
				t.Logf("%s: refused (%s)", name, r.Error)
			}
		}
	}

	// both protocols, over both HTTP versions
	both := map[string]string{}
	for _, in := range ins {
		for _, alpn := range []string{"h3", "h2"} {
			both[fmt.Sprintf("alice on port %d over %s", in.Port, alpn)] = link(in, alice, alpn)
		}
	}
	pass(both)
	if t.Failed() {
		t.FailNow()
	}

	// usage per user and inbound, and devices under their tunnel address
	stats, err := QueryStats(m.xrayAPI(), "xray.app.stats.command.StatsService", false)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := xrayOnlineIPs(m.xrayAPI())
	if err != nil {
		t.Fatal(err)
	}
	pool := netip.MustParsePrefix(protocol.MasquePool).Masked()
	for _, in := range ins {
		name := protocol.XrayEmail("alice", in.ID)
		up, down := stats["user>>>"+name+">>>traffic>>>uplink"], stats["user>>>"+name+">>>traffic>>>downlink"]
		if up <= 0 || down <= 0 {
			t.Errorf("%s: usage up %d, down %d (%v)", name, up, down, stats)
		}
		if len(ips[name]) == 0 {
			t.Errorf("%s: no device seen (%v)", name, ips)
		}
		for _, e := range ips[name] {
			a, err := netip.ParseAddr(e.IP)
			if err != nil || !pool.Contains(a) {
				t.Errorf("%s: device %q is not a tunnel address in %s", name, e.IP, pool)
			}
		}
		t.Logf("%s: up %d, down %d bytes; devices %v", name, up, down, ips[name])
	}

	// a wrong password, or a name the server does not know, gets nothing
	impostor := &store.User{Name: "alice", Password: "not-her-password"}
	stranger := &store.User{Name: "mallory", Password: alice.Password}
	refused(map[string]string{
		"a wrong password over h3": link(ins[0], impostor, "h3"),
		"a wrong password over h2": link(ins[0], impostor, "h2"),
		"an unknown name over h3":  link(ins[0], stranger, "h3"),
	})

	// a user added while Xray runs gets in without a restart
	bob := mk("bob")
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	if pid() != first {
		t.Fatal("adding a user restarted Xray")
	}
	for _, in := range ins {
		if us := inboundUsers(t, m.xrayAPI(), in.Tag()); !us["alice"] || !us["bob"] {
			t.Errorf("port %d: users after the add = %v", in.Port, us)
		}
	}
	pass(map[string]string{
		"bob, added live, over h3": link(ins[0], bob, "h3"),
		"bob, added live, over h2": link(ins[1], bob, "h2"),
	})

	// and one taken out is cut off, while the others carry on
	bob.Enabled = false
	if err := st.UpdateUser(bob); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	if pid() != first {
		t.Fatal("taking a user out restarted Xray")
	}
	for _, in := range ins {
		if us := inboundUsers(t, m.xrayAPI(), in.Tag()); us["bob"] || !us["alice"] {
			t.Errorf("port %d: users after the removal = %v", in.Port, us)
		}
	}
	refused(map[string]string{
		"bob, taken out, over h3": link(ins[0], bob, "h3"),
		"bob, taken out, over h2": link(ins[1], bob, "h2"),
	})
	pass(map[string]string{"alice after bob left": link(ins[0], alice, "h3")})
}
