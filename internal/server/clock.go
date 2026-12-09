package server

// The clocks of the panel's servers (internal/clockkeeper): each server keeps
// its own where NTP cannot reach, from the Date of HTTPS sites; the panel
// decides how, shows every clock and writes what happens to them in the
// event log.

import (
	"net"
	"time"

	"github.com/pedramrj/dunvex/internal/clockkeeper"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
)

// clockSetting turns clock keeping off on every server ("false"): Dunvex then
// only watches the clocks and shows them.
const clockSetting = "clock_keeper"

func (s *Server) clockOn() bool { return s.St.GetSetting(clockSetting, "true") != "false" }

// ClockConfig is how this server keeps its own clock: as the owner decided,
// and, when it stands in a country with a profile, with that country's own
// sites for when the ones abroad are out of reach.
func (s *Server) ClockConfig() clockkeeper.Config {
	return clockkeeper.Config{Off: !s.clockOn(), Domestic: domesticSites(s.ccOf(0))}
}

// clockConfig is the same for server n: a relay's country as the owner set
// it, else the one its address is in.
func (s *Server) clockConfig(n *store.Node) *clockkeeper.Config {
	cc := n.Country
	if !regions.Valid(cc) {
		host := n.Address
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		cc = s.countryOfHost(host)
	}
	return &clockkeeper.Config{Off: !s.clockOn(), Domestic: domesticSites(cc)}
}

// domesticSites are country cc's own sites (internal/regions), or none for a
// country without a profile.
func domesticSites(cc string) []string {
	if p := regions.Get(cc); p != nil && len(p.Domestic) > 0 {
		return append([]string{}, p.Domestic...)
	}
	return nil
}

// RunClock keeps this server's clock (s.Clock) and writes what happens to it
// in the event log, until stop closes.
func (s *Server) RunClock(stop <-chan struct{}) {
	if s.Clock == nil {
		return
	}
	go s.Clock.Run(stop)
	var prev *clockkeeper.State
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		cur := s.Clock.State()
		if cur.Source == clockkeeper.SourceUnknown && prev == nil {
			continue // its first look is not done yet (or the system cannot say)
		}
		s.noteClock(s.selfName(), prev, &cur)
		prev = &cur
	}
}

// selfName is what the panel calls this server: the owner's name for it, its
// main domain, or its host name.
func (s *Server) selfName() string {
	if l := s.mapServers(); len(l) > 0 && l[0].Name != "" {
		return l[0].Name
	}
	return "Dunvex"
}

// noteClock writes to the event log what changed about a server's clock: a
// correction Dunvex made to it (not on the first report after the panel
// started: those are old news), and the clock going wrong or right again.
func (s *Server) noteClock(name string, prev, cur *clockkeeper.State) {
	if cur == nil {
		return
	}
	if prev != nil && cur.AdjustedAt != 0 && cur.AdjustedAt != prev.AdjustedAt {
		s.St.Log("node", "server %s: Dunvex corrected its clock by %s", name, signedMS(cur.AdjustMS))
	}
	was := ""
	if prev != nil {
		was = prev.Level
	}
	is := cur.Level
	if is == was {
		return
	}
	off, known := cur.Offset()
	switch {
	case is == "":
		s.St.Log("node", "server %s: its clock is right again", name)
	case cur.Problem == clockkeeper.ProblemTLSClock:
		s.St.Log("node", "server %s: its clock is too far off for TLS", name)
	case known && absDur(off) >= clockkeeper.WarnOffset:
		s.St.Log("node", "server %s: its clock is %s off", name, absDur(off).Round(100*time.Millisecond))
	default:
		s.St.Log("node", "server %s: nothing keeps its clock right", name)
	}
}

// signedMS writes a correction of ms milliseconds with its sign ("+1.25s").
func signedMS(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	if d < 0 {
		return "-" + (-d).String()
	}
	return "+" + d.String()
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
