package server

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
)

// Two signals for users in the countries the panel serves (docs/COUNTRIES.md,
// and docs/IRAN-2026.md for Iran):
//
// "Seen from [country]": every relay tries each config of the servers abroad
// from its own network on a schedule (a TCP connection, and the TLS handshake
// with the config's name for TLS and Reality) and reports what got through;
// its results are seen from the country it stands in (relayRegion). The relay
// gets addresses, ports and names only, never a user's keys. The panel keeps
// the last result per relay and config, and logs a "health" event when a
// config that got through is blocked (and when it is back). OONI's public
// measurements of the configs' names are a second view, when the owner turns
// them on (ooni.go).
//
// IP wear: the traffic each server's address has carried since the address
// last changed, in all and for users in each country, against the ~50 GB /
// ~4 days after which an address carrying Reality was reported blocked in
// Iran (net4people/bbs#628), the one country such a figure was reported for.

const (
	iranEverySetting = "iran_probe_minutes" // minutes between rounds; 0 = off
	iranEveryDefault = "30"
	iranRoundSetting = "iran_probe_round" // raised to ask the relays for a round now
	wearGBSetting    = "ip_wear_gb"       // the threshold's traffic
	wearDaysSetting  = "ip_wear_days"     // and its time
	wearGBDefault    = 50
	wearDaysDefault  = 4
	wearMinBytes     = 1 << 30 // an address that carried less wears by time alone no faster
)

// iranEveryChoices are the schedules the panel offers.
var iranEveryChoices = map[int]bool{0: true, 10: true, 30: true, 60: true, 180: true, 360: true}

func (s *Server) iranEvery() int {
	n, err := strconv.Atoi(s.St.GetSetting(iranEverySetting, iranEveryDefault))
	if err != nil || !iranEveryChoices[n] {
		return 30
	}
	return n
}

func (s *Server) settingInt(key string, def, lo, hi int) int {
	n, err := strconv.Atoi(s.St.GetSetting(key, ""))
	if err != nil || n < lo || n > hi {
		return def
	}
	return n
}

func (s *Server) wearGB() int   { return s.settingInt(wearGBSetting, wearGBDefault, 1, 100000) }
func (s *Server) wearDays() int { return s.settingInt(wearDaysSetting, wearDaysDefault, 1, 3650) }

// ---------------------------------------------------------------- what the relays try

// probeItem is one config a relay tries, with how the panel names it.
type probeItem struct {
	relay.ProbeTarget
	Name   string
	Via    string
	Preset string
	Server int64 // the node the inbound runs on (0 = this server)
}

func probeKey(inbound int64, addr, sni string) string {
	return strconv.FormatInt(inbound, 10) + "|" + addr + "|" + sni
}

// iranTargets are the configs of the servers abroad as the users' apps dial
// them: each protocol on this server and on every node, and their copies
// through the CDN and the servers' other names. Copies through relays are
// left out (that is the relay itself), and so are the DNS and ping tunnels
// and UDP-only protocols (the relay tries TCP).
func (s *Server) iranTargets() []probeItem {
	hu := engine.HealthUser(s.St) // every config, as the check's own user gets it
	if hu == nil {
		return nil
	}
	nodes := s.nodeMap()
	seen := map[string]bool{}
	var out []probeItem
	for _, it := range s.items(hu) {
		if it.via == "relay" || strings.HasPrefix(it.via, entryVia) {
			continue
		}
		if it.in.NodeID != 0 {
			if n := nodes[it.in.NodeID]; n == nil || n.IsRelay() {
				continue
			}
		}
		sp, ok := protocol.ProbeFor(it.p, it.in, it.env)
		if !ok || !strings.Contains(sp.Network, "tcp") {
			continue
		}
		t := relay.ProbeTarget{InboundID: it.in.ID, Network: sp.Network, Addr: net.JoinHostPort(sp.Host, strconv.Itoa(sp.Port)), SNI: sp.SNI}
		k := probeKey(t.InboundID, t.Addr, t.SNI)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, probeItem{ProbeTarget: t, Name: it.name, Via: it.via, Preset: it.p.ID, Server: it.in.NodeID})
	}
	return out
}

// iranProbe is what a relay is asked to try (nil = the check is off).
func (s *Server) iranProbe() *relay.ProbeConfig {
	every := s.iranEvery()
	if every == 0 {
		return nil
	}
	items := s.iranTargets()
	if len(items) == 0 {
		return nil
	}
	round, _ := strconv.ParseInt(s.St.GetSetting(iranRoundSetting, "0"), 10, 64)
	cfg := &relay.ProbeConfig{Every: every * 60, Round: round}
	for _, it := range items {
		cfg.Targets = append(cfg.Targets, it.ProbeTarget)
	}
	return cfg
}

// ---------------------------------------------------------------- what they found

type probeClass int

const (
	classSkip probeClass = iota
	classOK
	classBlocked
	classDown // refused, or another error: the server, not the filter
)

func classOf(status string) probeClass {
	switch {
	case status == relay.ProbeOK:
		return classOK
	case relay.Blocked(status):
		return classBlocked
	case status == relay.ProbeSkip:
		return classSkip
	}
	return classDown
}

// probeWhy says in a few words what a blocked result means.
func probeWhy(stage string) string {
	switch stage {
	case relay.StageTCP:
		return "no connection: the address or port is blocked"
	case relay.StageTLS:
		return "the TLS handshake is stopped: the name (SNI) is filtered"
	case relay.StageAfter:
		return "reset right after the TLS handshake"
	}
	return "blocked"
}

// cutOff reports whether a relay reached none of the configs, not even their
// TCP port: its own way out is cut (whitelist mode), which says nothing about
// the users' networks.
func cutOff(rows []store.ProbeRow) bool {
	tested := 0
	for _, r := range rows {
		switch classOf(r.Status) {
		case classSkip:
			continue
		case classBlocked:
			if r.Stage != relay.StageTCP {
				return false
			}
		default:
			return false
		}
		tested++
	}
	return tested >= 2
}

// ingestProbe keeps a relay's latest round and logs what changed.
func (s *Server) ingestProbe(n *store.Node, rep *relay.ProbeReport) {
	if rep == nil || rep.At == 0 {
		return
	}
	old, err := s.St.ProbesOf(n.ID)
	if err != nil {
		return
	}
	before := map[string]store.ProbeRow{}
	for _, r := range old {
		if r.CheckedAt == rep.At {
			return // this round is kept already
		}
		before[probeKey(r.InboundID, r.Addr, r.SNI)] = r
	}
	known := map[string]probeItem{}
	for _, it := range s.iranTargets() {
		known[probeKey(it.InboundID, it.Addr, it.SNI)] = it
	}
	var rows []store.ProbeRow
	var broke, back []string
	for _, r := range rep.Results {
		k := probeKey(r.InboundID, r.Addr, r.SNI)
		it, ok := known[k]
		if !ok {
			continue // the config changed or went away since the round
		}
		row := store.ProbeRow{RelayID: n.ID, InboundID: r.InboundID, Addr: r.Addr, SNI: r.SNI, Name: it.Name, Via: it.Via,
			Status: r.Status, Stage: r.Stage, ConnectMS: r.ConnectMS, TLSMS: r.TLSMS, Error: r.Error, CheckedAt: rep.At, Since: rep.At}
		prev, had := before[k]
		if had && classOf(prev.Status) == classOf(r.Status) {
			row.Since = prev.Since
		}
		if r.Status == relay.ProbeOK {
			row.LastOK = rep.At
		} else if had {
			row.LastOK = prev.LastOK
		}
		if had {
			switch {
			case classOf(prev.Status) == classOK && classOf(r.Status) == classBlocked:
				broke = append(broke, it.Name+" ("+probeWhy(r.Stage)+")")
			case classOf(prev.Status) == classBlocked && classOf(r.Status) == classOK:
				back = append(back, it.Name)
			}
		}
		rows = append(rows, row)
	}
	if err := s.St.SaveProbes(n.ID, rows); err != nil {
		return
	}
	wasCut, cut := cutOff(old), cutOff(rows)
	where := s.relayRegion(n).Name
	switch {
	case cut && !wasCut:
		s.St.Log("health", "seen from %s: relay %s reaches none of the %d configs abroad, not even their port: its own way out is cut (whitelist mode?), so its results say nothing about the users' networks", where, n.Name, len(rows))
		return
	case cut:
		return
	case wasCut:
		s.St.Log("health", "seen from %s: relay %s reaches the configs abroad again", where, n.Name)
		back = nil // they were never blocked for the users
	}
	if len(broke) > 0 {
		blocked := 0
		for _, r := range rows {
			if classOf(r.Status) == classBlocked {
				blocked++
			}
		}
		s.St.Log("health", "seen from %s (relay %s): %d of %d configs are blocked now: %s", where, n.Name, blocked, len(rows), joinFew(broke, 5))
	}
	if len(back) > 0 {
		s.St.Log("health", "seen from %s (relay %s): reachable again: %s", where, n.Name, joinFew(back, 8))
	}
}

// ---------------------------------------------------------------- IP wear

// onlyIP is addr when it is an IP address, else "". A name is no address to
// wear: it stands for one when the IP lookup fails for a moment, and taking
// it would start the count again each time.
func onlyIP(addr string) string {
	if ip := net.ParseIP(strings.Trim(strings.TrimSpace(addr), "[]")); ip != nil {
		return ip.String()
	}
	return ""
}

// localAddress is the IP users reach this server at ("" when unknown).
func (s *Server) localAddress() string { return onlyIP(s.relayTargetHost(0, nil)) }

// nodeAddress is the IP users reach node n at: the one set for it, else the
// one the node reports for itself ("" while neither is known).
func (s *Server) nodeAddress(n *store.Node) string {
	if ip := onlyIP(n.Address); ip != "" {
		return ip
	}
	if l := s.hub().snapshot(n.ID); l.Status != nil {
		return onlyIP(l.Status.PublicIP)
	}
	return ""
}

// wearTick notes each server's address (a new one starts its count again) and
// tells the owner once when an address goes past the threshold. It runs with
// every round of the nodes.
func (s *Server) wearTick() {
	now := time.Now()
	names := map[int64]string{0: s.wearServerName(nil)}
	s.seeAddress(0, s.localAddress(), names[0], now)
	nodes, _ := s.St.Nodes()
	for _, n := range nodes {
		if n.IsRelay() || !n.Enabled {
			continue
		}
		names[n.ID] = n.Name
		s.seeAddress(n.ID, s.nodeAddress(n), n.Name, now)
	}
	wears, err := s.St.Wears()
	if err != nil {
		return
	}
	gb, days := s.wearGB(), s.wearDays()
	for id, w := range wears {
		name, ok := names[id]
		if !ok || w.Alerted {
			continue
		}
		if v := wearOf(w, gb, days, now); v.Level == "past" {
			s.St.Log("health", "IP wear: %s's address %s has carried %s in %s, past the %d GB / %d days after which Iran was reported to block an address carrying Reality (net4people #628): move its users to a new address or a copy at another name (Domains)",
				name, w.IP, wearGBText(w.Bytes), wearDaysText(v.Days), gb, days)
			s.St.SetWearAlerted(id)
		}
	}
}

func (s *Server) wearServerName(n *store.Node) string {
	if n != nil {
		return n.Name
	}
	if name := s.serverName(); name != "" {
		return name
	}
	return "this server"
}

func (s *Server) seeAddress(id int64, ip, name string, now time.Time) {
	old, err := s.St.SeeAddress(id, ip, now)
	if err != nil || old == nil {
		return
	}
	s.St.Log("node", "IP wear: %s moved from %s to %s; the old address carried %s in %s", name, old.IP, ip, wearGBText(old.Bytes), wearDaysText(now.Sub(time.Unix(old.Since, 0)).Hours()/24))
}

func wearGBText(b int64) string {
	if b < 1<<30 {
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
}

func wearDaysText(d float64) string {
	if d < 1 {
		return fmt.Sprintf("%.0f hours", math.Max(d*24, 0))
	}
	return fmt.Sprintf("%.1f days", d)
}

// wearView is one server's wear as the panel shows it.
type wearView struct {
	*store.Wear
	Server  string  `json:"server"`  // "" = this panel's server
	Days    float64 `json:"days"`    // since the address was first seen
	DataPct int     `json:"dataPct"` // of the threshold's traffic
	TimePct int     `json:"timePct"` // of its days (counted once the address carries real traffic)
	Pct     int     `json:"pct"`     // the larger of the two
	Level   string  `json:"level"`   // fresh, worn (from 75%) or past (from 100%)
	Reality bool    `json:"reality"` // the server runs a Reality protocol (the reports are about Reality)
	// ByCountry is what the address carried for users in each country since
	// it was first seen (within the two weeks of usage the panel keeps): what
	// each country's censor saw of it.
	ByCountry map[string]int64 `json:"byCountry,omitempty"`
}

// wearByCountry is the bytes each server's protocols carried for users in
// each country since the given day, by server (0 = this one).
func (s *Server) wearByCountry(server int64, since int64, inbounds []*store.Inbound) map[string]int64 {
	per, err := s.St.ISPBytesByCC(since)
	if err != nil {
		return nil
	}
	out := map[string]int64{}
	for _, in := range inbounds {
		if in.NodeID != server {
			continue
		}
		for cc, b := range per[in.ID] {
			if b > 0 {
				out[cc] += b
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func wearOf(w *store.Wear, gb, days int, now time.Time) wearView {
	v := wearView{Wear: w}
	v.Days = math.Max(now.Sub(time.Unix(w.Since, 0)).Hours()/24, 0)
	v.DataPct = int(float64(w.Bytes) * 100 / (float64(gb) * (1 << 30)))
	if w.Bytes >= wearMinBytes {
		v.TimePct = int(v.Days * 100 / float64(days))
	}
	v.Pct = max(v.DataPct, v.TimePct)
	switch {
	case v.Pct >= 100:
		v.Level = "past"
	case v.Pct >= 75:
		v.Level = "worn"
	default:
		v.Level = "fresh"
	}
	return v
}

// ---------------------------------------------------------------- API

type iranRelay struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Country     string `json:"country"` // where its results are seen from (regions.go)
	Online      bool   `json:"online"`
	NeedsUpdate bool   `json:"needsUpdate"` // online, but reports no rounds (an older version)
	At          int64  `json:"at"`          // its last round
	Running     bool   `json:"running"`
	Cut         bool   `json:"cut"` // reaches nothing abroad: its own way out is cut
	Tested      int    `json:"tested"`
	OK          int    `json:"ok"`
	Blocked     int    `json:"blocked"`
}

type iranResult struct {
	store.ProbeRow
	Relay   string `json:"relay"`
	Country string `json:"country"`          // the relay's country
	Server  string `json:"server,omitempty"` // the node the config runs on ("" = this server)
	Preset  string `json:"preset"`
}

type iranView struct {
	Every     int          `json:"every"` // minutes; 0 = off
	Configs   int          `json:"configs"`
	Countries []string     `json:"countries"` // where the relays stand, in the profiles' order
	Relays    []iranRelay  `json:"relays"`
	Results   []iranResult `json:"results"`
	Wear      []wearView   `json:"wear"`
	WearGB    int          `json:"wearGB"`
	WearDays  int          `json:"wearDays"`
	Ooni      ooniView     `json:"ooni"`
}

func (s *Server) iranView() iranView {
	v := iranView{Every: s.iranEvery(), Countries: []string{}, Relays: []iranRelay{}, Results: []iranResult{}, Wear: []wearView{},
		WearGB: s.wearGB(), WearDays: s.wearDays(), Ooni: s.ooniView()}
	nodes, _ := s.St.Nodes()
	byID := map[int64]*store.Node{}
	inbounds, _ := s.St.Inbounds()
	country := map[int64]string{} // each relay's
	for _, n := range nodes {
		byID[n.ID] = n
		if n.IsRelay() {
			country[n.ID] = s.relayRegion(n).Code
		}
	}
	ins := map[int64]*store.Inbound{}
	for _, in := range inbounds {
		ins[in.ID] = in
	}
	v.Configs = len(s.iranTargets())
	rows, _ := s.St.Probes()
	per := map[int64][]store.ProbeRow{}
	for _, r := range rows {
		in := ins[r.InboundID]
		rn := byID[r.RelayID]
		if in == nil || rn == nil || !rn.IsRelay() {
			continue
		}
		per[r.RelayID] = append(per[r.RelayID], r)
		res := iranResult{ProbeRow: r, Relay: rn.Name, Country: country[rn.ID], Preset: in.Preset}
		if n := byID[in.NodeID]; in.NodeID != 0 && n != nil {
			res.Server = n.Name
		}
		v.Results = append(v.Results, res)
	}
	now := time.Now()
	where := map[string]bool{}
	for _, n := range nodes {
		if !n.IsRelay() {
			continue
		}
		l := s.hub().snapshot(n.ID)
		r := iranRelay{ID: n.ID, Name: n.Name, Country: country[n.ID]}
		if !where[r.Country] {
			where[r.Country] = true
			v.Countries = append(v.Countries, r.Country)
		}
		r.Online = n.Enabled && l.Status != nil && l.Fails < nodeOffline && now.Unix()-l.LastOK < 60
		if l.Status != nil && l.Status.Probe != nil {
			r.Running = l.Status.Probe.Running
		}
		r.NeedsUpdate = r.Online && v.Every > 0 && v.Configs > 0 && l.Status.Probe == nil // it was sent configs to try
		list := per[n.ID]
		r.Cut = cutOff(list)
		for _, x := range list {
			r.At = max(r.At, x.CheckedAt)
			switch classOf(x.Status) {
			case classOK:
				r.OK++
			case classBlocked:
				r.Blocked++
			}
			if classOf(x.Status) != classSkip {
				r.Tested++
			}
		}
		v.Relays = append(v.Relays, r)
	}

	wears, _ := s.St.Wears()
	reality := map[int64]bool{}
	for _, in := range inbounds {
		if p := protocol.Get(in.Preset); p != nil && in.Enabled && p.Security == "reality" {
			reality[in.NodeID] = true
		}
	}
	add := func(id int64, name string) {
		if w := wears[id]; w != nil {
			wv := wearOf(w, v.WearGB, v.WearDays, now)
			wv.Server, wv.Reality = name, reality[id]
			wv.ByCountry = s.wearByCountry(id, max(day(time.Unix(w.Since, 0)), day(now)-13), inbounds)
			v.Wear = append(v.Wear, wv)
		}
	}
	add(0, "")
	for _, n := range nodes {
		if !n.IsRelay() {
			add(n.ID, n.Name)
		}
	}
	regions.SortCodes(v.Countries)
	sort.SliceStable(v.Results, func(i, j int) bool {
		a, b := v.Results[i], v.Results[j]
		if a.InboundID != b.InboundID {
			return a.InboundID < b.InboundID
		}
		return a.Relay < b.Relay
	})
	return v
}

func (s *Server) getIran(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.iranView()) }

// putIran changes the schedule, the wear threshold and OONI's view.
func (s *Server) putIran(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Every    *int  `json:"every"`
		WearGB   *int  `json:"wearGB"`
		WearDays *int  `json:"wearDays"`
		Ooni     *bool `json:"ooni"` // look the configs' names up in OONI's public data (ooni.go)
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if in.Every != nil && !iranEveryChoices[*in.Every] {
		fail(w, 400, "the check runs every 10, 30, 60, 180 or 360 minutes, or 0 for off")
		return
	}
	if in.WearGB != nil && (*in.WearGB < 1 || *in.WearGB > 100000) {
		fail(w, 400, "the traffic threshold is 1 to 100000 GB")
		return
	}
	if in.WearDays != nil && (*in.WearDays < 1 || *in.WearDays > 3650) {
		fail(w, 400, "the time threshold is 1 to 3650 days")
		return
	}
	if in.Every != nil {
		s.St.SetSetting(iranEverySetting, strconv.Itoa(*in.Every))
		s.KickNodes()
	}
	if in.WearGB != nil {
		s.St.SetSetting(wearGBSetting, strconv.Itoa(*in.WearGB))
	}
	if in.WearDays != nil {
		s.St.SetSetting(wearDaysSetting, strconv.Itoa(*in.WearDays))
	}
	if in.Ooni != nil && *in.Ooni != s.ooniOn() {
		s.St.SetSetting(ooniOnSetting, strconv.FormatBool(*in.Ooni))
		if *in.Ooni {
			s.St.Log("settings", "OONI's public data: on (the configs' names are looked up at api.ooni.io)")
			go s.ooniRefresh()
		} else {
			s.St.Log("settings", "OONI's public data: off")
		}
	}
	s.St.Log("settings", "the checks from the relays' countries and IP wear settings changed")
	writeJSON(w, 200, s.iranView())
}

// postIranCheck asks every relay for a round now (and OONI, when on).
func (s *Server) postIranCheck(w http.ResponseWriter, r *http.Request) {
	ooni := s.ooniOn() && s.ooniDue(10*time.Minute)
	if s.iranEvery() == 0 && !ooni {
		fail(w, 409, "the check from the relays is off: choose how often it runs first")
		return
	}
	if s.iranEvery() != 0 {
		round, _ := strconv.ParseInt(s.St.GetSetting(iranRoundSetting, "0"), 10, 64)
		s.St.SetSetting(iranRoundSetting, strconv.FormatInt(round+1, 10))
		s.KickNodes()
	}
	if ooni {
		go s.ooniRefresh()
	}
	writeJSON(w, 202, s.iranView())
}

// resetWear starts a server's count again (it moved to a fresh address that
// the panel cannot see change, e.g. behind the same name).
func (s *Server) resetWear(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 0 {
		fail(w, 400, "bad server")
		return
	}
	if err := s.St.ResetWear(id, time.Now()); err != nil {
		fail(w, 404, "no count for this server yet")
		return
	}
	name := s.wearServerName(nil)
	if id != 0 {
		if n, err := s.St.NodeByID(id); err == nil {
			name = n.Name
		}
	}
	s.St.Log("node", "IP wear: the count of %s's address starts again", name)
	writeJSON(w, 200, s.iranView())
}

// iranMetrics adds the last results to the Prometheus output.
func (s *Server) iranMetrics(p *prom) {
	v := s.iranView()
	var up, wear []sample
	for _, r := range v.Results {
		if classOf(r.Status) == classSkip {
			continue
		}
		server := r.Server
		if server == "" {
			server = "panel"
		}
		via := r.Via
		if via == "" {
			via = "direct"
		}
		up = append(up, gauge(b2f(r.Status == relay.ProbeOK), "relay", r.Relay, "country", r.Country, "id", strconv.FormatInt(r.InboundID, 10), "name", r.Name,
			"server", server, "via", via, "addr", r.Addr))
	}
	for _, w := range v.Wear {
		server := w.Server
		if server == "" {
			server = "panel"
		}
		wear = append(wear, gauge(float64(w.Bytes), "server", server, "ip", w.IP))
	}
	// the name is older than the countries; the country label says where from
	p.family("dunvex_iran_config_reachable", "gauge", "Whether each config got through from each relay in its last round (the check from the relay's country).", up...)
	p.family("dunvex_ip_wear_bytes", "gauge", "Traffic each server's address has carried since it last changed.", wear...)
}
