package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// A subscription with no usable config refuses traffic in the Clash and
// sing-box profiles: it never sends it straight from the device as if the VPN
// were on. The subscription's own address stays reachable for renewing.
func TestBlockedProfilesRefuseTraffic(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("sub_base_url", "https://sub.example.com:2096")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	st.CreateInbound(&store.Inbound{Preset: "vless-reality-universal", Port: 443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "")})
	now := time.Now().Unix()
	live := &store.User{Name: "live", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
	gone := &store.User{Name: "gone", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, ExpireAt: now - 30*86400}
	st.CreateUser(live)
	st.CreateUser(gone)
	r := httptest.NewRequest("GET", "https://sub.example.com:2096/sub/x", nil)

	clash := string(srv.clashProfile(r, gone, now))
	if strings.Contains(clash, `"DIRECT"]`) || !strings.Contains(clash, `"REJECT"`) || !strings.Contains(clash, "Subscription expired") {
		t.Errorf("expired Clash profile:\n%s", clash)
	}
	if !strings.Contains(clash, "DOMAIN,sub.example.com,DIRECT") || !strings.Contains(clash, "MATCH,🚀 Dunvex") {
		t.Errorf("expired Clash profile rules:\n%s", clash)
	}

	var sb map[string]any
	raw := srv.singboxProfile(r, gone, now)
	if err := json.Unmarshal(raw, &sb); err != nil {
		t.Fatal(err)
	}
	route := sb["route"].(map[string]any)
	rules := route["rules"].([]any)
	last := rules[len(rules)-1].(map[string]any)
	if last["action"] != "reject" {
		t.Errorf("the last rule should refuse everything: %v", last)
	}
	for _, o := range sb["outbounds"].([]any) {
		if tag := o.(map[string]any)["tag"]; tag == "proxy" || tag == "auto" {
			t.Errorf("no proxy group without a config: %v", o)
		}
	}
	if !strings.Contains(string(raw), `"sub.example.com"`) {
		t.Error("the subscription's address should stay reachable")
	}
	// a working account keeps its proxy as before
	if !strings.Contains(string(srv.singboxProfile(r, live, now)), `"final": "proxy"`) {
		t.Error("a working account's profile changed")
	}

	// the real sing-box accepts both (DUNVEX_TEST_BIN: a folder with sing-box)
	if bin := os.Getenv("DUNVEX_TEST_BIN"); bin != "" {
		exe := "sing-box"
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		for name, body := range map[string][]byte{"blocked": raw, "live": srv.singboxProfile(r, live, now)} {
			p := filepath.Join(dir, name+".json")
			os.WriteFile(p, body, 0o600)
			if out, err := exec.Command(filepath.Join(bin, exe), "check", "-c", p).CombinedOutput(); err != nil {
				t.Errorf("sing-box check (%s): %v %s", name, err, out)
			}
		}
	}
}
