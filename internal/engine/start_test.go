package engine

import (
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/edge"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// withLines is a server with these lines, a user on them, and stand-ins for
// its cores.
func withLines(t *testing.T, lines map[string]int, cores map[string]string) (*Manager, map[string]*store.Inbound) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bin := filepath.Join(dir, "bin")
	for name, fault := range cores {
		coretest.Put(t, bin, name, "1.0.0", fault)
	}
	env := protocol.Env{Host: "203.0.113.10", Listen: "127.0.0.1", CertFile: filepath.Join(dir, "c.pem"), KeyFile: filepath.Join(dir, "k.pem")}
	m := NewManager(st, bin, filepath.Join(dir, "run"), func() protocol.Env { return env })
	t.Cleanup(func() { m.Xray.Stop(); m.SingBox.Stop(); m.MTG.Stop(); m.stopSSH() })
	st.CreateUser(&store.User{Name: "alice", UUID: util.UUID(), Password: "pw-alice", SubToken: util.RandomString(20), Enabled: true})
	in := map[string]*store.Inbound{}
	for preset, port := range lines {
		p := protocol.Get(preset)
		in[preset] = &store.Inbound{Preset: p.ID, Port: port, Enabled: true, Params: protocol.Defaults(p, nil, "")}
		if err := st.CreateInbound(in[preset]); err != nil {
			t.Fatal(err)
		}
	}
	return m, in
}

// While Dunvex starts, people are away: as long as the slowest core needs, not
// as long as all of them one after another. What Dunvex serves itself waits
// for none of them.
func TestAStartWaitsForNobody(t *testing.T) {
	m, _ := withLines(t, map[string]int{"shadowsocks-2022": 31544, "anytls": 31545, "mtproto": 31546, "ssh": 31547},
		map[string]string{"xray": "", "sing-box": "", "mtg": ""})
	var routed time.Time
	m.OnRoutes = func(map[string]edge.Target) { routed = time.Now() }
	ssh := make(chan time.Time, 1)
	go func() {
		for {
			if c, err := net.DialTimeout("tcp", "127.0.0.1:31547", time.Second); err == nil {
				c.Close()
				ssh <- time.Now()
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	first, last := m.Xray.StartedAt(), m.Xray.StartedAt()
	for _, c := range []*Core{m.SingBox, m.MTG} {
		if at := c.StartedAt(); at.Before(first) {
			first = at
		} else if at.After(last) {
			last = at
		}
	}
	if first.IsZero() || last.Sub(first) > 2*time.Second {
		t.Errorf("the last core started %v after the first", last.Sub(first))
	}
	if late := routed.Sub(last); routed.IsZero() || late > time.Second {
		t.Errorf("the routes were set %v after the cores", late)
	}
	if late := (<-ssh).Sub(last); late > time.Second {
		t.Errorf("SSH opened %v after the cores", late)
	}

	// what did not change is not waited for either
	at := time.Now()
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(at); took > time.Second {
		t.Errorf("a change that touches no core took %v", took)
	}
}

// A core that finds its port taken is started again without that line, and
// says which port it is. The others go on.
func TestABusyPortStopsOneLine(t *testing.T) {
	m, in := withLines(t, map[string]int{"shadowsocks-2022": 443, "anytls": 31645}, map[string]string{"xray": coretest.NoPort, "sing-box": ""})
	m.Apply()
	ierrs, _ := m.Errors()
	if e := ierrs[in["shadowsocks-2022"].ID]; !strings.Contains(e, "port 443 is used by another program") {
		t.Errorf("the line says %q", e)
	}
	if e := ierrs[in["anytls"].ID]; e != "" || !m.SingBox.Running() {
		t.Errorf("the other line: %q, its core runs: %v", e, m.SingBox.Running())
	}
	said := ""
	for _, e := range m.Store.Events(20) {
		said += e.Message + "\n"
	}
	if strings.Count(said, "xray: port 443 is busy, that protocol was paused") != 1 {
		t.Errorf("the events:\n%s", said)
	}
}

// A small server does not bear everything at once: so many start together, in
// their order.
func TestAtOnce(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	var order []int
	var jobs []func()
	for i := range 9 {
		jobs = append(jobs, func() {
			mu.Lock()
			order = append(order, i)
			running++
			most = max(most, running)
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
		})
	}
	atOnce(3, jobs)
	if most != 3 || len(order) != 9 || slices.Max(order[:3]) > 3 {
		t.Errorf("%d at the same time, in the order %v", most, order)
	}
	if n := seats(); n < 2 || n > 4 {
		t.Errorf("%d seats", n)
	}
}

// The core that people use most is not the one that waits for a seat.
func TestTheMostUsedCoreStartsFirst(t *testing.T) {
	m, in := withLines(t, map[string]int{"shadowsocks-2022": 31744, "anytls": 31745, "mtproto": 31746}, map[string]string{"xray": "", "sing-box": "", "mtg": ""})
	if err := m.Store.AddTraffic(time.Now(), nil, map[int64]store.Traffic{in["anytls"].ID: {Up: 5, Down: 900}, in["mtproto"].ID: {Up: 1, Down: 70}, in["shadowsocks-2022"].ID: {Down: 7}}); err != nil {
		t.Fatal(err)
	}
	b, err := m.build()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, j := range m.coreJobs(b) {
		if j.cfg != nil {
			order = append(order, j.core.Name)
		}
	}
	if got := strings.Join(order, " "); got != "sing-box mtg xray" {
		t.Errorf("they start in the order %s", got)
	}
}
