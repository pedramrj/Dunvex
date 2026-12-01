package engine

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestRealityStealsOwnName runs Reality with "steal oneself" on the real Xray:
// a probe that is not a user gets the decoy site (this server's certificate
// for its own name, an nginx 404), and a user gets through. Needs
// DUNVEX_TEST_BIN (a folder with xray) and the internet.
func TestRealityStealsOwnName(t *testing.T) {
	src := os.Getenv("DUNVEX_TEST_BIN")
	if src == "" {
		t.Skip("needs DUNVEX_TEST_BIN")
	}
	exe := "xray"
	if runtime.GOOS == "windows" {
		exe = "xray.exe"
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	copyFile(filepath.Join(src, exe), filepath.Join(bin, exe))
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u := &store.User{Name: "nima", UUID: util.UUID(), Password: util.RandomString(20), SubToken: util.RandomString(20), Enabled: true, ResetPeriod: "none"}
	st.CreateUser(u)
	const name = "own.example.com"
	cert, key, err := util.SelfSignedCert(filepath.Join(dir, "certs"), name)
	if err != nil {
		t.Fatal(err)
	}
	// the test's certificate stands in for a real one (CertCovers checks names and dates)
	env := protocol.Env{Host: "127.0.0.1", Domain: name, CertFile: cert, KeyFile: key}
	port := nextFree(45600)
	params := protocol.Defaults(protocol.Get("vless-reality-vision"), map[string]any{protocol.SelfSiteParam: true}, name)
	if params["sni"] != name {
		t.Fatalf("the SNI should become the server's own name: %v", params["sni"])
	}
	in := &store.Inbound{Preset: "vless-reality-vision", Port: port, Enabled: true, Params: params}
	st.CreateInbound(in)
	// one that cannot: the certificate is not for its name
	bad := &store.Inbound{Preset: "trojan-reality", Port: nextFree(45620), Enabled: true,
		Params: protocol.Defaults(protocol.Get("trojan-reality"), map[string]any{protocol.SelfSiteParam: true, "sni": "other.example.org"}, name)}
	st.CreateInbound(bad)

	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	m.Xray.APIPort, m.SingBox.APIPort = nextFree(45700), nextFree(45710)
	m.RouterPort, m.WarpTestPort, m.Usque.APIPort = nextFree(45720), nextFree(45730), nextFree(45740)
	defer m.Xray.Stop()
	defer m.decoy.Close()
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v %v", err, m.Xray.Logs())
	}
	ierr, _ := m.Errors()
	if ierr[in.ID] != "" {
		t.Fatalf("steal oneself: %s", ierr[in.ID])
	}
	if !strings.Contains(ierr[bad.ID], "not for other.example.org") {
		t.Errorf("a name the certificate does not cover should be refused: %q", ierr[bad.ID])
	}
	if m.decoy.Addr() == "" {
		t.Fatal("the decoy site is not running")
	}
	if !waitTCP(port) {
		t.Fatalf("Reality did not start: %v", m.Xray.Logs())
	}

	// a probe: TLS with the name, no Reality key
	c, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port), &tls.Config{ServerName: name, InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	pc := c.ConnectionState().PeerCertificates
	if len(pc) == 0 || pc[0].VerifyHostname(name) != nil {
		t.Errorf("the probe should get this server's certificate for %s", name)
	}
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", name)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	raw, _ := io.ReadAll(c)
	c.Close()
	if !strings.Contains(string(raw), "404 Not Found") || !strings.Contains(string(raw), "Server: nginx") {
		t.Errorf("the probe should see an ordinary site: %q", string(raw))
	}

	// a user, through the real Xray client
	ins, _ := st.Inbounds()
	var cur *store.Inbound
	for _, x := range ins {
		if x.ID == in.ID {
			cur = x
		}
	}
	link := protocol.Link(protocol.Get(cur.Preset), cur, u, env, "self")
	if !strings.Contains(link, "sni="+name) {
		t.Errorf("the link should carry the server's own name: %s", link)
	}
	ob, err := protocol.XrayOutbound(link, "proxy")
	if err != nil {
		t.Fatal(err)
	}
	socks := nextFree(45800)
	cfg := map[string]any{
		"log":       map[string]any{"loglevel": "warning"},
		"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": socks, "protocol": "socks", "settings": map[string]any{"udp": false}}},
		"outbounds": []any{ob},
	}
	b, _ := json.Marshal(cfg)
	cfgPath := filepath.Join(dir, "client.json")
	os.WriteFile(cfgPath, b, 0o600)
	cmd := exec.Command(filepath.Join(bin, exe), "run", "-c", cfgPath)
	out := &strings.Builder{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	if !waitTCP(socks) {
		t.Fatalf("the client did not start: %s", out)
	}
	if code, body := fetchVia(socks, "http://example.com/"); code != "200" || !strings.Contains(body, "Example Domain") {
		t.Errorf("through Reality that steals its own name: %s\nclient: %s\nserver: %v", code, out, m.Xray.Logs())
	}
}
