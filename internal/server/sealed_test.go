package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

const sealedLine = "vless-xhttp-tls-enc"

// cdnPanel is a panel whose own name is vpn.example.com and that has a
// WebSocket line behind the CDN name cdn.example.net.
func cdnPanel(t *testing.T) (*Server, *client, *store.User, *store.Inbound) {
	t.Helper()
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	srv, owner, _, u := privacyPanel(t)
	srv.dom.noKick = true
	domains.Save(srv.St, domains.List{Domains: []domains.Domain{{Name: "vpn.example.com", Role: domains.Direct, Configs: true}, {Name: "cdn.example.net", Role: domains.CDN, Configs: true}}, CDNDirect: true})
	ws := &store.Inbound{Preset: "vless-ws-tls", Port: testPort(t), Enabled: true, Params: protocol.Defaults(protocol.Get("vless-ws-tls"), nil, "vpn.example.com")}
	if err := srv.St.CreateInbound(ws); err != nil {
		t.Fatal(err)
	}
	return srv, owner, u, ws
}

// plainList is the subscription at its plain address, as the app with this
// User-Agent gets it.
func plainList(t *testing.T, srv *Server, u *store.User, ua string) string {
	t.Helper()
	code, body := get(t, srv, srv.SubPath()+u.SubToken, ua)
	if code != 200 {
		t.Fatalf("%s: %d", ua, code)
	}
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("%s: not a list of links: %v", ua, err)
	}
	return string(raw)
}

// The sealed line goes to the apps that are known to open it, and to nobody
// else; the ordinary lines go to all of them as before.
func TestSealedLineOnlyWhereItOpens(t *testing.T) {
	srv, _, u, _ := cdnPanel(t)
	p := protocol.Get(sealedLine)
	if p == nil {
		t.Fatal("no sealed line")
	}
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: testPort(t), Enabled: true, Params: protocol.Defaults(p, nil, "vpn.example.com")}); err != nil {
		t.Fatal(err)
	}
	const sealed = "encryption=mlkem768x25519plus"
	for ua, opens := range map[string]bool{
		"v2rayNG/2.0.1":                true,
		"v2rayN/7.15.4":                true,
		"Happ/3.9.0/ios":               true,
		"Dunvex/1.0.0 (android)":       true,
		"HiddifyNext/5.9.15 (android)": true,
		"HiddifyNext/5.5.0 (android)":  false,
		"Streisand/1.6.52":             false,
		"V2Box/9.5":                    false,
		"Shadowrocket/2070":            false,
		"Karing/1.2.19":                false,
		"okhttp/4.12":                  false,
		"":                             false,
	} {
		list := plainList(t, srv, u, ua)
		if n := strings.Count(list, sealed); (n > 0) != opens {
			t.Errorf("%q: %d sealed links, opens them: %v", ua, n, opens)
		}
		if n := strings.Count(list, "encryption=none&"); n < 2 {
			t.Errorf("%q: only %d of the ordinary links\n%s", ua, n, list)
		}
		// the same app at the same address with ?format=xray; what Hiddify opens is known of its list only
		opens = opens && !strings.HasPrefix(ua, "Hiddify")
		_, body := get(t, srv, srv.SubPath()+u.SubToken+"?format=xray", ua)
		if strings.Contains(body, "mlkem768x25519plus") != opens || !strings.Contains(body, "vpn.example.com") {
			t.Errorf("%q: opens the sealed line %v, but its Xray JSON says otherwise, or lacks the ordinary one", ua, opens)
		}
	}
	for path, opens := range map[string]bool{"app/v2rayng": true, "app/v2rayn": true, "app/happ": true, "app/v2box": false, "app/streisand": false, "app/karing": false} {
		_, body := get(t, srv, srv.SubPath()+u.SubToken+"/"+path, "")
		raw, _ := base64.StdEncoding.DecodeString(body)
		if strings.Contains(string(raw), sealed) != opens {
			t.Errorf("%s: opens the sealed line %v, but its list says otherwise", path, opens)
		}
	}
	now := time.Now().Unix()
	for form, profile := range map[string][]byte{"clash": srv.clashProfile(reqAs("mihomo/1.19.30"), u, now), "sing-box": srv.singboxProfile(reqAs("SFA/1.14.4 (sing-box 1.14.4)"), u, now)} {
		if strings.Contains(string(profile), p.Name) {
			t.Errorf("%s has a line it cannot encrypt", form)
		}
	}
}

// Somebody who runs the panel today is told once that the CDN reads the lines
// behind it. Until the answer nothing changes; a yes adds the sealed line on a
// port that is open already and leaves the present links as they are.
func TestOwnerIsAskedAboutTheSealedLineOnce(t *testing.T) {
	for _, yes := range []bool{true, false} {
		srv, owner, u, ws := cdnPanel(t)
		if got := asks(t, owner); !slices.Equal(got, []string{"cdnseal"}) {
			t.Fatalf("asked: %v", got)
		}
		// one user is limited to this line, another to a line of another kind
		u.InboundIDs = []int64{ws.ID}
		srv.St.UpdateUser(u)
		other := &store.User{Name: "omid", UUID: "99999999-2222-3333-4444-555555555555", Password: "omid-pass", SubToken: "omid-token-0123456789", Enabled: true, InboundIDs: []int64{ws.ID + 100}}
		srv.St.CreateUser(other)
		before := plainList(t, srv, u, "v2rayNG/2.0.1")
		if len(sealedLines(srv)) != 0 {
			t.Fatal("added without a word")
		}
		code, out := owner.do("POST", "/privacy", map[string]any{"key": "cdnseal", "yes": yes})
		if code != 200 || fmt.Sprint(out["asks"]) != "[]" {
			t.Fatalf("answer: %d %v", code, out)
		}
		if got := asks(t, owner); len(got) != 0 {
			t.Errorf("asked again: %v", got)
		}
		after := plainList(t, srv, u, "v2rayNG/2.0.1")
		for _, l := range strings.Split(before, "\n") {
			if !strings.Contains(after, l) && !strings.Contains(l, "127.0.0.1") {
				t.Errorf("answer %v changed a link that is out: %s", yes, l)
			}
		}
		made := sealedLines(srv)
		if !yes {
			if len(made) != 0 || strings.Contains(after, "mlkem768") {
				t.Error("added after a no")
			}
			continue
		}
		if len(made) != 1 || made[0].Port != ws.Port || !made[0].Enabled {
			t.Fatalf("made: %+v", made)
		}
		if !slices.ContainsFunc(strings.Split(after, "\n"), func(l string) bool {
			return strings.Contains(l, "@cdn.example.net:"+strconv.Itoa(ws.Port)+"?") && strings.Contains(l, "encryption=mlkem768x25519plus")
		}) {
			t.Errorf("no sealed link through the CDN:\n%s", after)
		}
		if strings.Contains(plainList(t, srv, other, "v2rayNG/2.0.1"), "mlkem768") {
			t.Error("given to a user who may not use the line beside it")
		}
		// the owner takes it out again: that holds
		srv.St.DeleteInbound(made[0].ID)
		if got := asks(t, owner); len(got) != 0 {
			t.Errorf("asked after it was taken out: %v", got)
		}
	}

	// nothing to ask: no CDN in front, or only lines it cannot read
	srv, owner, _, ws := cdnPanel(t)
	domains.Save(srv.St, domains.List{Domains: []domains.Domain{{Name: "vpn.example.com", Role: domains.Direct, Configs: true}}})
	if got := asks(t, owner); len(got) != 0 {
		t.Errorf("asked without a CDN: %v", got)
	}
	srv, owner, _, ws = cdnPanel(t)
	srv.St.DeleteInbound(ws.ID)
	srv.St.CreateInbound(&store.Inbound{Preset: "vmess-ws-tls", Port: ws.Port, Enabled: true, Params: protocol.Defaults(protocol.Get("vmess-ws-tls"), nil, "vpn.example.com")})
	if got := asks(t, owner); len(got) != 0 {
		t.Errorf("asked about a line the CDN cannot read: %v", got)
	}
}

// A new installation gets the sealed line by itself with the first line a CDN
// can read, or with the CDN name when the line was there first; once. A sealed
// line its owner takes out stays out.
func TestNewInstallationGetsTheSealedLine(t *testing.T) {
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	presets := func(srv *Server) (out []string) {
		ins, _ := srv.St.Inbounds()
		for _, in := range ins {
			out = append(out, in.Preset)
		}
		slices.Sort(out)
		return out
	}
	for _, nameFirst := range []bool{true, false} {
		srv, owner, _, _ := privacyPanel(t)
		srv.dom.noKick = true
		srv.St.SetSetting("cdn_sealed", "auto") // cmd/dunvex/starter.go sets it on a first installation
		direct := domains.Domain{Name: "vpn.example.com", Role: domains.Direct, Configs: true}
		behind := domains.List{Domains: []domains.Domain{direct, {Name: "cdn.example.net", Role: domains.CDN, Configs: true}}}
		if nameFirst {
			domains.Save(srv.St, behind)
		} else {
			domains.Save(srv.St, domains.List{Domains: []domains.Domain{direct}})
		}
		if code, out := owner.do("POST", "/inbounds", map[string]any{"preset": "vless-ws-tls", "port": freePort(24600)}); code != 200 {
			t.Fatalf("add: %d %v", code, out)
		}
		if !nameFirst {
			if got := presets(srv); !slices.Equal(got, []string{"vless-ws-tls"}) {
				t.Fatalf("without a CDN name: %v", got)
			}
			if code, out := owner.do("PUT", "/cdn", map[string]any{"enabled": true, "domain": "cdn.example.net", "addresses": []any{}, "direct": true}); code != 200 {
				t.Fatalf("the CDN name: %d %v", code, out)
			}
		}
		if got := presets(srv); !slices.Equal(got, []string{"vless-ws-tls", sealedLine}) {
			t.Fatalf("CDN name first %v: %v", nameFirst, got)
		}
		if got := asks(t, owner); len(got) != 0 {
			t.Errorf("a new installation is asked: %v", got)
		}
		ins, _ := srv.St.Inbounds()
		for _, in := range ins {
			if in.Preset == sealedLine {
				srv.St.DeleteInbound(in.ID)
			}
		}
		if code, _ := owner.do("POST", "/inbounds", map[string]any{"preset": "trojan-ws-tls", "port": freePort(24700)}); code != 200 {
			t.Fatal("add")
		}
		if got := presets(srv); slices.Contains(got, sealedLine) {
			t.Errorf("it came back: %v", got)
		}
	}
}

// sealedLines are the lines of this server that a CDN cannot read.
func sealedLines(srv *Server) (out []*store.Inbound) {
	ins, _ := srv.St.Inbounds()
	for _, in := range ins {
		if in.Preset == sealedLine {
			out = append(out, in)
		}
	}
	return out
}

// With this server's own ECH a line that has its port to itself holds the keys
// there and its links carry ech=. The front of a shared port has none, so the
// sealed line goes where no line loses them, and every link that is out keeps
// working.
func TestSealedLineTakesNobodysECH(t *testing.T) {
	ports := cdnPorts(protocol.Get(sealedLine))
	add := func(t *testing.T, srv *Server, preset string, port int) *store.Inbound {
		t.Helper()
		in := &store.Inbound{Preset: preset, Port: port, Enabled: true, Params: protocol.Defaults(protocol.Get(preset), nil, "vpn.example.com")}
		if err := srv.St.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	yes := func(owner *client) (int, string) {
		code, out := owner.do("POST", "/privacy", map[string]any{"key": "cdnseal", "yes": true})
		return code, fmt.Sprint(out["error"])
	}

	t.Run("a line alone on its port", func(t *testing.T) {
		srv, owner, u, ws := cdnPanel(t)
		srv.St.SetSetting(echDirectSetting, "true")
		off := add(t, srv, "vless-httpupgrade-tls", ports[0]) // switched off for now: its links come back with it
		off.Enabled = false
		srv.St.UpdateInbound(off)
		before := plainList(t, srv, u, "v2rayNG/2.0.1")
		if !strings.Contains(before, "ech=") {
			t.Fatalf("no link carries this server's ECH:\n%s", before)
		}
		if code, why := yes(owner); code != 200 {
			t.Fatalf("%d %s", code, why)
		}
		after := plainList(t, srv, u, "v2rayNG/2.0.1")
		for _, l := range strings.Split(before, "\n") {
			if strings.Contains(l, "ech=") && !strings.Contains(after, l) {
				t.Errorf("a link that is out no longer opens: %s", l)
			}
		}
		made := sealedLines(srv)
		if len(made) != 1 || made[0].Port == ws.Port || made[0].Port == off.Port || !slices.Contains(ports, made[0].Port) {
			t.Fatalf("not on a port of its own that a CDN passes on: %+v", made)
		}
		if !strings.Contains(after, "@cdn.example.net:"+strconv.Itoa(made[0].Port)+"?") {
			t.Errorf("no link through the CDN to the sealed line:\n%s", after)
		}
	})

	t.Run("lines that share a port have lost it already", func(t *testing.T) {
		srv, owner, _, ws := cdnPanel(t)
		srv.St.SetSetting(echDirectSetting, "true")
		add(t, srv, "vless-xhttp-tls", ws.Port)
		if code, why := yes(owner); code != 200 {
			t.Fatalf("%d %s", code, why)
		}
		if made := sealedLines(srv); len(made) != 1 || made[0].Port != ws.Port {
			t.Errorf("not beside the lines that share %d: %+v", ws.Port, made)
		}
	})

	t.Run("no port is left", func(t *testing.T) {
		srv, owner, _, _ := cdnPanel(t)
		srv.St.SetSetting(echDirectSetting, "true")
		for i, port := range ports {
			add(t, srv, []string{"vless-xhttp-tls", "vless-ws-tls", "vless-httpupgrade-tls", "vless-grpc-tls", "trojan-ws-tls", "vmess-ws-tls"}[i], port)
		}
		if code, why := yes(owner); code != 400 || !strings.Contains(why, "ECH") {
			t.Errorf("the owner does not read why: %d %s", code, why)
		}
		if made := sealedLines(srv); len(made) != 0 {
			t.Errorf("it took the ECH of a line: port %d", made[0].Port)
		}
		if got := asks(t, owner); !slices.Equal(got, []string{"cdnseal"}) {
			t.Errorf("still to be answered: %v", got)
		}
	})
}

// Two admins, or one in two tabs, answer in the same moment: one line, and
// nobody's list loses it.
func TestAnswersAtOnceAddOneSealedLine(t *testing.T) {
	srv, _, u, ws := cdnPanel(t)
	for round := range 12 {
		for _, in := range sealedLines(srv) {
			srv.St.DeleteInbound(in.ID)
		}
		srv.St.SetSetting(CDNSealKey, "")
		u.InboundIDs = []int64{ws.ID}
		srv.St.UpdateUser(u)
		var answers sync.WaitGroup
		at := make(chan struct{})
		for range 8 {
			answers.Go(func() {
				<-at
				w := httptest.NewRecorder()
				srv.answerPrivacy(w, httptest.NewRequest("POST", "/privacy", strings.NewReader(`{"key":"cdnseal","yes":true}`)))
				if w.Code != 200 {
					t.Errorf("%d %s", w.Code, w.Body)
				}
			})
		}
		close(at)
		answers.Wait()
		made := sealedLines(srv)
		if len(made) != 1 {
			t.Fatalf("round %d: %d sealed lines", round, len(made))
		}
		if got, _ := srv.St.UserByID(u.ID); !slices.Equal(got.InboundIDs, []int64{ws.ID, made[0].ID}) {
			t.Fatalf("round %d: the limited user has %v, want %v", round, got.InboundIDs, []int64{ws.ID, made[0].ID})
		}
	}
}

// Of what Cloudflare puts in front besides a CDN name only a named tunnel
// carries the sealed line: a Worker passes WebSocket on, a quick tunnel one
// protocol. With those alone nobody is asked and nothing is added.
func TestSealedLineNeedsAWayThatCarriesIt(t *testing.T) {
	srv, owner, _, _ := cdnPanel(t)
	domains.Save(srv.St, domains.List{Domains: []domains.Domain{{Name: "vpn.example.com", Role: domains.Direct, Configs: true}}})
	for _, c := range []struct {
		id      string
		net     entryNet
		carries bool
	}{
		{entryWorker, entryNet{On: true}, false},
		{entryTunnel, entryNet{On: true}, false},
		{entryTunnel, entryNet{On: true, Mode: tunnelQuick}, false},
		{entryTunnel, entryNet{Mode: tunnelNamed, Host: "tunnel.example.net"}, false},
		{entryTunnel, entryNet{On: true, Mode: tunnelNamed, Host: "tunnel.example.net"}, true},
	} {
		for _, in := range sealedLines(srv) {
			srv.St.DeleteInbound(in.ID)
		}
		srv.St.SetSetting(CDNSealKey, "")
		b, _ := json.Marshal(map[string]entryNet{c.id: c.net})
		srv.St.SetSetting(entriesKey, string(b))
		if got := asks(t, owner); (len(got) == 1) != c.carries {
			t.Errorf("%s %+v: asked %v", c.id, c.net, got)
		}
		srv.St.SetSetting(CDNSealKey, "auto") // a new installation
		if added := srv.autoSeal(); added != c.carries || (len(sealedLines(srv)) == 1) != c.carries {
			t.Errorf("%s %+v: added by itself: %v", c.id, c.net, added)
		}
	}
}

// Whoever is limited to a line gets the sealed one beside it: the users of
// today, and those a plan or the trial gives the same list to later.
func TestPlansAndTheTrialGetTheSealedLineToo(t *testing.T) {
	srv, owner, u, ws := cdnPanel(t)
	plan := func(ids ...int64) *store.Plan {
		p := &store.Plan{Name: fmt.Sprint(ids), Days: 30, Enabled: true, InboundIDs: ids}
		if err := srv.St.SavePlan(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	bronze, all, other := plan(ws.ID), plan(), plan(ws.ID+100)
	billing.ApplyPlan(u, bronze, time.Now().Unix(), false)
	srv.St.UpdateUser(u)
	bot.SaveTrial(srv.St, bot.TrialSettings{On: true, Hours: 5, Inbounds: []int64{ws.ID}, Channel: "@mychannel"})
	if code, out := owner.do("POST", "/privacy", map[string]any{"key": "cdnseal", "yes": true}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	made := sealedLines(srv)
	if len(made) != 1 {
		t.Fatalf("made: %+v", made)
	}
	both := []int64{ws.ID, made[0].ID}
	for _, c := range []struct {
		plan *store.Plan
		want []int64
	}{{bronze, both}, {all, []int64{}}, {other, []int64{ws.ID + 100}}} {
		if got, _ := srv.St.PlanByID(c.plan.ID); !slices.Equal(got.InboundIDs, c.want) {
			t.Errorf("plan %s has %v, want %v", c.plan.Name, got.InboundIDs, c.want)
		}
	}
	// a renewal takes the plan's list: the line stays
	now, _ := srv.St.PlanByID(bronze.ID)
	u, _ = srv.St.UserByID(u.ID)
	billing.ApplyPlan(u, now, time.Now().Unix(), true)
	if !slices.Equal(u.InboundIDs, both) {
		t.Errorf("after a renewal: %v, want %v", u.InboundIDs, both)
	}
	if tr := bot.LoadTrial(srv.St); !slices.Equal(tr.Inbounds, both) || !tr.On || tr.Hours != 5 || tr.Channel != "@mychannel" {
		t.Errorf("the trial: %+v, want the lines %v", tr, both)
	}
}

// get fetches a path of the panel as the app with this User-Agent.
func get(t *testing.T, srv *Server, path, ua string) (int, string) {
	t.Helper()
	r := reqAs(ua)
	at, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	r.URL, r.RequestURI = at, path
	if strings.HasPrefix(ua, "Mozilla") {
		r.Header.Set("Accept", "text/html") // a browser gets the user's page
	}
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
