package server

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// SOCKS and HTTP have no encryption: everybody on the way reads the name, the
// password and the sites. A line of them that is added now stays with the
// owner until they give it out. One from before stays in its users' lists, and
// the owner is asked about it once.
func TestPlainProxiesStayWithTheOwner(t *testing.T) {
	for _, keep := range []bool{true, false} {
		t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
		srv, owner, base, u := privacyPanel(t)
		old := &store.Inbound{Preset: "socks", Port: testPort(t), Enabled: true, Remark: "old-socks", Params: map[string]any{}}
		if err := srv.St.CreateInbound(old); err != nil {
			t.Fatal(err)
		}
		made, _, msg := srv.addInbound(inboundRequest{Preset: "http", Port: freePort(24600), Remark: "new-http"})
		if msg != "" {
			t.Fatal(msg)
		}
		// what a user gets, in every form there is
		given := func() map[string][2]bool {
			out := map[string][2]bool{}
			for form, ua := range map[string]string{"links": "v2rayNG/1.10.30", "clash": "clash.meta/1.19.30", "sing-box": "SFA/1.14.4 (sing-box 1.14.4)"} {
				body := ""
				if form == "links" {
					body = plainList(t, srv, u, ua)
				} else if _, body = get(t, srv, srv.SubPath()+u.SubToken, ua); body == "" {
					t.Fatalf("%s: empty", form)
				}
				out[form] = [2]bool{strings.Contains(body, "old-socks"), strings.Contains(body, "new-http")}
			}
			page := userPage(t, base, srv, u)
			out["page"] = [2]bool{strings.Contains(page, "old-socks"), strings.Contains(page, "new-http")}
			b, err := srv.renderPack(nil, u, pageLang{c: "en"}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			out["pack"] = [2]bool{strings.Contains(string(b), "old-socks"), strings.Contains(string(b), "new-http")}
			return out
		}
		want := func(when string, oldOne, newOne bool) {
			t.Helper()
			for form, got := range given() {
				if got != [2]bool{oldOne, newOne} {
					t.Errorf("%s, %s: the old one %v (want %v), the new one %v (want %v)", when, form, got[0], oldOne, got[1], newOne)
				}
			}
		}
		// the owner sees every line, and which of them users do not get
		window := func() (held []string) {
			t.Helper()
			code, out := owner.do("GET", fmt.Sprintf("/users/%d/configs", u.ID), nil)
			list, _ := out["configs"].([]any)
			if code != 200 || len(list) != 2 {
				t.Fatalf("the owner's window: %d, %d lines", code, len(list))
			}
			for _, c := range list {
				if c := c.(map[string]any); c["held"] == true {
					held = append(held, c["preset"].(string))
				}
			}
			slices.Sort(held)
			return held
		}
		want("before the answer", true, false)
		if h := window(); !slices.Equal(h, []string{"http"}) {
			t.Errorf("before the answer the owner's window holds %v", h)
		}
		if k := asks(t, owner); !slices.Equal(k, []string{"plain"}) {
			t.Fatalf("questions %v", k)
		}
		if code, out := owner.do("POST", "/privacy", map[string]any{"key": "plain", "yes": keep}); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		want("after the answer", keep, false)
		if k := asks(t, owner); len(k) != 0 {
			t.Errorf("asked again: %v", k)
		}
		if h := window(); len(h) != map[bool]int{true: 1, false: 2}[keep] {
			t.Errorf("answered %v, the owner's window holds %v", keep, h)
		}
		// the switch in the line's own window gives the new one out
		if code, out := owner.do("PUT", fmt.Sprintf("/inbounds/%d", made.ID), map[string]any{"params": map[string]any{protocol.PlainHeld: false}}); code != 200 {
			t.Fatal(out)
		}
		want("given by its switch", keep, true)
	}
}

// "Only for me" holds in the panel too: the owner and the admins, who run the
// lines, see those that users do not get. A reseller, who hands links to users
// of his own, and the support staff, who send people theirs again, see what the
// user has.
func TestHeldLinesAreOnlyForWhoRunsThem(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	srv, owner, base, _ := privacyPanel(t)
	for id, params := range map[string]map[string]any{"socks": {}, "http": {protocol.PlainHeld: true}} {
		if err := srv.St.CreateInbound(&store.Inbound{Preset: id, Port: testPort(t), Enabled: true, Params: params}); err != nil {
			t.Fatal(err)
		}
	}
	staff := map[string]*client{store.RoleOwner: owner}
	for _, role := range []string{store.RoleAdmin, store.RoleReseller, store.RoleSupport} {
		if code, out := owner.do("POST", "/admins", map[string]any{"username": "the-" + role, "password": "long-pass-" + role, "role": role, "maxUsers": 5}); code != 200 {
			t.Fatalf("%s: %d %v", role, code, out)
		}
		staff[role] = newClient(t, base)
		if code, _ := staff[role].do("POST", "/login", map[string]string{"username": "the-" + role, "password": "long-pass-" + role}); code != 200 {
			t.Fatalf("%s: login %d", role, code)
		}
	}
	if code, out := staff[store.RoleReseller].do("POST", "/users", map[string]any{"name": "his-user"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	u, err := srv.St.UserByName("his-user")
	if err != nil {
		t.Fatal(err)
	}
	for role, held := range map[string]bool{store.RoleOwner: true, store.RoleAdmin: true, store.RoleReseller: false, store.RoleSupport: false} {
		code, out := staff[role].do("GET", fmt.Sprintf("/users/%d/configs", u.ID), nil)
		if code != 200 {
			t.Fatalf("%s: %d %v", role, code, out)
		}
		sees := map[string]bool{}
		for _, c := range out["configs"].([]any) {
			sees[c.(map[string]any)["preset"].(string)] = true
		}
		if !sees["socks"] || sees["http"] != held {
			t.Errorf("%s sees %v, want the line users have, and the held one: %v", role, sees, held)
		}
	}
}

// A line without encryption that also runs on other servers is one line to its
// owner: its copies are given out or held as it is, from the start and with the
// answer.
func TestPlainCopiesFollowTheOwnersAnswer(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	for _, keep := range []bool{true, false} {
		srv, owner, _, u := privacyPanel(t)
		var servers []int64
		for i, name := range []string{"Frankfurt", "Paris"} {
			n := &store.Node{Name: name, Address: fmt.Sprintf("198.51.100.%d", 7+i), AgentPort: 62050, Enabled: true, Role: store.RoleServer}
			if err := srv.St.CreateNode(n); err != nil {
				t.Fatal(err)
			}
			servers = append(servers, n.ID)
		}
		line := func(preset string, params map[string]any) *store.Inbound {
			in := &store.Inbound{Preset: preset, Port: testPort(t), Enabled: true, Params: params}
			if err := srv.St.CreateInbound(in); err != nil {
				t.Fatal(err)
			}
			return in
		}
		// users have the first one from before; the second is the owner's
		old, mine := line("socks", map[string]any{}), line("http", map[string]any{protocol.PlainHeld: true})
		// from an earlier version it has a copy as undecided as itself
		before := &store.Inbound{Preset: "socks", Port: old.Port, Enabled: true, NodeID: servers[1], Params: map[string]any{store.CopyOfParam: old.ID}}
		if err := srv.St.CreateInbound(before); err != nil {
			t.Fatal(err)
		}
		for in, on := range map[*store.Inbound][]int64{old: servers, mine: servers[:1]} {
			if code, out := owner.do("PUT", fmt.Sprintf("/inbounds/%d", in.ID), map[string]any{"servers": on}); code != 200 || len(srv.copiesOf(in.ID)) != len(on) {
				t.Fatalf("%d %v", code, out)
			}
		}
		given := func() (names []string) {
			for _, c := range srv.configsFor(u) {
				names = append(names, c.Preset+"@"+c.Link[strings.LastIndex(c.Link, "@")+1:strings.LastIndex(c.Link, ":")])
			}
			slices.Sort(names)
			return names
		}
		all := []string{"socks@198.51.100.7", "socks@198.51.100.8", "socks@203.0.113.7"}
		if got := given(); !slices.Equal(got, all) {
			t.Errorf("before the answer users get %v, want %v", got, all)
		}
		if k := asks(t, owner); !slices.Equal(k, []string{"plain"}) {
			t.Fatalf("questions %v", k)
		}
		if code, out := owner.do("POST", "/privacy", map[string]any{"key": "plain", "yes": keep}); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		want := map[bool][]string{true: all}[keep]
		if got := given(); !slices.Equal(got, want) {
			t.Errorf("answered %v, users get %v, want %v", keep, got, want)
		}
		if k := asks(t, owner); len(k) != 0 {
			t.Errorf("asked again: %v", k)
		}
	}
}

// A user sees which of their lines others can read, on their page and in the
// emergency pack, in every language: a line without encryption, and one whose
// app does not check that the server is the right one. In the pack such a
// tunnel comes after those whose app checks it.
func TestLinesOthersCanReadAreMarked(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	srv, _, _, u := privacyPanel(t)
	for i, id := range []string{"socks", "ssh", "slipstream", "dnstt"} {
		p := protocol.Get(id)
		in := map[string]any{}
		if protocol.IsDNSTunnel(p) {
			in["xdnsDomain"] = fmt.Sprintf("t%d.example.com", i)
		}
		if err := srv.St.CreateInbound(&store.Inbound{Preset: id, Port: 21000 + i, Enabled: true, Params: protocol.Defaults(p, in, "")}); err != nil {
			t.Fatal(err)
		}
	}
	for _, code := range []string{"fa", "en", "ar", "ru", "tr", "zh", "ur", "my", "tk"} {
		l := pageLang{c: code}
		_, page := get(t, srv, srv.SubPath()+u.SubToken+"?lang="+code, "Mozilla/5.0 (Linux; Android 14) Chrome/140")
		page = html.UnescapeString(page)
		// SOCKS; Slipstream and SlipNet's profile of the SSH line
		for key, want := range map[string]int{"openReads": 1, "appReads": 2} {
			if mark := l.t(key); mark == "" || strings.Count(page, mark) != want {
				t.Errorf("%s: the page says %s of %d lines, want %d", code, key, strings.Count(page, mark), want)
			}
		}
		b, err := srv.renderPack(nil, u, l, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		pack, T := string(b), packTextsFor(l, nil)
		for _, key := range []string{"aOpenReads", "aAppReads"} {
			if mark := string(T[key]); mark == "" || strings.Count(pack, mark) != 1 {
				t.Errorf("%s: the pack says %s of %d lines, want 1", code, key, strings.Count(pack, mark))
			}
		}
	}
	// the order in the pack
	b, err := srv.renderPack(nil, u, pageLang{c: "en"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dns := string(b)[strings.Index(string(b), `id="g-dns"`):]
	if d, s := strings.Index(dns, "<bdi>"+remarkOf(t, srv, u, "dnstt")), strings.Index(dns, "<bdi>"+remarkOf(t, srv, u, "slipstream")); d < 0 || s < 0 || s < d {
		t.Errorf("Slipstream at %d, dnstt at %d: the one whose app checks the server comes first", s, d)
	}
}

// remarkOf is the name of a user's line of a protocol.
func remarkOf(t *testing.T, srv *Server, u *store.User, preset string) string {
	t.Helper()
	for _, c := range srv.configsFor(u) {
		if c.Preset == preset {
			return html.EscapeString(c.Name)
		}
	}
	t.Fatalf("no line of %s", preset)
	return ""
}
