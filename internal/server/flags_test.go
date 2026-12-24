package server

import (
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

// lionSun is the flag of Iran in a name: no emoji has the Lion and Sun, so a
// lion and a sun stand for it.
const lionSun = "\U0001F981\u2600\uFE0F"

func TestFlagEmoji(t *testing.T) {
	if flagEmoji("de") != "🇩🇪" || flagEmoji("IR") != lionSun {
		t.Fatalf("flags: %q %q", flagEmoji("de"), flagEmoji("IR"))
	}
	for _, bad := range []string{"", "d", "deu", "d1", "ü!"} {
		if flagEmoji(bad) != "" {
			t.Fatalf("%q is no country code", bad)
		}
	}
	if cc, rest := splitFlag("🇩🇪 Dunvex · Reality"); cc != "DE" || rest != "Dunvex · Reality" {
		t.Fatalf("split: %q %q", cc, rest)
	}
	if cc, rest := splitFlag("Dunvex · Reality"); cc != "" || rest != "Dunvex · Reality" {
		t.Fatalf("no flag: %q %q", cc, rest)
	}
}

// The lion and the sun are Iran, also without the U+FE0F that some apps drop,
// and so are the two letters that people typed and older links carry: the user
// page draws the same picture for all of them.
func TestLionSunNames(t *testing.T) {
	for _, flag := range []string{lionSun, "\U0001F981\u2600", "🇮🇷"} {
		name := flag + " Dunvex · Reality"
		if cc, rest := splitFlag(name); cc != "IR" || rest != "Dunvex · Reality" {
			t.Errorf("split %q: %q %q", name, cc, rest)
		}
		if h := string(nameParts(name, "/s/_flag/")); !strings.Contains(h, `<img class="fl" src="/s/_flag/ir.svg?v=2"`) || strings.Contains(h, flag) {
			t.Errorf("user page name of %q: %s", name, h)
		}
	}
	for _, name := range []string{"\U0001F981 Dunvex", "\u2600\uFE0F Dunvex", "\u2600\uFE0F\U0001F981 Dunvex"} {
		if cc, rest := splitFlag(name); cc != "" || rest != name {
			t.Errorf("%q has no flag: %q %q", name, cc, rest)
		}
	}
}

// Every config's name starts with the flag of the server its traffic leaves
// from, through a relay too; the owner can turn that off.
func TestConfigNameFlags(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("domain", "vpn.example.com")
	srv := &Server{Home: t.TempDir(), Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	fra := &store.Node{Name: "Frankfurt", Address: "198.51.100.8", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	shz := &store.Node{Name: "Shiraz", Address: "198.51.100.10", AgentPort: 62050, Enabled: true, Role: store.RoleServer}
	relay := &store.Node{Name: "Tehran", Address: "198.51.100.9", AgentPort: 2096, Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward}
	for _, n := range []*store.Node{fra, shz, relay} {
		if err := st.CreateNode(n); err != nil {
			t.Fatal(err)
		}
	}
	here := &store.Inbound{Preset: "vless-reality-universal", Port: 443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "vpn.example.com")}
	there := &store.Inbound{NodeID: fra.ID, Preset: "vless-reality-universal", Port: 8443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "")}
	inIran := &store.Inbound{NodeID: shz.ID, Preset: "vless-reality-universal", Port: 8443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-universal"), nil, "")}
	for _, in := range []*store.Inbound{here, there, inIran} {
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
	}
	u := &store.User{Name: "ali", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true}
	st.CreateUser(u)
	srv.srvCache = []mapServer{{ID: 0, Place: &geoip.Place{CC: "FI"}}, {ID: fra.ID, Place: &geoip.Place{CC: "DE"}}, {ID: shz.ID, Place: &geoip.Place{CC: "IR"}}, {ID: relay.ID, Place: &geoip.Place{CC: "IR"}}}
	srv.srvAt = time.Now()

	want := map[int64]string{here.ID: "🇫🇮 ", there.ID: "🇩🇪 ", inIran.ID: lionSun + " "}
	viaRelay, ofIran := 0, 0
	cs := srv.configsFor(u)
	if len(cs) < 4 {
		t.Fatalf("configs: %+v", cs)
	}
	for _, c := range cs {
		if !strings.HasPrefix(c.Name, want[c.InboundID]) {
			t.Errorf("%q should start with its server's flag %q", c.Name, want[c.InboundID])
		}
		if !strings.Contains(c.Link, "#"+url.PathEscape(c.Name)) {
			t.Errorf("the link should carry the flagged name: %s", c.Link)
		}
		if c.RelayID == relay.ID {
			viaRelay++ // through Tehran, out of Finland: still Finland's flag
		}
		if c.InboundID == inIran.ID {
			ofIran++
		}
	}
	if viaRelay == 0 || ofIran == 0 {
		t.Fatalf("configs through the relay (%d) and of the server in Iran (%d) were expected", viaRelay, ofIran)
	}
	for _, it := range srv.items(u) {
		if !strings.HasPrefix(it.name, want[it.in.ID]) && !strings.HasPrefix(it.name, want[it.in.CopyOf()]) {
			t.Errorf("the subscription's %q should start with its flag", it.name)
		}
	}
	// the user page draws the flag as an image, not the letters
	if h := string(nameParts(cs[0].Name, "/s/_flag/")); !strings.Contains(h, `<img class="fl" src="/s/_flag/fi.svg"`) || strings.Contains(h, "🇫🇮") {
		t.Fatalf("user page name: %s", h)
	}

	st.SetSetting(subFlagsSetting, "false")
	for _, c := range srv.configsFor(u) {
		if cc, _ := splitFlag(c.Name); cc != "" {
			t.Fatalf("flags were turned off: %q", c.Name)
		}
	}
}

// Just after a start this server does not know its own address yet: the list
// of servers is looked at again soon, so its flag does not stay missing.
func TestServerPlacesBeforeOwnAddress(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: t.TempDir(), Version: "test", St: st, Sys: &sysinfo.Sampler{}}
	if m := srv.mapServers(); len(m) != 1 || m[0].ip != "" {
		t.Fatalf("servers: %+v", m)
	}
	if left := 2*time.Minute - time.Since(srv.srvAt); left > 11*time.Second {
		t.Fatalf("without its own address the list should be looked at again within seconds, not %v", left)
	}
}

// The public page gets a flag under the subscription path; nothing else is
// served from there, and the image can never run anything.
func TestServeFlag(t *testing.T) {
	srv := &Server{UI: fstest.MapFS{"flags/de.svg": {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}}}
	w := httptest.NewRecorder()
	srv.serveFlag(w, "de.svg")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("flag: %d %v", w.Code, w.Header())
	}
	for _, bad := range []string{"DE.svg", "fr.svg", "../index.html", "de", "d.svg", "dee.svg"} {
		w := httptest.NewRecorder()
		srv.serveFlag(w, bad)
		if strings.Contains(w.Header().Get("Content-Type"), "svg") {
			t.Fatalf("%q must not be served", bad)
		}
	}
}

// The flag of Iran is not from the flag set (NOTICE): an update of the set must
// not put its own back.
func TestLionSunPicture(t *testing.T) {
	srv := &Server{UI: os.DirFS("../../web/public")}
	w := httptest.NewRecorder()
	srv.serveFlag(w, "ir.svg")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `id="flag-lion-sun"`) {
		t.Fatalf("the picture for Iran is not the Lion and Sun flag: %d %.80q", w.Code, w.Body.String())
	}
}
