package server

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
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

// privacyPanel is a panel with one user, signed in as its owner. No core is
// installed, so nothing starts.
func privacyPanel(t *testing.T) (*Server, *client, string, *store.User) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	st.SetSetting("host", "203.0.113.7")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	u := &store.User{Name: "sara", UUID: util.UUID(), Password: "sara-pass", SubToken: util.RandomString(20), Enabled: true}
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}
	return srv, owner, ts.URL, u
}

// asks are the keys of the open privacy questions.
func asks(t *testing.T, owner *client) (keys []string) {
	t.Helper()
	code, out := owner.do("GET", "/privacy", nil)
	if code != 200 {
		t.Fatalf("privacy: %d %v", code, out)
	}
	for _, a := range out["asks"].([]any) {
		keys = append(keys, a.(map[string]any)["key"].(string))
	}
	return keys
}

// userPage is a user's page as a browser shows its text.
func userPage(t *testing.T, base string, srv *Server, u *store.User) string {
	t.Helper()
	r, err := http.NewRequest("GET", base+srv.SubPath()+u.SubToken+"?lang=en", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("User-Agent", "Mozilla/5.0")
	r.Header.Set("Accept", "text/html")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return html.UnescapeString(string(b))
}

// An OpenVPN from before is asked about once: until the owner says so nothing
// changes for its users, the answer holds, and the question does not return.
// Its users are told to download the file again; those of a new one are not.
func TestOpenVPNIPv6IsAskedOnce(t *testing.T) {
	const again = "download it once more"
	// the owner answers with a button, after saving the inbound for another
	// reason, or with the switch in the inbound itself
	for _, c := range []struct{ yes, saved, form bool }{{yes: true}, {saved: true}, {yes: true, form: true}} {
		srv, owner, base, u := privacyPanel(t)
		p := protocol.Get(protocol.OvpnUDP)
		in := &store.Inbound{Preset: p.ID, Port: 1194, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		delete(in.Params, protocol.OvpnIPv6) // as an earlier version saved it
		if err := srv.St.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		if k := asks(t, owner); len(k) != 1 || k[0] != "ovpn6" {
			t.Fatalf("questions %v", k)
		}
		put := func(params map[string]any) {
			t.Helper()
			if code, out := owner.do("PUT", fmt.Sprintf("/inbounds/%d", in.ID), map[string]any{"params": params}); code != 200 {
				t.Fatal(out)
			}
		}
		if c.saved {
			put(map[string]any{"dns": "9.9.9.9"})
		}
		if k := asks(t, owner); len(k) != 1 {
			t.Fatalf("saving the inbound answered for the owner: %v", k)
		}
		if !strings.Contains(userPage(t, base, srv, u), again) {
			t.Error("the user is not told to download the file again")
		}
		if c.form {
			put(map[string]any{protocol.OvpnIPv6: c.yes})
		} else if code, out := owner.do("POST", "/privacy", map[string]any{"key": "ovpn6", "yes": c.yes}); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		if k := asks(t, owner); len(k) != 0 {
			t.Errorf("asked again: %v", k)
		}
		got, err := srv.St.InboundByID(in.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Bool(protocol.OvpnIPv6) != c.yes {
			t.Errorf("answered %v, kept %v", c.yes, got.Params[protocol.OvpnIPv6])
		}
		if !strings.Contains(userPage(t, base, srv, u), again) {
			t.Errorf("%+v: after the answer the user is no longer told to download the file again", c)
		}
	}

	srv, owner, base, u := privacyPanel(t)
	p := protocol.Get(protocol.OvpnUDP)
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: 1194, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	if k := asks(t, owner); len(k) != 0 {
		t.Errorf("a new OpenVPN is asked about: %v", k)
	}
	if page := userPage(t, base, srv, u); strings.Contains(page, again) || !strings.Contains(page, "Import the file in OpenVPN Connect") {
		t.Error("a new file is announced as an old one")
	}
	if code, _ := owner.do("POST", "/privacy", map[string]any{"key": "what", "yes": true}); code != 400 {
		t.Errorf("an unknown question: %d", code)
	}
}
