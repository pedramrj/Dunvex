package engine

import (
	"context"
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

// TestGeckoOnRealCores passes real traffic through Hysteria2 with Gecko on
// both servers Dunvex runs it on (Xray's and sing-box's), each reached by an
// Xray client opened from the link and by sing-box from the profile: the four
// forms Dunvex writes for Gecko agree with one another. Salamander still
// works next to it. Needs DUNVEX_TEST_BIN (Xray 26.6.1+, sing-box 1.14+).
func TestGeckoOnRealCores(t *testing.T) {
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
	for _, name := range []string{"xray" + ext, "sing-box" + ext} {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(bin, name), raw, 0o755)
	}
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u := &store.User{Name: "alice", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}

	type cfg struct {
		preset, kind string
		in           *store.Inbound
	}
	var cfgs []cfg
	port := freeUDP(37400)
	for _, c := range []struct{ preset, kind string }{
		{"hysteria2", protocol.ObfsGecko}, {"hysteria2-sb", protocol.ObfsGecko}, {"hysteria2", protocol.ObfsSalamander},
	} {
		p := protocol.Get(c.preset)
		in := &store.Inbound{Preset: p.ID, Port: port, Enabled: true,
			Params: protocol.Defaults(p, map[string]any{"obfs": true, "obfsType": c.kind}, "example.com")}
		if err := protocol.CheckParams(p, in.Params); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		cfgs = append(cfgs, cfg{c.preset, c.kind, in})
		port = freeUDP(port + 1)
	}
	cert, key, _ := util.SelfSignedCert(filepath.Join(dir, "certs"), "example.com")
	env := protocol.Env{Host: "127.0.0.1", Domain: "example.com", CertFile: cert, KeyFile: key, SelfSigned: true, CertSHA256: util.CertSHA256(cert), Listen: "127.0.0.1"}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	m.Xray.APIPort = nextFree(port + 1)
	m.SingBox.APIPort = nextFree(m.Xray.APIPort + 1)
	defer m.Xray.Stop()
	defer m.SingBox.Stop()
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v | xray %v | sing-box %v", err, m.Xray.Logs(), m.SingBox.Logs())
	}
	if ie, _ := m.Errors(); len(ie) > 0 {
		t.Fatalf("inbounds: %v", ie)
	}

	var targets []health.Target
	var names []string
	for _, c := range cfgs {
		p := protocol.Get(c.preset)
		link := protocol.Link(p, c.in, u, env, "x")
		o, err := protocol.XrayOutbound(link, "proxy")
		if err != nil {
			t.Fatalf("%s %s: %v (%s)", c.preset, c.kind, err, link)
		}
		_, items := protocol.SingboxOutbound(p, c.in, u, env, "proxy")
		if len(items) == 0 {
			t.Fatalf("%s %s: no sing-box outbound", c.preset, c.kind)
		}
		targets = append(targets, health.Target{Kind: health.KindXray, Xray: o}, health.Target{Kind: health.KindSingbox, Singbox: items})
		names = append(names, c.preset+" "+c.kind+" ← Xray app", c.preset+" "+c.kind+" ← sing-box app")
	}
	// the same apps with Salamander only: a Gecko server must not let them in,
	// or Gecko was never on
	var plain []health.Target
	for _, c := range cfgs[:2] {
		p := protocol.Get(c.preset)
		o, _ := protocol.XrayOutbound(protocol.Link(p, c.in, u, env, "x"), "proxy")
		mask := o["streamSettings"].(map[string]any)["finalmask"].(map[string]any)["udp"].([]map[string]any)[0]["settings"].(map[string]any)
		delete(mask, "packetSize")
		_, items := protocol.SingboxOutbound(p, c.in, u, env, "proxy")
		ob := items[0]["obfs"].(map[string]any)
		ob["type"] = "salamander"
		delete(ob, "min_packet_size")
		delete(ob, "max_packet_size")
		plain = append(plain, health.Target{Kind: health.KindXray, Xray: o}, health.Target{Kind: health.KindSingbox, Singbox: items})
	}
	runner := &health.Runner{BinDir: bin, Dir: dir, Timeout: 40 * time.Second, Parallel: 2}
	for i, r := range runner.Run(context.Background(), targets) {
		if r.Status != health.StatusOK {
			t.Errorf("%s: %s %s", names[i], r.Status, r.Error)
		} else {
			t.Logf("%s: a page in %d ms", names[i], r.MS)
		}
	}
	runner.Timeout = 12 * time.Second
	for i, r := range runner.Run(context.Background(), plain) {
		if r.Status == health.StatusOK {
			t.Errorf("%s with Salamander only got through a Gecko server", names[i])
		} else {
			t.Logf("%s with Salamander only: refused (%s)", names[i], r.Error)
		}
	}
	if t.Failed() {
		t.Logf("xray: %v\nsing-box: %v", m.Xray.Logs(), m.SingBox.Logs())
	}
}
