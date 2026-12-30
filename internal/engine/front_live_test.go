package engine

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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

// TestSharedCDNPortOnRealXray puts every CDN protocol on ONE port and carries
// real traffic through each: the front takes the TLS and sends each request
// on by its path. Needs DUNVEX_TEST_BIN (a folder with xray) and the internet.
func TestSharedCDNPortOnRealXray(t *testing.T) {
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
	u := &store.User{Name: "sara", UUID: util.UUID(), Password: util.RandomString(20), SubToken: util.RandomString(20), Enabled: true, ResetPeriod: "none"}
	st.CreateUser(u)
	cert, key, err := util.SelfSignedCert(filepath.Join(dir, "certs"), "cdn.example.com")
	if err != nil {
		t.Fatal(err)
	}
	env := protocol.Env{Host: "127.0.0.1", Domain: "cdn.example.com", CertFile: cert, KeyFile: key, SelfSigned: true, CertSHA256: util.CertSHA256(cert)}
	port := nextFree(45100)
	presets := []string{"vless-ws-tls", "vless-httpupgrade-tls", "vless-grpc-tls", "vless-xhttp-tls", "vless-xhttp-tls-enc", "trojan-ws-tls", "vmess-ws-tls"}
	for _, id := range presets {
		if err := st.CreateInbound(&store.Inbound{Preset: id, Port: port, Enabled: true, Params: protocol.Defaults(protocol.Get(id), nil, "cdn.example.com")}); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	m.Xray.APIPort, m.SingBox.APIPort = nextFree(45300), nextFree(45310)
	m.RouterPort, m.WarpTestPort, m.Usque.APIPort = nextFree(45320), nextFree(45330), nextFree(45340)
	defer m.Xray.Stop()
	defer m.Front.Close()
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v %v", err, m.Xray.Logs())
	}
	ierr, _ := m.Errors()
	for id, e := range ierr {
		t.Errorf("inbound %d: %s", id, e)
	}
	if got := m.Front.Ports(); len(got) != 1 || got[0] != port {
		t.Fatalf("front ports: %v", got)
	}
	// a request for no protocol looks like an empty site
	tr := &http.Transport{TLSClientConfig: insecureTLS()}
	if res, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Get(fmt.Sprintf("https://127.0.0.1:%d/nothing", port)); err != nil || res.StatusCode != 404 {
		t.Errorf("unknown path: %v %v", res, err)
	}

	ins, _ := st.Inbounds()
	client := filepath.Join(bin, exe)
	for i, in := range ins {
		p := protocol.Get(in.Preset)
		link := protocol.Link(p, in, u, env, p.Name)
		ob, err := protocol.XrayOutbound(link, "proxy")
		if err != nil {
			t.Errorf("%s: %v", p.Name, err)
			continue
		}
		socks := nextFree(45400 + i*10)
		cfg := map[string]any{
			"log":       map[string]any{"loglevel": "warning"},
			"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": socks, "protocol": "socks", "settings": map[string]any{"udp": false}}},
			"outbounds": []any{ob},
		}
		raw, _ := json.Marshal(cfg)
		cfgPath := filepath.Join(dir, fmt.Sprintf("client-%d.json", i))
		os.WriteFile(cfgPath, raw, 0o600)
		cmd := exec.Command(client, "run", "-c", cfgPath)
		out := &strings.Builder{}
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if !waitTCP(socks) {
			t.Errorf("%s: the client did not start: %s", p.Name, out)
			cmd.Process.Kill()
			continue
		}
		code, body := fetchVia(socks, "http://example.com/")
		cmd.Process.Kill()
		cmd.Wait()
		if code != "200" || !strings.Contains(body, "Example Domain") {
			t.Errorf("%s through the shared port %d: %s %q\nclient: %s\nserver: %v", p.Name, port, code, body[:min(len(body), 80)], out, m.Xray.Logs())
		}
	}
}

func waitTCP(port int) bool {
	for i := 0; i < 80; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// fetchVia loads a URL through a local SOCKS proxy: the HTTP status and body.
func fetchVia(socks int, url string) (string, string) {
	out, _ := exec.Command("curl", "-s", "-m", "15", "-w", "\n%{http_code}", "--socks5-hostname", fmt.Sprintf("127.0.0.1:%d", socks), url).CombinedOutput()
	s := strings.TrimRight(string(out), "\n")
	i := strings.LastIndex(s, "\n")
	if i < 0 {
		return strings.TrimSpace(s), ""
	}
	return strings.TrimSpace(s[i+1:]), s[:i]
}

// insecureTLS reaches the test's own self-signed front.
func insecureTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
