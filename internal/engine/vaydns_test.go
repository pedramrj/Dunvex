package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The engine runs one VayDNS behind the shared DNS port, its key in a file.
func TestVaydnsPlan(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.CreateUser(&store.User{Name: "reza", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true, ResetPeriod: "none"})
	in := &store.Inbound{Preset: "vaydns", Port: 53, Enabled: true, Params: protocol.Defaults(protocol.Get("vaydns"), map[string]any{"xdnsDomain": "v.example.com"}, "")}
	st.CreateInbound(in)
	two := &store.Inbound{Preset: "vaydns", Port: 53, Enabled: true, Params: protocol.Defaults(protocol.Get("vaydns"), map[string]any{"xdnsDomain": "w.example.com"}, "")}
	st.CreateInbound(two)
	m := NewManager(st, filepath.Join(dir, "bin"), filepath.Join(dir, "run"), func() protocol.Env { return protocol.Env{Host: "203.0.113.5"} })
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	if b.vayIn != in.ID || !strings.Contains(b.errs[two.ID], "only one VayDNS") {
		t.Fatalf("one per server: %d %q", b.vayIn, b.errs[two.ID])
	}
	args := string(b.vay)
	key := filepath.Join(dir, "run", "vaydns.key")
	if !strings.Contains(args, "-privkey-file\n"+key) || !strings.Contains(args, "-domain\nv.example.com") || strings.Contains(args, in.Str("privateKey")) {
		t.Errorf("args: %q", args)
	}
	if got, _ := os.ReadFile(key); strings.TrimSpace(string(got)) != in.Str("privateKey") {
		t.Errorf("key file: %q", got)
	}
	if b.dns[53] == nil || b.dns[53].zones["v.example.com"] == "" {
		t.Errorf("not behind the shared DNS port: %+v", b.dns)
	}
}
