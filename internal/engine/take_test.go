package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The cores of a release come in one by one while the server runs: the ones
// that change are started once, the others are not touched, and one that does
// not run here gives way to the one before it.
func TestTakeCores(t *testing.T) {
	was := coremgr.Running
	coremgr.Running = "v1.48.0"
	t.Cleanup(func() { coremgr.Running = was })
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	env := protocol.Env{Host: "203.0.113.10", Listen: "127.0.0.1", CertFile: filepath.Join(dir, "c.pem"), KeyFile: filepath.Join(dir, "k.pem")}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	for preset, port := range map[string]int{"shadowsocks-2022": 31444, "anytls": 31445} {
		p := protocol.Get(preset)
		if err := st.CreateInbound(&store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
			t.Fatal(err)
		}
	}
	coretest.Put(t, bin, "xray", "26.9.30", "")
	coretest.Put(t, bin, "sing-box", "1.14.1", "")
	t.Cleanup(func() { m.Xray.Stop(); m.SingBox.Stop() })
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	if !m.Xray.Running() || !m.SingBox.Running() {
		t.Fatalf("before: %+v %+v", m.Xray.Status(), m.SingBox.Status())
	}
	if took, back := m.TakeCores(); len(took)+len(back) != 0 {
		t.Errorf("nothing was ready: %v %v", took, back)
	}
	xray, singbox := m.Xray.StartedAt(), m.SingBox.StartedAt()

	coretest.Lay(t, bin, coremgr.Running, "xray", "26.11.9", "")
	took, back := m.TakeCores()
	if len(took) != 1 || took[0] != "xray 26.11.9" || len(back) != 0 {
		t.Fatalf("took %v, back %v", took, back)
	}
	if !m.Xray.Running() || m.Xray.StartedAt().Equal(xray) || m.Xray.Version() != "26.11.9" {
		t.Errorf("the new core: %+v", m.Xray.Status())
	}
	if !m.SingBox.Running() || !m.SingBox.StartedAt().Equal(singbox) {
		t.Error("the core that did not change was started again")
	}

	coretest.Lay(t, bin, coremgr.Running, "sing-box", "1.14.4", coretest.Dies)
	took, back = m.TakeCores()
	if len(took) != 0 || back["sing-box"] == nil || !strings.Contains(back["sing-box"].Error(), "invalid memory address") {
		t.Errorf("a core that dies here: took %v, back %v", took, back)
	}
	if !m.SingBox.Running() || m.SingBox.Version() != "1.14.1" {
		t.Errorf("the one before it: %+v", m.SingBox.Status())
	}
	if _, err := os.Stat(filepath.Join(bin, "refused", "cores.json")); err != nil {
		t.Errorf("the next night would try it again: %v", err)
	}
	if m.Xray.Version() != "26.11.9" {
		t.Error("the other core went back too")
	}
}
