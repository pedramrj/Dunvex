package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// After an update the cores that ran before have to run again. One that has
// nothing to serve any more is not missed.
func TestWorksAsBefore(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	coretest.Put(t, bin, "xray", "26.11.9", "")
	m := NewManager(st, bin, t.TempDir(), func() protocol.Env { return protocol.Env{Host: "203.0.113.7", Listen: "127.0.0.1"} })
	t.Cleanup(func() { m.Xray.Stop() })
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	p := protocol.Get("shadowsocks-2022")
	in := &store.Inbound{Preset: p.ID, Port: 31447, Enabled: true, Params: protocol.Defaults(p, nil, "")}
	if err := st.CreateInbound(in); err != nil {
		t.Fatal(err)
	}
	fine := func() error { return nil }
	m.Apply()
	if err := m.KeepProof(Proof{To: "v1.48.0"}); err != nil {
		t.Fatal(err)
	}
	if m.LastProof("v1.47.0") != nil {
		t.Error("a proof for another version counts")
	}
	was := m.LastProof("v1.48.0")
	if was == nil || len(was.Cores) != 1 || was.Cores[0] != "xray" {
		t.Fatalf("noted: %+v", was)
	}
	if why := m.Works(was, fine); why != "" {
		t.Errorf("everything works, and it says %q", why)
	}
	if why := m.Works(was, func() error { return errors.New("connection refused") }); !strings.Contains(why, "connection refused") {
		t.Errorf("its port is closed: %q", why)
	}
	if why := m.Works(nil, fine); why != "" {
		t.Errorf("nothing was noted before, and it says %q", why)
	}

	// WARP's program goes when Cloudflare does not answer, which is nobody's fault here
	coretest.Put(t, bin, "usque", "4.2.0", coretest.Dies)
	m.Usque.Apply([]byte("{}"))
	for i := 0; i < 50 && m.Usque.Running(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if why := m.Works(&Proof{Cores: []string{"usque", "xray"}}, fine); why != "" {
		t.Errorf("WARP is out of reach: %q", why)
	}
	m.Usque.Stop()

	m.Xray.Stop()
	coretest.Put(t, bin, "xray", "26.12.22", coretest.Dies)
	m.Apply()
	for i := 0; i < 50 && m.Xray.Running(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if why := m.Works(was, fine); !strings.Contains(why, "xray") {
		t.Errorf("Xray dies: %q", why)
	}
	in.Enabled = false
	st.UpdateInbound(in)
	m.Apply()
	if why := m.Works(was, fine); why != "" {
		t.Errorf("Xray has nothing to serve any more: %q", why)
	}
	st.Close()
	if why := m.Works(was, fine); !strings.Contains(why, "database") {
		t.Errorf("the database is gone: %q", why)
	}
}
