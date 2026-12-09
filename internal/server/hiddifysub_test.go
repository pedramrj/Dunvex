package server

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// TestHiddifySubscription: Hiddify says "like ClashMeta", but its core reads
// a Clash profile through clash2singbox, which refuses the whole profile over
// one SSH or Mieru proxy. It gets the plain links, which it reads one by one:
// SSH and Mieru included, and Gecko from Hiddify 5 on (an older one would
// refuse the whole list over it). Clash.Meta apps still get the Clash profile,
// and a format asked for still wins.
func TestHiddifySubscription(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("host", "203.0.113.9")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	os.WriteFile(srv.Mgr.Mita.Bin(), []byte("stand-in"), 0o755) // present, so nothing is downloaded
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	for _, in := range []map[string]any{
		{"preset": "ssh"},
		{"preset": "mieru"},
		{"preset": "hysteria2", "params": map[string]any{"obfs": true, "obfsType": "gecko"}},
	} {
		code, out := owner.do("POST", "/inbounds", in)
		if code != 200 {
			t.Fatalf("create %v: %d %v", in["preset"], code, out)
		}
		id := int64(out["inbound"].(map[string]any)["id"].(float64))
		defer owner.do("DELETE", "/inbounds/"+itoa(id), nil) // stops the SSH server
	}

	st.CreateUser(&store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass-0123456789", SubToken: "sara-token-0123456789", Enabled: true, ResetPeriod: "none"})
	get := func(path, ua string) string {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Header.Set("User-Agent", ua)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	links := func(ua string) string {
		body := get("/sub/sara-token-0123456789", ua)
		b, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			t.Fatalf("%s should get the plain links, got:\n%s", ua, body)
		}
		return string(b)
	}

	const hiddify = "HiddifyNext/5.9.15 (macos) like ClashMeta v2ray sing-box"
	l := links(hiddify)
	for _, want := range []string{"ssh://sara:sara-pass-0123456789@203.0.113.9:", "mierus://sara:sara-pass-0123456789@", "hysteria2://", "obfs=gecko"} {
		if !strings.Contains(l, want) {
			t.Errorf("Hiddify 5.9.15: no %q in\n%s", want, l)
		}
	}
	for _, ua := range []string{"HiddifyNext/4.1.1 (ios) like ClashMeta v2ray sing-box", "HiddifyNext (android) like ClashMeta v2ray sing-box"} {
		if l := links(ua); strings.Contains(l, "obfs=gecko") || !strings.Contains(l, "ssh://") || !strings.Contains(l, "mierus://") {
			t.Errorf("%s: Gecko should be left out, and only it:\n%s", ua, l)
		}
	}

	// the other apps as before
	if l := links("v2rayNG/1.10.29"); !strings.Contains(l, "obfs=gecko") || !strings.Contains(l, "mierus://") {
		t.Errorf("v2rayNG:\n%s", l)
	}
	if clash := get("/sub/sara-token-0123456789", "mihomo/1.19.26"); !strings.Contains(clash, `"type":"mieru"`) || !strings.Contains(clash, `"type":"ssh"`) {
		t.Errorf("Clash.Meta:\n%s", clash)
	}
	if clash := get("/sub/sara-token-0123456789/clash", hiddify); !strings.Contains(clash, `"type":"ssh"`) {
		t.Errorf("Hiddify asking for the Clash profile:\n%s", clash)
	}
}
