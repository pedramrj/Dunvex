package node

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// A relay keeps forwarding after a restart, before its panel calls again.
func TestRelayForwardsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := func() protocol.Env { return protocol.Env{Host: "127.0.0.1"} }
	mk := func() *Agent {
		a := &Agent{Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), Env: env, Relay: relay.New(nil)}
		a.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), env)
		return a
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	a := mk()
	if err := a.Apply(State{Forwards: []relay.Forward{{Name: "Reality", Listen: port, Network: "tcp", Target: "127.0.0.1:9"}}}); err != nil {
		t.Fatal(err)
	}
	if s := a.Status(); len(s.Forwards) != 1 || !s.Forwards[0].Listening {
		t.Fatalf("status: %+v", s.Forwards)
	}
	a.Relay.Close() // the process stops

	b := mk()
	defer b.Relay.Close()
	b.RestoreForwards()
	if st := b.Relay.Stats(); len(st) != 1 || st[0].Listen != port || !st[0].Listening {
		t.Fatalf("after a restart: %+v", st)
	}
	// a state without forwards (the node became a protocol server) stops them
	b.Apply(State{})
	if st := b.Relay.Stats(); len(st) != 0 {
		t.Errorf("forwards left: %+v", st)
	}
}

// A protocol server behind a reverse relay keeps its links, also after a restart.
func TestTunnelLinksSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := func() protocol.Env { return protocol.Env{Host: "127.0.0.1"} }
	mk := func() *Agent {
		a := &Agent{Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), Env: env, Relay: relay.New(nil), Tunnels: relay.NewTunnels("")}
		a.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), env)
		return a
	}
	link := relay.TunnelClient{Name: "Tehran", Addr: "127.0.0.1:9", Fingerprint: "00", Secret: "x", Ports: []int{443}}
	a := mk()
	a.Apply(State{Tunnels: []relay.TunnelClient{link}})
	if s := a.Status(); len(s.TunnelLinks) != 1 || s.TunnelLinks[0].Name != "Tehran" {
		t.Fatalf("status: %+v", s.TunnelLinks)
	}
	a.Tunnels.Close()
	a.Relay.Close()

	b := mk()
	defer b.Relay.Close()
	defer b.Tunnels.Close()
	b.RestoreForwards()
	if s := b.Tunnels.Stats(); len(s) != 1 || s[0].Addr != "127.0.0.1:9" {
		t.Fatalf("after a restart: %+v", s)
	}
}

// A relay runs the check from Iran the panel sends it, reports the round in
// its status, and keeps the check after a restart.
func TestRelayProbeRoundsAndRestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := func() protocol.Env { return protocol.Env{Host: "127.0.0.1"} }
	mk := func() *Agent {
		a := &Agent{Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), Env: env, Relay: relay.New(nil), Prober: relay.NewProber()}
		a.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), env)
		return a
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	cfg := &relay.ProbeConfig{Every: 1800, Round: 3, Targets: []relay.ProbeTarget{{InboundID: 9, Network: "tcp", Addr: l.Addr().String()}}}
	a := mk()
	defer a.Relay.Close()
	if a.Status().Probe != nil {
		t.Fatal("no check before the panel sends one")
	}
	if err := a.Apply(State{Probe: cfg}); err != nil {
		t.Fatal(err)
	}
	a.Prober.RunRound(context.Background())
	p := a.Status().Probe
	if p == nil || p.Round != 3 || len(p.Results) != 1 || p.Results[0].Status != relay.ProbeOK || p.Results[0].InboundID != 9 {
		t.Fatalf("status: %+v", p)
	}

	b := mk() // the relay restarts
	defer b.Relay.Close()
	b.RestoreForwards()
	b.Prober.RunRound(context.Background())
	if p := b.Status().Probe; p == nil || len(p.Results) != 1 || p.Round != 3 {
		t.Fatalf("after a restart: %+v", p)
	}
	b.Apply(State{}) // the panel turned the check off
	if b.Status().Probe != nil {
		t.Fatal("still checking")
	}
}
