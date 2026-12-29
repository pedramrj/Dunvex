package node

import (
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// A relay takes its network watch and emergency configs from the panel,
// reports them, and keeps them after a restart: held in a shutdown, the
// emergency HTTPS port listens again before the panel calls. A target keeps
// the emergency inbounds it serves. Without the config, all of it stops.
func TestRelayNetWatchAndRestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	defer engine.SetEmergencyInbounds(nil)
	env := func() protocol.Env { return protocol.Env{Host: "127.0.0.1"} }
	var issued []string
	mk := func() *Agent {
		rl := relay.New(nil)
		a := &Agent{Version: "test", St: st, Sys: sysinfo.NewOfflineSampler(), Env: env, Relay: rl, Net: relay.NewNetWatch(rl.SetNetState),
			CertDir: filepath.Join(dir, "certs"),
			Obtain: func(_, domain, _ string, _ []byte) (string, string, bool, error) {
				issued = append(issued, domain)
				return "", "", false, errTestNoCert
			}}
		a.Mgr = engine.NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), env)
		return a
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	listening := func() bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	cfg := &relay.NetConfig{Mode: "shutdown", Emergency: &relay.EmergencyConfig{Domain: "relay.example.ir", HTTPSPort: port, WSPort: 31002}}
	emerg := []engine.EmergencyInbound{{Relay: 7, WSPort: 31002, WSPath: "/ws/x"}}

	a := mk()
	if a.Status().Net != nil {
		t.Fatal("a network report before the panel sent a watch")
	}
	if err := a.Apply(State{Net: cfg, Emergency: emerg}); err != nil {
		t.Fatal(err)
	}
	n := a.Status().Net
	if n == nil || n.State != "shutdown" || n.Mode != "shutdown" || n.Emergency == nil || !n.Emergency.Awake || !listening() {
		t.Fatalf("status: %+v", n)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.Status().Net.Emergency.CertError == "" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if e := a.Status().Net.Emergency; e.CertError == "" || len(issued) == 0 || issued[0] != "relay.example.ir" {
		t.Errorf("certificate: %q after %v", e.CertError, issued)
	}
	a.Relay.Close() // the process stops
	engine.SetEmergencyInbounds(nil)
	if listening() {
		t.Fatal("still listening after the relay stopped")
	}

	b := mk()
	defer b.Relay.Close()
	b.RestoreForwards()
	if !listening() || b.Status().Net == nil || b.Status().Net.State != "shutdown" {
		t.Fatalf("after a restart: listening %v, %+v", listening(), b.Status().Net)
	}
	if engine.SetEmergencyInbounds(emerg) {
		t.Error("the target's emergency inbounds were not restored")
	}
	b.Apply(State{}) // no longer a bridge relay
	if listening() || b.Status().Net != nil {
		t.Errorf("after the config went: listening %v, %+v", listening(), b.Status().Net)
	}
}

type testErr string

func (e testErr) Error() string { return string(e) }

const errTestNoCert = testErr("port 80 is not reachable")
