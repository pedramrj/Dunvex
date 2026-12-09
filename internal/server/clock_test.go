package server

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

// Each server keeps its clock as the panel's switch says, with the own sites
// of the country it stands in (a relay's as the owner set it), and a change
// of either reaches it with the next state.
func TestClockConfig(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: t.TempDir(), Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}

	relay := &store.Node{Name: "tehran", Role: store.RoleRelay, Address: "198.51.100.7", Country: "IR"}
	abroad := &store.Node{Name: "frankfurt", Address: "203.0.113.20:62050"}
	ir := regions.Get("IR")
	if ir == nil || len(ir.Domestic) == 0 {
		t.Fatal("no Iranian sites in the country profiles")
	}

	c := srv.clockConfig(relay)
	if c.Off || !slices.Equal(c.Domestic, ir.Domestic) || len(c.Foreign) != 0 {
		t.Errorf("a relay in Iran: %+v", c)
	}
	c.Domestic[0] = "changed" // a copy: the profile stays as it is
	if regions.Get("IR").Domestic[0] == "changed" {
		t.Error("the config shares the profile's list")
	}
	if c := srv.clockConfig(abroad); c.Off || len(c.Domestic) != 0 {
		t.Errorf("a server where no profile is: %+v", c)
	}

	before := stateHash(srv.desired(relay))
	st.SetSetting(clockSetting, "false")
	if c := srv.clockConfig(relay); !c.Off {
		t.Errorf("turned off in Settings: %+v", c)
	}
	if !srv.ClockConfig().Off {
		t.Error("the panel's own keeper is still on")
	}
	if stateHash(srv.desired(relay)) == before {
		t.Error("turning clock keeping off does not reach the servers")
	}
}

// The event log says when a clock is corrected, goes wrong or comes right
// again, once each, in words the panel translates.
func TestNoteClock(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := &Server{Home: t.TempDir(), Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}

	ntp := &clockkeeper.State{Source: clockkeeper.SourceNTP, Known: true}
	unkept := &clockkeeper.State{Source: clockkeeper.SourceUnsynced, Level: "warn"}
	kept := &clockkeeper.State{Source: clockkeeper.SourceHTTPS, Known: true, AdjustedAt: 1_700_000_000_000, AdjustMS: 3012, Stepped: true, Adjusts: 1}
	off := &clockkeeper.State{Source: clockkeeper.SourceUnsynced, Known: true, OffsetMS: 45_230, Problem: clockkeeper.ProblemPermission, Level: "bad"}
	tls := &clockkeeper.State{Source: clockkeeper.SourceUnsynced, Problem: clockkeeper.ProblemTLSClock, Level: "bad"}

	steps := []struct {
		prev, cur *clockkeeper.State
		want      []string
	}{
		{nil, ntp, nil},
		{nil, unkept, []string{"server s1: nothing keeps its clock right"}}, // the first report after a restart: a problem is still news
		{unkept, unkept, nil},
		{unkept, kept, []string{"server s1: Dunvex corrected its clock by +3.012s", "server s1: its clock is right again"}},
		{nil, kept, nil}, // an old correction, seen again after a restart
		{kept, off, []string{"server s1: its clock is 45.2s off"}},
		{off, tls, nil}, // still bad
		{ntp, tls, []string{"server s1: its clock is too far off for TLS"}},
		{tls, ntp, []string{"server s1: its clock is right again"}},
	}
	rules := clockEventRules(t)
	seen := 0
	for i, s := range steps {
		srv.noteClock("s1", s.prev, s.cur)
		evs := st.Events(50)
		var got []string
		for j := len(evs) - seen - 1; j >= 0; j-- {
			got = append(got, evs[j].Message)
			if evs[j].Kind != "node" {
				t.Errorf("step %d: kind %q", i, evs[j].Kind)
			}
		}
		seen = len(evs)
		if !slices.Equal(got, s.want) {
			t.Errorf("step %d: logged %q, want %q", i, got, s.want)
		}
		for _, m := range got {
			if !slices.ContainsFunc(rules, func(r *regexp.Regexp) bool { return r.MatchString(m) }) {
				t.Errorf("no rule in web/src/lib/events.ts translates %q", m)
			}
		}
	}
}

// clockEventRules are the panel's rules for the clock events (events.ts).
func clockEventRules(t *testing.T) []*regexp.Regexp {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "events.ts"))
	if err != nil {
		t.Fatal(err)
	}
	var out []*regexp.Regexp
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.Contains(line, `"evClock`) {
			continue
		}
		m := regexp.MustCompile(`\[/(\^.*\$)/,`).FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("cannot read the rule %q", line)
		}
		out = append(out, regexp.MustCompile(m[1]))
	}
	if len(out) != 5 {
		t.Fatalf("%d clock rules in events.ts, want 5", len(out))
	}
	return out
}
