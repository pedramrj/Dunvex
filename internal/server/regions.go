package server

// Country profiles (internal/regions, docs/COUNTRIES.md). The panel serves
// one or more countries; each user is counted in one of them and each relay
// stands in one. A user's country is, first to last: the one the owner set
// for the user, the one set for one of the user's tags, the served country
// the subscription is fetched from now (or the user's devices were last seen
// in, when it is fetched through the VPN itself), the served country it was
// last fetched from, and the panel's default. The country decides the order
// of the user's configs, the sites their apps reach directly and with which
// DNS, and what the emergency pack says. A relay's country is the one the
// owner set, else the one its address is in: its checks are "seen from"
// there and its network watch tries that country's sites.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
)

// regionsServed are the countries the panel serves, in the panel's order.
func (s *Server) regionsServed() []string { return regions.Served(s.St.GetSetting) }

// regionDefault is where users are counted when nothing else says.
func (s *Server) regionDefault() string { return regions.DefaultOf(s.St.GetSetting) }

// regionServed reports whether the panel serves country cc.
func (s *Server) regionServed(cc string) bool {
	cc = regions.Clean(cc)
	for _, c := range s.regionsServed() {
		if c == cc {
			return true
		}
	}
	return false
}

// regionTags is the country set for each user tag (known countries only).
func (s *Server) regionTags() map[string]string {
	m := map[string]string{}
	var raw map[string]string
	if json.Unmarshal([]byte(s.St.GetSetting(regions.TagsKey, "")), &raw) == nil {
		for t, c := range raw {
			if t = store.NormalizeTag(t); t != "" && regions.Valid(c) {
				m[t] = regions.Clean(c)
			}
		}
	}
	return m
}

// tagCountry is the country set for tag t (tags match in any case, as
// users' tags do).
func tagCountry(tags map[string]string, t string) string {
	if c, ok := tags[t]; ok {
		return c
	}
	for k, c := range tags {
		if strings.EqualFold(k, t) {
			return c
		}
	}
	return ""
}

// Where a user's country came from.
const (
	regionFromUser     = "user"     // the owner set it for the user
	regionFromTag      = "tag"      // the owner set it for one of the user's tags
	regionFromDetected = "detected" // the subscription is fetched from there now
	regionFromSeen     = "seen"     // it was last fetched from there
	regionFromDefault  = "default"  // the panel's default
)

// userRegion is the country user u is counted in, and why (r may be nil).
func (s *Server) userRegion(r *http.Request, u *store.User) (*regions.Profile, string) {
	if u != nil {
		if p := regions.Get(u.Region); p != nil {
			return p, regionFromUser
		}
		if len(u.Tags) > 0 {
			tags := s.regionTags()
			for _, t := range u.Tags {
				if p := regions.Get(tagCountry(tags, t)); p != nil {
					return p, regionFromTag
				}
			}
		}
	}
	if r != nil || u != nil {
		if _, cc := s.clientNet(r, u); s.regionServed(cc) {
			return regions.Get(cc), regionFromDetected
		}
	}
	if u != nil && s.regionServed(u.RegionSeen) {
		return regions.Get(u.RegionSeen), regionFromSeen
	}
	return regions.Get(s.regionDefault()), regionFromDefault
}

// noteRegion keeps the served country a subscription is fetched from, so a
// later fetch through the VPN itself still knows where the user is.
func (s *Server) noteRegion(r *http.Request, u *store.User) {
	if u == nil || r == nil {
		return
	}
	if _, cc := s.clientNet(r, u); s.regionServed(cc) && cc != u.RegionSeen {
		if s.St.SetUserRegionSeen(u.ID, cc) == nil {
			u.RegionSeen = cc
		}
	}
}

// ---------------------------------------------------------------- relays

var addrCountry struct {
	sync.Mutex
	m map[string]addrCC
}

type addrCC struct {
	cc string
	at time.Time
}

// countryOfHost is the country an address (an IP or a name) is in, from the
// offline network data ("" when unknown). Names are looked up at most hourly.
func (s *Server) countryOfHost(host string) string {
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if w := s.locate(ip); w.Place != nil {
			return w.Place.CC
		}
		return ""
	}
	addrCountry.Lock()
	if e, ok := addrCountry.m[host]; ok && time.Since(e.at) < time.Hour {
		addrCountry.Unlock()
		return e.cc
	}
	addrCountry.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cc := ""
	if ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host); err == nil {
		for _, ip := range ips {
			if w := s.locate(ip); w.Place != nil {
				cc = w.Place.CC
				break
			}
		}
	}
	addrCountry.Lock()
	if addrCountry.m == nil {
		addrCountry.m = map[string]addrCC{}
	}
	addrCountry.m[host] = addrCC{cc, time.Now()}
	addrCountry.Unlock()
	return cc
}

// relayRegion is the country a relay stands in: the one the owner set, else
// the one its address is in when the panel serves it, else the panel's
// default. (An address the network data places in a country the panel does
// not serve is more likely misplaced than a relay for nobody.)
func (s *Server) relayRegion(n *store.Node) *regions.Profile {
	if n == nil {
		return regions.Get(s.regionDefault())
	}
	if p := regions.Get(n.Country); p != nil {
		return p
	}
	if cc := s.countryOfHost(n.Address); s.regionServed(cc) {
		return regions.Get(cc)
	}
	return regions.Get(s.regionDefault())
}

// ---------------------------------------------------------------- order

// regionOrder sorts idx (positions in a list) for users in country p: by ISP
// tier first (what carries traffic on the user's operator stays first, what
// barely moves stays last), then, among the configs nothing is known about,
// those through a relay in another country after the rest (away; nil: none),
// the ones the country's profile prefers first and the ones it says are
// detected there last. It keeps the panel's order otherwise.
func regionOrder(idx []int, tier func(i int) (int, float64), p *regions.Profile, preset func(i int) (string, string), away func(i int) bool) {
	rank := func(i int) int {
		id, group := preset(i)
		return p.Rank(id, group)
	}
	far := func(i int) bool { return away != nil && away(i) }
	sort.SliceStable(idx, func(a, b int) bool {
		ta, sa := tier(idx[a])
		tb, sb := tier(idx[b])
		if ta != tb {
			return ta < tb
		}
		if ta == 1 {
			if fa, fb := far(idx[a]), far(idx[b]); fa != fb {
				return fb
			}
			if ra, rb := rank(idx[a]), rank(idx[b]); ra != rb {
				return ra < rb
			}
		}
		return sa > sb
	})
}

// awayRelays are the relays standing in another country than p when the
// panel serves several (nil otherwise): a relay is for the users of its own
// country, so its configs come after theirs for everyone else.
func (s *Server) awayRelays(p *regions.Profile) map[int64]bool {
	if p == nil || len(s.regionsServed()) < 2 {
		return nil
	}
	nodes, err := s.St.Nodes()
	if err != nil {
		return nil
	}
	var m map[int64]bool
	for _, n := range nodes {
		if !n.IsRelay() {
			continue
		}
		if where := s.relayRegion(n); where != nil && where.Code != p.Code {
			if m == nil {
				m = map[int64]bool{}
			}
			m[n.ID] = true
		}
	}
	return m
}

// ---------------------------------------------------------------- API

// regionView is one country as the panel shows it.
type regionView struct {
	*regions.Profile
	Names  map[string]string `json:"names"` // its name in every language of internal/i18n
	Flag   string            `json:"flag"`
	Served bool              `json:"served"`
	Users  int               `json:"users"`  // users counted in it (set, by tag, or last seen there)
	Relays int               `json:"relays"` // relays standing in it
}

type regionsView struct {
	Served    []string          `json:"served"`
	Default   string            `json:"default"`
	Tags      map[string]string `json:"tags"`
	Countries []regionView      `json:"countries"`
	Unserved  map[string]int    `json:"unserved"` // users seen this week in countries the panel does not serve
}

func (s *Server) regionsView() regionsView {
	v := regionsView{Served: s.regionsServed(), Default: s.regionDefault(), Tags: s.regionTags(), Unserved: map[string]int{}}
	users := map[string]int{}
	relays := map[string]int{}
	if list, err := s.St.Users(); err == nil {
		for _, u := range list {
			p, _ := s.userRegion(nil, u)
			if p != nil {
				users[p.Code]++
			}
		}
	}
	if nodes, err := s.St.Nodes(); err == nil {
		for _, n := range nodes {
			if n.IsRelay() {
				relays[s.relayRegion(n).Code]++
			}
		}
	}
	served := map[string]bool{}
	for _, c := range v.Served {
		served[c] = true
	}
	for _, p := range regions.All() {
		v.Countries = append(v.Countries, regionView{Profile: p, Names: p.Names(), Flag: p.Flag(), Served: served[p.Code], Users: users[p.Code], Relays: relays[p.Code]})
	}
	// the countries users connected from this week that the panel does not
	// serve but has a profile for: worth adding
	if seen, err := s.St.ISPUsersByCC(day(time.Now()) - 7); err == nil {
		for cc, n := range seen {
			if n > 0 && !served[cc] && regions.Valid(cc) {
				v.Unserved[cc] = n
			}
		}
	}
	return v
}

func (s *Server) getRegions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.regionsView())
}

// putRegions changes the countries served, the default and the per-tag countries.
func (s *Server) putRegions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Served  *[]string          `json:"served"`
		Default *string            `json:"default"`
		Tags    *map[string]string `json:"tags"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	served := s.regionsServed()
	if in.Served != nil {
		for _, c := range *in.Served {
			if !regions.Valid(c) {
				fail(w, 400, "there is no profile for the country "+regions.Clean(c))
				return
			}
		}
		served = regions.CleanList(*in.Served)
		if len(served) == 0 {
			fail(w, 400, "serve at least one country")
			return
		}
	}
	def := s.regionDefault()
	if in.Default != nil {
		def = regions.Clean(*in.Default)
	}
	ok := false
	for _, c := range served {
		ok = ok || c == def
	}
	if !ok {
		if in.Default != nil {
			fail(w, 400, "the default country must be one the panel serves")
			return
		}
		def = served[0]
	}
	tags := s.regionTags()
	if in.Tags != nil {
		tags = map[string]string{}
		for t, c := range *in.Tags {
			nt := store.NormalizeTag(t)
			if nt == "" {
				fail(w, 400, "bad tag "+t)
				return
			}
			if c = regions.Clean(c); c == "" {
				continue
			}
			if !regions.Valid(c) {
				fail(w, 400, "there is no profile for the country "+c)
				return
			}
			tags[nt] = c
		}
	}
	list := ""
	for i, c := range served {
		if i > 0 {
			list += ","
		}
		list += c
	}
	tj, _ := json.Marshal(tags)
	s.St.SetSetting(regions.ServedKey, list)
	s.St.SetSetting(regions.DefaultKey, def)
	s.St.SetSetting(regions.TagsKey, string(tj))
	s.St.Log("settings", "countries served: %s (default %s)", list, def)
	s.KickNodes() // the servers' rules for the countries' own sites and the relays' watch follow
	writeJSON(w, 200, s.regionsView())
}

// userRegionInfo is a user's country as the user list and page show it.
type userRegionInfo struct {
	Code string `json:"code"`
	From string `json:"from"` // user, tag, detected, seen or default
}

func (s *Server) regionInfo(r *http.Request, u *store.User) userRegionInfo {
	p, from := s.userRegion(r, u)
	if p == nil {
		return userRegionInfo{}
	}
	return userRegionInfo{p.Code, from}
}

// countryName is a country's name in English, as the event log has it.
func countryName(cc string) string {
	if p := regions.Get(cc); p != nil {
		return p.Name
	}
	return cc
}

// ---------------------------------------------------------------- the app

// appRegion is the user's country as the Dunvex app's own subscription
// format carries it ("region"): the app shows it and keeps the country's
// profile from its copy of internal/regions/regions.json.
type appRegion struct {
	Code     string `json:"code"`     // the country the panel counts the user in
	From     string `json:"from"`     // why: user, tag, detected, seen or default
	SeenFrom string `json:"seenFrom"` // the country the subscription is fetched from now, served or not ("" unknown)
}

// appDirect is what the app sends straight from the device ("direct"): the
// user's country's own domains and its geosite.dat and geoip.dat lists,
// expanded by the panel so the app needs neither file, and the resolvers for
// those names (none: the device's usual ones).
type appDirect struct {
	Suffix  []string `json:"suffix"`
	Full    []string `json:"full,omitempty"`
	Keyword []string `json:"keyword,omitempty"`
	Regex   []string `json:"regex,omitempty"`
	CIDR4   []string `json:"cidr4,omitempty"`
	DNS     []string `json:"dns,omitempty"`
}

// appCountry is what the app's format carries about a user's country: its
// "region", its "direct" lists (nil when the owner turned direct routing off
// in Routing) and the sites the app's network watch tries ("lynx.probes",
// {"domestic": [...], "foreign": [...]} as https:// URLs).
type appCountry struct {
	Region appRegion
	Direct *appDirect
	Probes map[string][]string
}

// appCountry is user u's country for the app (r is the subscription fetch, or nil).
func (s *Server) appCountry(r *http.Request, u *store.User) appCountry {
	p, from := s.userRegion(r, u)
	if p == nil {
		return appCountry{}
	}
	c := appCountry{Region: appRegion{Code: p.Code, From: from}, Probes: p.Probes()}
	if r != nil {
		_, c.Region.SeenFrom = s.clientNet(r, u)
	}
	if l := s.domesticDirect(p); l != nil {
		c.Direct = &appDirect{Suffix: l.suffix, Full: l.full, Keyword: l.keyword, Regex: l.regex, CIDR4: l.cidr4, DNS: p.DNS}
	}
	return c
}
