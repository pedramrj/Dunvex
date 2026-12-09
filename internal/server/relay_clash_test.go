package server

import (
	"sort"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// A target protocol whose port on the relay is one the relay holds itself (its
// agent, its reverse tunnel port, a Bridge carrier) is neither forwarded nor
// handed out through that relay, and the Servers page lists it. A port shift
// that moves it off clears the clash.
func TestRelayPortClash(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "198.51.100.1") // the target's address, without detecting one
	srv := &Server{St: st, Sys: sysinfo.NewOfflineSampler()}

	add := func(preset string, port int) *store.Inbound {
		p := protocol.Get(preset)
		in := &store.Inbound{Preset: preset, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	reality := add("vless-reality-universal", 443)
	grpc := add("vless-grpc-tls", 2096)  // the relay's agent port
	trojan := add("trojan-ws-tls", 8443) // the fake-TCP carrier
	tt := add("trusttunnel", 3478)       // TCP+UDP: its UDP side lands on the UDP carrier
	add("vless-ws-tls", 2087)            // fits

	relayNode := &store.Node{Name: "Tehran", Address: "203.0.113.9", AgentPort: 2096, Enabled: true, Role: store.RoleRelay}
	if msg := setRelayMode(relayNode, store.RelayBridge, 0); msg != "" {
		t.Fatal(msg)
	}
	if err := st.CreateNode(relayNode); err != nil {
		t.Fatal(err)
	}
	inbounds, _ := st.Inbounds()

	ports := func() []int {
		var out []int
		for _, f := range srv.relayForwards(relayNode) {
			out = append(out, f.Listen)
		}
		sort.Ints(out)
		return out
	}
	if got := ports(); !equalInts(got, []int{443, 2087}) {
		t.Fatalf("forwards %v, want 443 and 2087 only", got)
	}

	want := map[int]string{2096: "agent", 3478: "bridge-udp", 8443: "bridge-faketcp"}
	got := relayConflicts(relayNode, inbounds)
	if len(got) != len(want) {
		t.Fatalf("conflicts %+v", got)
	}
	for _, c := range got {
		if want[c.Port] != c.With || c.Name == "" {
			t.Fatalf("conflict %+v, want %q on %d", c, want[c.Port], c.Port)
		}
	}

	nodes := map[int64]*store.Node{relayNode.ID: relayNode}
	via := func(in *store.Inbound) bool { return len(relaysFor(in, protocol.Get(in.Preset), nodes)) > 0 }
	if !via(reality) || via(grpc) || via(trojan) || via(tt) {
		t.Fatalf("through the relay: reality %v grpc %v trojan %v trusttunnel %v", via(reality), via(grpc), via(trojan), via(tt))
	}

	// a shift of +1 moves every protocol off the relay's own ports
	relayNode.RelayShift = 1
	if c := relayConflicts(relayNode, inbounds); len(c) != 0 {
		t.Fatalf("conflicts after a shift: %+v", c)
	}
	if got := ports(); len(got) != 5 {
		t.Fatalf("forwards after a shift: %v", got)
	}

	// a reverse relay's tunnel port is its own too
	rev := &store.Node{Name: "Shiraz", Address: "203.0.113.10", AgentPort: 62050, Enabled: true, Role: store.RoleRelay}
	if msg := setRelayMode(rev, store.RelayReverse, 2087); msg != "" {
		t.Fatal(msg)
	}
	if c := relayConflicts(rev, inbounds); len(c) != 1 || c[0].Port != 2087 || c[0].With != "tunnel" {
		t.Fatalf("reverse relay conflicts: %+v", c)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
