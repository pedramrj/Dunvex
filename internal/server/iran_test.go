package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func iranServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := HashPassword("owner-pass-1")
	st.UpsertAdmin("boss", hash)
	engine.EnsureHealthKey(st)
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.Mgr = engine.NewManager(st, dir, filepath.Join(dir, "run"), func() protocol.Env { return srv.Env() })
	return srv, st
}

// tlsSite serves TLS on a local port; while reset is set it resets every
// connection right after the handshake, as the filter does to some names.
func tlsSite(t *testing.T, reset *atomic.Bool) int {
	t.Helper()
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	cert := ts.TLS.Certificates[0]
	ts.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
				if s.Handshake() != nil {
					c.Close()
					return
				}
				if reset.Load() {
					buf := make([]byte, 64)
					c.SetReadDeadline(time.Now().Add(2 * time.Second))
					s.Read(buf)
					c.(*net.TCPConn).SetLinger(0)
					c.Close()
					return
				}
				s.Write([]byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"))
				time.Sleep(200 * time.Millisecond)
				s.Close()
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func healthEvents(st *store.Store) []string {
	var out []string
	for _, e := range st.Events(100) {
		if e.Kind == "health" {
			out = append(out, e.Message)
		}
	}
	return out
}

// "Seen from Iran": the relay gets the start of every config abroad (no
// keys), tries them, and the panel keeps the results and reports changes.
func TestSeenFromIran(t *testing.T) {
	srv, st := iranServer(t)
	st.SetSetting("host", "127.0.0.1") // the configs' address: the test listeners

	var realityReset, trojanReset atomic.Bool
	realityPort, trojanPort := tlsSite(t, &realityReset), tlsSite(t, &trojanReset)
	plain, _ := net.Listen("tcp", "127.0.0.1:0")
	defer plain.Close()
	go func() {
		for {
			c, err := plain.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	add := func(preset string, port int, params map[string]any) *store.Inbound {
		p := protocol.Get(preset)
		in := &store.Inbound{Preset: preset, Port: port, Enabled: true, Params: protocol.Defaults(p, params, "")}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	reality := add("vless-reality-vision", realityPort, map[string]any{"sni": "www.speedtest.net"})
	trojan := add("trojan-reality", trojanPort, map[string]any{"sni": "www.yahoo.com"})
	mieru := add("mieru", plain.Addr().(*net.TCPAddr).Port, nil)
	add("tuic", 30445, nil)                                         // UDP: the relay tries TCP only
	add("dnstt", 53, map[string]any{"xdnsDomain": "t.example.com"}) // a DNS tunnel dials no address

	tehran := &store.Node{Name: "tehran", Address: "192.0.2.10", AgentPort: 62050, Fingerprint: strings.Repeat("ab", 32), Enabled: true, Role: store.RoleRelay}
	if err := st.CreateNode(tehran); err != nil {
		t.Fatal(err)
	}

	// what the relay is sent: addresses, ports and names only
	want := srv.desired(tehran)
	if want.Probe == nil || want.Probe.Every != 30*60 || len(want.Probe.Targets) != 3 {
		t.Fatalf("probe config: %+v", want.Probe)
	}
	byID := map[int64]relay.ProbeTarget{}
	for _, tg := range want.Probe.Targets {
		byID[tg.InboundID] = tg
	}
	if tg := byID[reality.ID]; tg.Addr != net.JoinHostPort("127.0.0.1", itoa(int64(realityPort))) || tg.SNI != "www.speedtest.net" || tg.Network != "tcp" {
		t.Fatalf("reality target: %+v", tg)
	}
	if tg := byID[mieru.ID]; tg.SNI != "" || tg.Addr == "" {
		t.Fatalf("mieru target: %+v", tg)
	}
	raw, _ := json.Marshal(want)
	hu := engine.HealthUser(st)
	if strings.Contains(string(raw), hu.UUID) || strings.Contains(string(raw), hu.Password) || strings.Contains(string(raw), reality.Str("privateKey")) {
		t.Fatal("the relay must not get a user's keys or the inbounds' secrets")
	}
	if len(want.Users) != 0 || len(want.Inbounds) != 0 {
		t.Fatal("a relay serves no protocols")
	}

	// the relay's rounds, as its agent runs them
	p := &relay.Prober{Handshake: 2 * time.Second, After: time.Second}
	round := func() {
		t.Helper()
		p.Apply(srv.desired(tehran).Probe)
		p.RunRound(context.Background())
		rep := p.Report()
		rep.At = time.Now().UnixNano() // a new round each time, even within one second
		srv.ingestProbe(tehran, rep)
	}
	status := func() map[int64]store.ProbeRow {
		rows, _ := st.ProbesOf(tehran.ID)
		out := map[int64]store.ProbeRow{}
		for _, r := range rows {
			out[r.InboundID] = r
		}
		return out
	}
	trojanReset.Store(true) // blocked from the start: no event, it never worked
	round()
	got := status()
	if r := got[reality.ID]; r.Status != relay.ProbeOK || r.TLSMS <= 0 || r.LastOK == 0 || r.Name == "" {
		t.Fatalf("reality: %+v", r)
	}
	if r := got[trojan.ID]; r.Status != relay.ProbeReset || r.Stage != relay.StageAfter || r.LastOK != 0 {
		t.Fatalf("trojan: %+v", r)
	}
	if r := got[mieru.ID]; r.Status != relay.ProbeOK || r.SNI != "" {
		t.Fatalf("mieru: %+v", r)
	}
	if ev := healthEvents(st); len(ev) != 0 {
		t.Fatalf("events after the first round: %v", ev)
	}
	firstOK := got[reality.ID].Since

	// Reality starts getting reset after its handshake: one event
	realityReset.Store(true)
	round()
	got = status()
	if r := got[reality.ID]; r.Status != relay.ProbeReset || r.Since == firstOK || r.LastOK == 0 {
		t.Fatalf("reality blocked: %+v", r)
	}
	ev := healthEvents(st)
	if len(ev) != 1 || !strings.Contains(ev[0], "relay tehran") || !strings.Contains(ev[0], "2 of 3 configs are blocked") ||
		!strings.Contains(ev[0], "reset right after the TLS handshake") || !strings.Contains(ev[0], got[reality.ID].Name) {
		t.Fatalf("events: %v", ev)
	}
	blockedSince := got[reality.ID].Since
	round() // still blocked: no new event, the same "since"
	if r := status()[reality.ID]; r.Since != blockedSince || len(healthEvents(st)) != 1 {
		t.Fatalf("still blocked: %+v %v", r, healthEvents(st))
	}

	// the API: the results with the relay's name, for the Protocols and Servers pages
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	if code, _ := owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"}); code != 200 {
		t.Fatal("login")
	}
	_, out := owner.do("GET", "/iran", nil)
	results, _ := out["results"].([]any)
	relays, _ := out["relays"].([]any)
	if out["every"] != 30.0 || out["configs"] != 3.0 || len(results) != 3 || len(relays) != 1 {
		t.Fatalf("GET /iran: %v", out)
	}
	if r := relays[0].(map[string]any); r["name"] != "tehran" || r["blocked"] != 2.0 || r["ok"] != 1.0 || r["cut"] != false {
		t.Fatalf("relay: %v", r)
	}
	for _, x := range results {
		r := x.(map[string]any)
		if r["relay"] != "tehran" || r["preset"] == "" {
			t.Fatalf("result: %v", r)
		}
	}

	// back: an event
	realityReset.Store(false)
	round()
	if ev := healthEvents(st); len(ev) != 2 || !strings.Contains(ev[0], "reachable again") {
		t.Fatalf("events: %v", ev)
	}

	// "check now" raises the round the relay is asked for
	before := srv.desired(tehran).Probe.Round
	if code, _ := owner.do("POST", "/iran/check", nil); code != 202 {
		t.Fatal("check now")
	}
	if srv.desired(tehran).Probe.Round != before+1 {
		t.Fatal("the round did not move")
	}

	// a relay whose own way out is cut reaches nothing: one event, not one per config
	cut := &relay.Prober{Connect: 100 * time.Millisecond, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	cut.Apply(srv.desired(tehran).Probe)
	cut.RunRound(context.Background())
	rep := cut.Report()
	rep.At = time.Now().UnixNano()
	srv.ingestProbe(tehran, rep)
	ev = healthEvents(st)
	if len(ev) != 3 || !strings.Contains(ev[0], "reaches none of the 3 configs") {
		t.Fatalf("cut off: %v", ev)
	}
	if _, out := owner.do("GET", "/iran", nil); out["relays"].([]any)[0].(map[string]any)["cut"] != true {
		t.Fatalf("cut: %v", out["relays"])
	}
	round() // reaches them again
	if ev := healthEvents(st); len(ev) != 4 || !strings.Contains(ev[0], "reaches the configs abroad again") {
		t.Fatalf("events: %v", ev)
	}

	// off: the relay gets nothing to try, and "check now" says why not
	if code, _ := owner.do("PUT", "/iran", map[string]any{"every": 0}); code != 200 {
		t.Fatal("turn off")
	}
	if srv.desired(tehran).Probe != nil {
		t.Fatal("off: no probe config")
	}
	if code, _ := owner.do("POST", "/iran/check", nil); code != 409 {
		t.Fatal("check while off")
	}
	if code, _ := owner.do("PUT", "/iran", map[string]any{"every": 7}); code != 400 {
		t.Fatal("a schedule not on offer")
	}

	// removing the relay removes what it measured
	if err := st.DeleteNode(tehran.ID); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.ProbesOf(tehran.ID); len(rows) != 0 {
		t.Fatalf("left: %+v", rows)
	}
}

// IP wear: the traffic each server's address carried since it changed.
func TestIPWear(t *testing.T) {
	srv, st := iranServer(t)
	st.SetSetting("host", "203.0.113.7")
	gb := int64(1 << 30)
	local := &store.Inbound{Preset: "vless-reality-vision", Port: 2443, Enabled: true, Params: protocol.Defaults(protocol.Get("vless-reality-vision"), nil, "")}
	st.CreateInbound(local)
	frankfurt := &store.Node{Name: "frankfurt", Address: "198.51.100.4", AgentPort: 62050, Fingerprint: strings.Repeat("cd", 32), Enabled: true}
	tehran := &store.Node{Name: "tehran", Address: "192.0.2.10", AgentPort: 62050, Fingerprint: strings.Repeat("ab", 32), Enabled: true, Role: store.RoleRelay, RelayTarget: 0}
	st.CreateNode(frankfurt)
	st.CreateNode(tehran)
	remote := &store.Inbound{Preset: "trojan-reality", Port: 2096, Enabled: true, NodeID: frankfurt.ID, Params: protocol.Defaults(protocol.Get("trojan-reality"), nil, "")}
	st.CreateInbound(remote)

	// the addresses are first seen: the count starts now, marked partial
	st.AddTraffic(time.Now(), nil, map[int64]store.Traffic{local.ID: {Up: gb, Down: gb}}) // before: not counted
	srv.wearTick()
	w, err := st.WearOf(0)
	if err != nil || w.IP != "203.0.113.7" || w.Bytes != 0 || !w.Partial {
		t.Fatalf("local: %+v %v", w, err)
	}
	if w, err := st.WearOf(frankfurt.ID); err != nil || w.IP != "198.51.100.4" {
		t.Fatalf("node: %+v %v", w, err)
	}
	if _, err := st.WearOf(tehran.ID); err == nil {
		t.Fatal("a relay inside Iran wears no foreign address")
	}

	// traffic adds up, the node's exactly once per batch
	st.AddTraffic(time.Now(), nil, map[int64]store.Traffic{local.ID: {Up: 20 * gb, Down: 25 * gb}})
	st.AddNodeTraffic(frankfurt.ID, 1, time.Now(), nil, map[int64]store.Traffic{remote.ID: {Up: gb, Down: 2 * gb}})
	st.AddNodeTraffic(frankfurt.ID, 1, time.Now(), nil, map[int64]store.Traffic{remote.ID: {Up: gb, Down: 2 * gb}}) // the same batch again
	if w, _ := st.WearOf(0); w.Bytes != 45*gb {
		t.Fatalf("local bytes: %d", w.Bytes)
	}
	if w, _ := st.WearOf(frankfurt.ID); w.Bytes != 3*gb {
		t.Fatalf("node bytes: %d", w.Bytes)
	}
	srv.wearTick()
	if ev := healthEvents(st); len(ev) != 0 {
		t.Fatalf("45 of 50 GB: no alert yet: %v", ev)
	}

	// past the threshold: one alert, once
	st.AddTraffic(time.Now(), nil, map[int64]store.Traffic{local.ID: {Down: 6 * gb}})
	srv.wearTick()
	srv.wearTick()
	ev := healthEvents(st)
	if len(ev) != 1 || !strings.Contains(ev[0], "203.0.113.7") || !strings.Contains(ev[0], "51.0 GB") || !strings.Contains(ev[0], "net4people #628") {
		t.Fatalf("alert: %v", ev)
	}

	// the API: both servers against the threshold
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	owner := newClient(t, ts.URL)
	owner.do("POST", "/login", map[string]string{"username": "boss", "password": "owner-pass-1"})
	_, out := owner.do("GET", "/iran", nil)
	wear, _ := out["wear"].([]any)
	if len(wear) != 2 || out["wearGB"] != 50.0 || out["wearDays"] != 4.0 {
		t.Fatalf("GET /iran: %v", out)
	}
	l, n := wear[0].(map[string]any), wear[1].(map[string]any)
	if l["server"] != "" || l["level"] != "past" || l["dataPct"] != 102.0 || l["reality"] != true || l["partial"] != true {
		t.Fatalf("local: %v", l)
	}
	if n["server"] != "frankfurt" || n["level"] != "fresh" || n["dataPct"] != 6.0 || n["timePct"] != 0.0 {
		t.Fatalf("node: %v", n)
	}

	// a lower threshold puts the node past it too
	if code, _ := owner.do("PUT", "/iran", map[string]any{"wearGB": 2}); code != 200 {
		t.Fatal("threshold")
	}
	srv.wearTick()
	if ev := healthEvents(st); len(ev) != 2 || !strings.Contains(ev[0], "frankfurt") {
		t.Fatalf("events: %v", ev)
	}

	// a name instead of an IP (a node offline behind a name, a lookup that
	// failed for a moment) changes nothing
	if onlyIP("panel.example.com") != "" || onlyIP("[2001:db8::1]") != "2001:db8::1" || onlyIP(" 203.0.113.9 ") != "203.0.113.9" {
		t.Fatal("onlyIP")
	}
	frankfurt.Address = "fra.example.com"
	st.UpdateNode(frankfurt)
	srv.wearTick()
	if w, _ := st.WearOf(frankfurt.ID); w.IP != "198.51.100.4" || w.Bytes != 3*gb {
		t.Fatalf("a name reset the count: %+v", w)
	}
	frankfurt.Address = "198.51.100.4"
	st.UpdateNode(frankfurt)

	// a new address starts again; the old one is kept for the record
	st.SetSetting("host", "203.0.113.8")
	srv.wearTick()
	w, _ = st.WearOf(0)
	if w.IP != "203.0.113.8" || w.Bytes != 0 || w.Partial || w.Alerted || w.PrevIP != "203.0.113.7" || w.PrevBytes != 51*gb {
		t.Fatalf("moved: %+v", w)
	}
	moved := false
	for _, e := range st.Events(20) {
		if e.Kind == "node" && strings.Contains(e.Message, "moved from 203.0.113.7 to 203.0.113.8") {
			moved = true
		}
	}
	if !moved {
		t.Fatal("no event for the move")
	}

	// the owner starts a count again by hand
	if code, _ := owner.do("POST", "/iran/wear/"+itoa(frankfurt.ID)+"/reset", nil); code != 200 {
		t.Fatal("reset")
	}
	if w, _ := st.WearOf(frankfurt.ID); w.Bytes != 0 || w.Alerted {
		t.Fatalf("reset: %+v", w)
	}
	if code, _ := owner.do("POST", "/iran/wear/999/reset", nil); code != 404 {
		t.Fatal("reset of nothing")
	}
	st.DeleteNode(frankfurt.ID)
	if _, err := st.WearOf(frankfurt.ID); err == nil {
		t.Fatal("a removed server's count stays")
	}
}

func TestWearLevels(t *testing.T) {
	now := time.Now()
	gb := int64(1 << 30)
	at := func(bytes int64, days float64) wearView {
		return wearOf(&store.Wear{Bytes: bytes, Since: now.Add(-time.Duration(days * 24 * float64(time.Hour))).Unix()}, 50, 4, now)
	}
	if v := at(0, 30); v.Level != "fresh" || v.TimePct != 0 {
		t.Fatalf("an idle address does not wear: %+v", v)
	}
	if v := at(2*gb, 3.2); v.Level != "worn" || v.TimePct != 80 || v.DataPct != 4 {
		t.Fatalf("by time: %+v", v)
	}
	if v := at(50*gb, 0.5); v.Level != "past" || v.Pct != 100 {
		t.Fatalf("by traffic: %+v", v)
	}
}
