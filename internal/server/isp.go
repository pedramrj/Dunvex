package server

// ISP-aware subscriptions. The engine says, every minute, how many bytes each
// user moved through each protocol and path (straight, or through a relay)
// from each address; here the addresses become operators (the offline network
// data: nothing leaves the server) and are filed by day. A user's
// subscription then lists first what is carrying traffic for users on the
// same operator this week, and last what users there barely move anything
// through. Nothing is hidden: the order only helps apps and people pick.

import (
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
)

const (
	ispKeepDays     = 92 // the Analytics page reads up to 90 days of it
	ispRankDays     = 7
	ispOrderSetting = "sub_isp_order" // "false" keeps the panel's own order
	ispGoodPerDay   = 2 << 20         // bytes per user and day that show a path works
	ispWeakPerDay   = 256 << 10       // below this, with a few users, it barely moves
)

// day is the unix day of t.
func day(t time.Time) int64 { return t.Unix() / 86400 }

// pathKey is one way to a protocol: an inbound, straight (0) or through a relay.
type pathKey struct{ inbound, via int64 }

// pathRank is how a path does on one operator this week.
type pathRank struct {
	Who     int     `json:"users"`  // users (most of a day each) seen on it
	WhoDays int     `json:"days"`   // user-days
	Bytes   int64   `json:"bytes"`  // in the week
	PerDay  float64 `json:"perDay"` // bytes per user and day, recent days weighing more
	Class   string  `json:"class"`  // good, weak or "" (too little to say)
}

type ispState struct {
	mu   sync.Mutex
	orgs map[uint32][2]string // operator names already filed
}

// ownAddrs are the addresses that are no user's own: this server's and its
// nodes' and relays'.
func (s *Server) ownAddrs() map[string]bool {
	out := map[string]bool{}
	for _, m := range s.mapServers() {
		if m.ip != "" {
			out[m.ip] = true
		}
	}
	return out
}

// usableIP reports whether ip is some user's own address.
func usableIP(ip net.IP, own map[string]bool) bool {
	return ip != nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() &&
		!cdn.IsCloudflare(ip) && !own[ip.String()]
}

// RunISP files the engine's hits by operator every minute.
func (s *Server) RunISP(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.ISPTick()
		}
	}
}

// ISPTick files the minute's hits by operator (and trims old days now and
// then); RunISP or the job runner calls it every minute.
func (s *Server) ISPTick() {
	s.fileHits(s.Mgr.TakeHits(), time.Now())
	if time.Since(s.ispPruned) > 6*time.Hour {
		s.St.PruneISP(day(time.Now()) - ispKeepDays)
		s.ispPruned = time.Now()
	}
}

// fileHits turns hits into operator rows.
func (s *Server) fileHits(hits []engine.Hit, now time.Time) {
	if len(hits) == 0 {
		return
	}
	own := s.ownAddrs()
	d := day(now)
	type k struct {
		asn          uint32
		cc, who      string
		inbound, via int64
	}
	agg := map[k]int64{}
	names := map[uint32][2]string{}
	for _, h := range hits {
		ip := net.ParseIP(h.IP)
		if h.Bytes <= 0 || !usableIP(ip, own) {
			continue
		}
		w := s.locate(ip)
		var asn uint32
		cc := ""
		if w.Place != nil {
			cc = w.Place.CC
		}
		if w.Net != nil {
			asn = w.Net.ASN
			if asn > 0 && w.Net.Org != "" {
				names[asn] = [2]string{w.Net.Org, cc}
			}
		}
		if asn == 0 && cc == "" {
			continue
		}
		agg[k{asn, cc, "u:" + h.User, h.Inbound, h.Relay}] += h.Bytes
	}
	rows := make([]store.ISPRow, 0, len(agg))
	for key, b := range agg {
		rows = append(rows, store.ISPRow{Day: d, ASN: key.asn, CC: key.cc, Inbound: key.inbound, Via: key.via, Who: key.who, Bytes: b})
	}
	s.St.AddISPUsage(rows)
	s.isp.mu.Lock()
	if s.isp.orgs == nil {
		s.isp.orgs, _ = s.St.ISPOrgs()
		if s.isp.orgs == nil {
			s.isp.orgs = map[uint32][2]string{}
		}
	}
	for asn, o := range names {
		if s.isp.orgs[asn] != o {
			s.isp.orgs[asn] = o
			s.St.SetISPOrg(asn, o[0], o[1])
		}
	}
	s.isp.mu.Unlock()
}

// rankDays turns days into each path's rank.
func rankDays(days []store.ISPDay, today int64) map[pathKey]pathRank {
	type acc struct {
		w, wWho     float64
		who, whoDay int
		bytes       int64
	}
	sum := map[pathKey]*acc{}
	for _, d := range days {
		p := pathKey{d.Inbound, d.Via}
		a := sum[p]
		if a == nil {
			a = &acc{}
			sum[p] = a
		}
		f := math.Pow(0.85, float64(today-d.Day)) // last week fades
		a.w += f * float64(d.Bytes)
		a.wWho += f * float64(d.Who)
		a.whoDay += d.Who
		if d.Who > a.who {
			a.who = d.Who
		}
		a.bytes += d.Bytes
	}
	out := make(map[pathKey]pathRank, len(sum))
	for p, a := range sum {
		r := pathRank{Who: a.who, WhoDays: a.whoDay, Bytes: a.bytes}
		if a.wWho > 0 {
			r.PerDay = a.w / a.wWho
		}
		switch {
		case r.PerDay >= ispGoodPerDay:
			r.Class = "good"
		case a.whoDay >= 3 && r.PerDay < ispWeakPerDay:
			r.Class = "weak"
		}
		out[p] = r
	}
	return out
}

// ispRanks is how each path does for users on operator asn this week; with
// too little seen there, for the whole country instead. scope says which.
func (s *Server) ispRanks(asn uint32, cc string, now time.Time) (map[pathKey]pathRank, string) {
	today := day(now)
	since := today - ispRankDays + 1
	enough := func(m map[pathKey]pathRank) bool {
		n := 0
		for _, r := range m {
			n += r.WhoDays
		}
		return n >= 3
	}
	if asn > 0 {
		if days, err := s.St.ISPDays(asn, "", since); err == nil {
			if m := rankDays(days, today); enough(m) {
				return m, "operator"
			}
		}
	}
	if cc != "" {
		if days, err := s.St.ISPDays(0, cc, since); err == nil {
			if m := rankDays(days, today); enough(m) {
				return m, "country"
			}
		}
	}
	return nil, ""
}

// clientNet is the operator and country a user is on now: from the address
// the request came from, unless that is a server's, a relay's, a CDN's or a
// private one (a subscription updated through the VPN itself); then from the
// newest address the user's devices were seen at.
func (s *Server) clientNet(r *http.Request, u *store.User) (uint32, string) {
	asn, cc, _ := s.clientNetName(r, u)
	return asn, cc
}

// clientNetName is clientNet with the operator's name as the network data has it.
func (s *Server) clientNetName(r *http.Request, u *store.User) (uint32, string, string) {
	own := s.ownAddrs()
	try := func(ip net.IP) (uint32, string, string, bool) {
		if !usableIP(ip, own) {
			return 0, "", "", false
		}
		w := s.locate(ip)
		var asn uint32
		cc, org := "", ""
		if w.Net != nil {
			asn, org = w.Net.ASN, w.Net.Org
		}
		if w.Place != nil {
			cc = w.Place.CC
		}
		return asn, cc, org, asn > 0 || cc != ""
	}
	if r != nil {
		ip := net.ParseIP(clientIP(r))
		if ip != nil && cdn.IsCloudflare(ip) {
			ip = net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP")))
		}
		if asn, cc, org, ok := try(ip); ok {
			return asn, cc, org
		}
	}
	if u != nil && s.Mgr != nil {
		for _, d := range s.Mgr.Devices(u.Name) { // newest first
			if asn, cc, org, ok := try(net.ParseIP(d.IP)); ok {
				return asn, cc, org
			}
		}
	}
	return 0, "", ""
}

// ispOrder returns the order to list n configs in for a user on asn/cc: the
// ones that carry traffic there first (best first), then those nothing is
// known about (in the panel's order), then the ones that barely move.
func ispOrder(n int, key func(i int) pathKey, ranks map[pathKey]pathRank) []int {
	return orderFor(n, key, ranks, nil, nil, nil)
}

// orderFor is ispOrder with the user's country's profile as well: among the
// configs nothing is known about on the operator, those through a relay in
// another country come after the rest, the ones the country's profile prefers
// first and the ones reported detected there last (regions.go). preset says
// each config's preset and its group; away, whether it goes through a relay
// in another country (nil: none does).
func orderFor(n int, key func(i int) pathKey, ranks map[pathKey]pathRank, p *regions.Profile, preset func(i int) (string, string), away func(i int) bool) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	if preset == nil || (p != nil && len(p.Prefer)+len(p.Avoid) == 0) {
		p = nil // nothing to order by
	}
	if len(ranks) == 0 && p == nil && away == nil {
		return idx
	}
	tier := func(i int) (int, float64) {
		r, ok := ranks[key(i)]
		switch {
		case !ok:
			return 1, 0
		case r.Class == "good":
			return 0, r.PerDay
		case r.Class == "weak":
			return 2, r.PerDay
		}
		return 1, 0
	}
	if p == nil {
		preset = func(int) (string, string) { return "", "" }
	}
	regionOrder(idx, tier, p, preset, away)
	return idx
}

// awayFunc is whether the config at position i goes through one of the
// relays in away (nil when there are none).
func awayFunc(away map[int64]bool, relay func(i int) int64) func(i int) bool {
	if len(away) == 0 {
		return nil
	}
	return func(i int) bool { return away[relay(i)] }
}

// ranksFor is the ranking a request's configs are ordered by (nil: as is).
func (s *Server) ranksFor(r *http.Request, u *store.User) map[pathKey]pathRank {
	if s.St.GetSetting(ispOrderSetting, "true") != "true" {
		return nil
	}
	asn, cc := s.clientNet(r, u)
	if asn == 0 && cc == "" {
		return nil
	}
	ranks, _ := s.ispRanks(asn, cc, time.Now())
	return ranks
}

// orderRegion is the country whose profile orders a request's configs (nil:
// the order is off, as the operator's ranking is).
func (s *Server) orderRegion(r *http.Request, u *store.User) *regions.Profile {
	if s.St.GetSetting(ispOrderSetting, "true") != "true" {
		return nil
	}
	p, _ := s.userRegion(r, u)
	return p
}

// presetGroup is a preset's id and group ("" for an unknown one).
func presetGroup(id string) (string, string) {
	if p := protocol.Get(id); p != nil {
		return p.ID, p.Group
	}
	return id, ""
}

// orderedConfigs is configsFor, best for the user's operator and country first.
func (s *Server) orderedConfigs(r *http.Request, u *store.User) []ConfigEntry {
	list := s.configsFor(u)
	ranks, region := s.ranksFor(r, u), s.orderRegion(r, u)
	if len(ranks) == 0 && region == nil {
		return append(list, s.emergencyConfigs(u)...) // the emergency configs always come last
	}
	idx := orderFor(len(list), func(i int) pathKey { return pathKey{list[i].InboundID, list[i].RelayID} }, ranks,
		region, func(i int) (string, string) { return presetGroup(list[i].Preset) },
		awayFunc(s.awayRelays(region), func(i int) int64 { return list[i].RelayID }))
	out := make([]ConfigEntry, len(list))
	for i, j := range idx {
		out[i] = list[j]
	}
	return append(out, s.emergencyConfigs(u)...)
}

// orderedItems is items, best for the user's operator and country first.
func (s *Server) orderedItems(r *http.Request, u *store.User) []profileItem {
	list := s.items(u)
	ranks, region := s.ranksFor(r, u), s.orderRegion(r, u)
	if len(ranks) == 0 && region == nil {
		return append(list, s.emergencyItems(u)...) // the emergency configs always come last
	}
	idx := orderFor(len(list), func(i int) pathKey { return pathKey{list[i].in.ID, list[i].relay} }, ranks,
		region, func(i int) (string, string) {
			if p := list[i].p; p != nil {
				return p.ID, p.Group
			}
			return "", ""
		}, awayFunc(s.awayRelays(region), func(i int) int64 { return list[i].relay }))
	out := make([]profileItem, len(list))
	for i, j := range idx {
		out[i] = list[j]
	}
	return append(out, s.emergencyItems(u)...)
}

// operatorPath is one protocol and path in the Operators view.
type operatorPath struct {
	Inbound int64  `json:"inbound"`
	Via     int64  `json:"via"` // relay node id, 0 straight
	Name    string `json:"name"`
	pathRank
}

type operatorView struct {
	ASN   uint32         `json:"asn"`
	Org   string         `json:"org"`
	CC    string         `json:"cc"`
	Users int            `json:"users"`
	Paths []operatorPath `json:"paths"`
}

// operatorsView is GET /network/operators: for the busiest operators this
// week, how each protocol and path did for their users, best first.
func (s *Server) operatorsView(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	today := day(now)
	days, err := s.St.ISPDays(0, "", today-ispRankDays+1)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	who, _ := s.St.ISPWho(today - ispRankDays + 1)
	orgs, _ := s.St.ISPOrgs()
	byASN := map[uint32][]store.ISPDay{}
	cc := map[uint32]string{}
	for _, d := range days {
		if d.ASN == 0 {
			continue
		}
		byASN[d.ASN] = append(byASN[d.ASN], d)
		cc[d.ASN] = d.CC
	}
	names := map[pathKey]string{}
	if ins, err := s.St.Inbounds(); err == nil {
		nodes := s.nodeMap()
		for _, in := range ins {
			p := protocol.Get(in.Preset)
			name := in.Remark
			if name == "" && p != nil {
				name = p.Name
			}
			names[pathKey{in.ID, 0}] = name
			for _, n := range nodes {
				if n.IsRelay() {
					names[pathKey{in.ID, n.ID}] = n.Name + " · " + name
				}
			}
		}
	}
	out := []operatorView{}
	for asn, list := range byASN {
		v := operatorView{ASN: asn, Org: orgs[asn][0], CC: cc[asn], Users: who[asn]}
		for p, rk := range rankDays(list, today) {
			name := names[p]
			if name == "" {
				continue // a protocol since removed
			}
			v.Paths = append(v.Paths, operatorPath{Inbound: p.inbound, Via: p.via, Name: name, pathRank: rk})
		}
		if len(v.Paths) == 0 {
			continue
		}
		sort.Slice(v.Paths, func(i, j int) bool { return v.Paths[i].PerDay > v.Paths[j].PerDay })
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Users != out[j].Users {
			return out[i].Users > out[j].Users
		}
		return out[i].ASN < out[j].ASN
	})
	if len(out) > 30 {
		out = out[:30]
	}
	writeJSON(w, 200, map[string]any{"operators": out, "days": ispRankDays, "ordering": s.St.GetSetting(ispOrderSetting, "true") == "true"})
}
