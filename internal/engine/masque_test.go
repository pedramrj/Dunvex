package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// MASQUE waits for an Xray that has it (26.9.30 or newer); a version not
// known yet, or an Xray not installed yet, holds nothing back.
func TestMasqueProblem(t *testing.T) {
	m := &Manager{Xray: &Core{Name: "xray", BinDir: t.TempDir()}}
	if p := m.MasqueProblem(); p != "" {
		t.Errorf("Xray not installed: %q", p)
	}
	if err := os.WriteFile(m.Xray.Bin(), []byte("not run: the version below is cached"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ version, want string }{
		{"26.3.27", "Xray 26.9.30 or newer, and this server runs Xray 26.3.27"},
		{"v26.9.29", "26.9.30 or newer"},
		{"25.12.31", "26.9.30 or newer"},
		{"26.9.30", ""},
		{"26.10.21", ""},
		{"26.11.9", ""},
		{"27.1.2", ""},
	} {
		m.Xray.version = c.version
		p := m.MasqueProblem()
		if c.want == "" && p != "" || c.want != "" && !strings.Contains(p, c.want) {
			t.Errorf("Xray %s: %q, want %q", c.version, p, c.want)
		}
	}
}

// On an Xray without MASQUE the inbound waits with the reason and the other
// protocols start without it (Xray would refuse the whole config otherwise).
func TestMasqueBuild(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := protocol.Env{Host: "203.0.113.10", Listen: "127.0.0.1", CertFile: filepath.Join(dir, "c.pem"), KeyFile: filepath.Join(dir, "k.pem")}
	m := NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return env })
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	add := func(preset string, port int) *store.Inbound {
		p := protocol.Get(preset)
		in := &store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		if err := st.CreateInbound(in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	mq := add("masque", 31443)
	ss := add("shadowsocks-2022", 31444)

	inbounds := func(b built) map[string]map[string]any {
		var cfg struct{ Inbounds []map[string]any }
		if err := json.Unmarshal(b.xray, &cfg); err != nil {
			t.Fatalf("%v: %s", err, b.xray)
		}
		out := map[string]map[string]any{}
		for _, ib := range cfg.Inbounds {
			tag, _ := ib["tag"].(string)
			out[tag] = ib
		}
		return out
	}

	// Xray not installed yet: its install applies this config
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	got := inbounds(b)[mq.Tag()]
	if b.errs[mq.ID] != "" || got == nil || got["protocol"] != "masque" {
		t.Fatalf("errors %v, inbound %v", b.errs, got)
	}
	cl, _ := got["settings"].(map[string]any)["clients"].([]any)
	if len(cl) != 1 || cl[0].(map[string]any)["email"] != protocol.XrayEmail("alice", mq.ID) || cl[0].(map[string]any)["pass"] != "pw-alice" {
		t.Fatalf("clients %v", cl)
	}

	if err := os.MkdirAll(filepath.Dir(m.Xray.Bin()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.Xray.Bin(), []byte("not run: the version below is cached"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.Xray.version = "26.3.27"
	b, _ = m.build()
	all := inbounds(b)
	if !strings.Contains(b.errs[mq.ID], "26.9.30 or newer") || all[mq.Tag()] != nil {
		t.Fatalf("an old Xray: errors %v, inbound %v", b.errs, all[mq.Tag()])
	}
	if b.errs[ss.ID] != "" || all[ss.Tag()] == nil {
		t.Fatalf("the other protocols stopped with MASQUE: %v", b.errs)
	}

	m.Xray.version = "26.10.21"
	b, _ = m.build()
	if b.errs[mq.ID] != "" || inbounds(b)[mq.Tag()] == nil {
		t.Fatalf("a new Xray: %v", b.errs)
	}
}

// pbFields reads a protobuf message's string and bytes fields by number.
func pbFields(t *testing.T, b []byte) map[protowire.Number][]byte {
	t.Helper()
	out := map[protowire.Number][]byte{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 || typ != protowire.BytesType {
			t.Fatalf("field %d of type %d", num, typ)
		}
		v, m := protowire.ConsumeBytes(b[n:])
		if m < 0 {
			t.Fatal("bad bytes")
		}
		out[num] = v
		b = b[n+m:]
	}
	return out
}

// MASQUE users change live: a removal closes the user's tunnels, an addition
// carries the password the tunnels sign in with.
func TestMasqueUserDiff(t *testing.T) {
	p := protocol.Get("masque")
	env := protocol.Env{Host: "203.0.113.10", CertFile: "c.pem", KeyFile: "k.pem"}
	in := &store.Inbound{ID: 7, Preset: p.ID, Port: 9443, Enabled: true, Params: protocol.Defaults(p, nil, "")}
	cfg := func(in *store.Inbound, users ...*store.User) []byte {
		ib, err := protocol.XrayInbound(p, in, users, env)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"log": map[string]any{"loglevel": "warning"}, "inbounds": []any{ib}})
		return b
	}
	alice := &store.User{Name: "alice", Password: "pw-alice"}
	bob := &store.User{Name: "bob", Password: "pw-bob"}

	ops, gone, ok := xrayUserDiff(cfg(in, alice), cfg(in, alice, bob))
	if !ok || len(ops) != 1 || ops[0].add == nil || ops[0].tag != "in-7" || len(gone) != 0 {
		t.Fatalf("add: ok=%v ops=%+v gone=%v", ok, ops, gone)
	}
	user := pbFields(t, ops[0].add)
	acct := pbFields(t, user[3])
	if string(user[2]) != "bob@7" || string(acct[1]) != "xray.proxy.masque.Account" || string(pbFields(t, acct[2])[1]) != "pw-bob" {
		t.Fatalf("encoded user: email %q, type %q", user[2], acct[1])
	}

	ops, gone, ok = xrayUserDiff(cfg(in, alice, bob), cfg(in, alice))
	if !ok || len(ops) != 1 || ops[0].remove != "bob@7" || len(gone) != 1 || gone[0] != "bob@7" {
		t.Fatalf("remove: ok=%v ops=%+v gone=%v", ok, ops, gone)
	}
	// a new password: out with the old sign-in, in with the new
	ops, _, ok = xrayUserDiff(cfg(in, alice, bob), cfg(in, alice, &store.User{Name: "bob", Password: "pw-bob-2"}))
	if !ok || len(ops) != 2 {
		t.Fatalf("change: ok=%v ops=%+v", ok, ops)
	}
	// another path is no user change: Xray restarts
	moved := &store.Inbound{ID: 7, Preset: p.ID, Port: 9443, Enabled: true, Params: protocol.Defaults(p, nil, "")}
	if _, _, ok = xrayUserDiff(cfg(in, alice), cfg(moved, alice)); ok {
		t.Fatal("a new path changed live")
	}
}
