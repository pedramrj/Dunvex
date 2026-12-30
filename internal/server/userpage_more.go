package server

// The subscription page's richer parts: the membership plate's facts, the
// line cards (one per config: its protocol family, server, path, and how it
// has done lately on the visitor's own network), the routes map that is there
// even before the first connection, the usage chart's hours and days, the
// visitor's own orders, and the live feed that keeps the page current. Every
// fact is this subscription's own; nothing about anyone else reaches the page.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/store"
)

// pageState is the subscription's state as the page shows it: a light and a word.
type pageState struct {
	Code string `json:"code"` // online | active | pending | paused | limited | expired | disabled
	LED  string `json:"led"`  // the light's classes
	Text string `json:"text"`
}

func (s *Server) pageStateOf(u *store.User, v userView, now int64, l pageLang) pageState {
	if r := pageReason(u, now, l); r != "" {
		return pageState{u.Status(now), "rd", r}
	}
	if u.PausedUntil > now {
		return pageState{"paused", "vi", l.t("pausedUntil") + " " + l.num(time.Unix(u.PausedUntil, 0).Format("15:04"))}
	}
	if v.Status == store.StatusPending {
		return pageState{"pending", "am", l.t("pending")}
	}
	if pageEnding(u, now) {
		return pageState{"ending", "am", l.t("ending")}
	}
	if v.Online {
		return pageState{"online", "on live", l.t("online")}
	}
	return pageState{"active", "on", l.t("active")}
}

// pageEnding is a subscription in its last three days or its last tenth of
// data: the plate says so, and offers the renewal there.
func pageEnding(u *store.User, now int64) bool {
	if u.ExpireAt > now && u.ExpireAt-now <= 3*86400 {
		return true
	}
	return u.DataLimit > 0 && (u.DataLimit-u.Used())*10 <= u.DataLimit
}

// pageLine is one config as a card in the gallery.
type pageLine struct {
	I              int           // its place in the list (element ids)
	Name           string        // as the apps show it
	NameWrap       template.HTML // the same as unbreakable parts, so a long name wraps only before a " · "
	Proto          string        // the preset's name ("VLESS Reality")
	Group          string        // reality | cdn | udp | classic
	Net            string        // TCP or UDP
	Server, CC     string        // the server it reaches, and its country
	Flag           string        // that country's flag (an image under the subscription path), "" when not known
	Srv, Rly       int           // the server's and the relay's place in the routes map (-1: none)
	Relay          string        // the relay it goes through ("" straight)
	CDN            bool
	Rank           string // good | weak | "" (too little to say), on the visitor's network
	Why            string // the rank with its evidence: the network and this week's users
	Tag            string // the port (or address) when another line has the same name
	Desc           string
	Link, File     string
	Download, Hint string
	Note           string
	NoQR           bool     // an .ovpn: imported as a file, never scanned
	Read           []string // who else can read what passes on it, and what to use instead
}

// routeMap is the map of the visitor's own routes: the servers their lines
// reach (there before the first connection) and the places they connect from.
type routeMap struct {
	// the part of the world the map may show (Natural Earth frame, 1000×500)
	// and its land and borders as path data; the live feed leaves the paths
	// out while the part stays the same
	Clip    [4]float64    `json:"clip"`
	Land    string        `json:"land,omitempty"`
	Borders string        `json:"borders,omitempty"`
	Servers []routeServer `json:"servers"`
	Devices []routeDevice `json:"devices"`
}

type routeServer struct {
	mapPoint
	X     float64 `json:"x"` // in the frame
	Y     float64 `json:"y"`
	CC    string  `json:"cc"`
	Relay bool    `json:"relay"`
}

type routeDevice struct {
	mapPoint
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	CC      string  `json:"cc"`
	I       int     `json:"i"`       // the device's place in the page's list
	Servers []int   `json:"servers"` // indexes into Servers
}

// pageRoutes places the servers in want (node ids, 0 is this server) and the
// devices' places with the servers each reached. Places are rounded to a
// tenth of a degree; no address is sent. have is the part of the world the
// page already draws ("x0,y0,x1,y1"): while it is still the one, the land is
// not sent again.
func (s *Server) pageRoutes(views []deviceView, want []int64, l pageLang, have string) (*routeMap, map[int64]int) {
	m := &routeMap{Servers: []routeServer{}, Devices: []routeDevice{}}
	idx := map[int64]int{}
	servers := s.mapServers()
	add := func(id int64) int {
		if i, ok := idx[id]; ok {
			return i
		}
		for _, sv := range servers {
			if sv.ID != id || sv.Place == nil || (sv.Place.Lat == 0 && sv.Place.Lon == 0) {
				continue
			}
			idx[id] = len(m.Servers)
			lat, lon := round1(sv.Place.Lat), round1(sv.Place.Lon)
			x, y := neXY(lon, lat)
			m.Servers = append(m.Servers, routeServer{mapPoint{lat, lon, sv.Name}, round1(x), round1(y), sv.Place.CC, sv.Role == "relay"})
			return idx[id]
		}
		idx[id] = -1
		return -1
	}
	for _, id := range want {
		add(id)
	}
	for i, d := range views {
		if d.Place == nil || (d.Place.Lat == 0 && d.Place.Lon == 0) {
			continue
		}
		lat, lon := round1(d.Place.Lat), round1(d.Place.Lon)
		x, y := neXY(lon, lat)
		dev := routeDevice{mapPoint: mapPoint{lat, lon, l.cityName(d.Place.City)}, X: round1(x), Y: round1(y), CC: d.Place.CC, I: i, Servers: []int{}}
		for _, id := range d.Via {
			if j := add(id); j >= 0 {
				dev.Servers = append(dev.Servers, j)
			}
		}
		m.Devices = append(m.Devices, dev)
	}
	var pts []wpt
	for _, sv := range m.Servers {
		pts = append(pts, wpt{sv.X, sv.Y})
	}
	for _, d := range m.Devices {
		pts = append(pts, wpt{d.X, d.Y})
	}
	m.Clip = routeClip(pts)
	if have != clipKey(m.Clip) {
		m.Land, m.Borders = worldIn(m.Clip)
	}
	return m, idx
}

// clipKey is how the page names the part of the world it draws.
func clipKey(r [4]float64) string {
	return fmt.Sprintf("%g,%g,%g,%g", r[0], r[1], r[2], r[3])
}

// sortedViews are the visitor's devices in the order the page lists them.
func sortedViews(views []deviceView) []deviceView {
	out := append([]deviceView{}, views...)
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := "", ""
		if out[i].Place != nil {
			ci = out[i].Place.City
		}
		if out[j].Place != nil {
			cj = out[j].Place.City
		}
		return ci < cj
	})
	return out
}

// lineNodes maps each inbound to the node it runs on, and lists the servers
// (and relays) the visitor's lines reach, by node id.
func (s *Server) lineNodes(entries []ConfigEntry) (node map[int64]int64, want []int64) {
	node = map[int64]int64{}
	if ins, err := s.St.Inbounds(); err == nil {
		for _, in := range ins {
			node[in.ID] = in.NodeID
		}
	}
	seen := map[int64]bool{}
	for _, c := range entries {
		ids := []int64{node[c.InboundID]}
		if c.RelayID != 0 {
			ids = append(ids, c.RelayID)
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				want = append(want, id)
			}
		}
	}
	return node, want
}

// pageLines turns the visitor's configs into gallery cards.
func (s *Server) pageLines(r *http.Request, u *store.User, entries []ConfigEntry, node map[int64]int64, srvIdx map[int64]int, l pageLang) []pageLine {
	ranks, why := s.rankReasons(r, u, l)
	names := map[int64]string{}
	ccs := map[int64]string{}
	for _, sv := range s.mapServers() {
		names[sv.ID] = sv.Name
		if sv.Place != nil {
			ccs[sv.ID] = sv.Place.CC
		}
	}
	flagBase := s.SubPath() + "_flag/"
	out := make([]pageLine, 0, len(entries))
	for i, c := range entries {
		ln := pageLine{I: i, Name: c.Name, NameWrap: nameParts(c.Name, flagBase), Link: c.Link, Note: c.Note, CDN: c.Via != "", Srv: -1, Rly: -1}
		if p := protocol.Get(c.Preset); p != nil {
			ln.Proto, ln.Group, ln.Net = p.Name, p.Group, strings.ToUpper(p.Network)
			ln.Desc = p.DescIn(l.code())
		}
		nid := node[c.InboundID]
		ln.Server, ln.CC = names[nid], ccs[nid]
		if flagEmoji(ln.CC) != "" {
			ln.Flag = flagBase + flagFile(ln.CC)
		}
		if j, ok := srvIdx[nid]; ok {
			ln.Srv = j
		}
		if c.RelayID != 0 {
			ln.Relay = names[c.RelayID]
			if j, ok := srvIdx[c.RelayID]; ok {
				ln.Rly = j
			}
		}
		if rk, ok := ranks[pathKey{c.InboundID, c.RelayID}]; ok {
			ln.Rank = rk.Class
			ln.Why = why(rk)
		}
		out = append(out, ln)
	}
	tagRepeats(out, entries)
	return out
}

// nameParts sets a line's name as pieces that never break inside: the first
// part, then each " · part" (escaped; html/template trusts the result).
func nameParts(name, flagBase string) template.HTML {
	// a flag the apps draw from its two letters is drawn here as an image:
	// Windows has no flag emoji and would show the letters
	cc, name := splitFlag(name)
	parts := strings.Split(name, " · ")
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString(" ")
		}
		b.WriteString(`<span class="np">`)
		if i == 0 && cc != "" {
			b.WriteString(`<img class="fl" src="` + template.HTMLEscapeString(flagBase+flagFile(cc)) + `" alt="" width="16" height="12">`)
		}
		if i > 0 {
			b.WriteString("·\u00a0")
		}
		b.WriteString(template.HTMLEscapeString(p))
		b.WriteString(`</span>`)
	}
	return template.HTML(b.String())
}

// tagRepeats gives lines that share a name what tells them apart: the port
// if that differs, else the address, else the relay.
func tagRepeats(lines []pageLine, entries []ConfigEntry) {
	groups := map[string][]int{}
	for i, ln := range lines {
		groups[ln.Name] = append(groups[ln.Name], i)
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		hosts, ports := make([]string, len(g)), make([]string, len(g))
		for k, i := range g {
			hosts[k], ports[k] = linkAddr(entries[i].Link)
		}
		distinct := func(v []string) bool {
			seen := map[string]bool{}
			for _, x := range v {
				if x == "" || seen[x] {
					return false
				}
				seen[x] = true
			}
			return true
		}
		for k, i := range g {
			switch {
			case distinct(ports):
				lines[i].Tag = ":" + ports[k]
			case distinct(hosts):
				lines[i].Tag = hosts[k]
			case lines[i].Relay != "":
				lines[i].Tag = lines[i].Relay
			case ports[k] != "":
				lines[i].Tag = ":" + ports[k]
			}
		}
	}
}

// linkAddr is the address and port a config link dials ("" when it cannot be read).
func linkAddr(link string) (host, port string) {
	if rest, ok := strings.CutPrefix(link, "vmess://"); ok {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			b, err := enc.DecodeString(strings.TrimSpace(rest))
			if err != nil {
				continue
			}
			var v struct {
				Add  string `json:"add"`
				Port any    `json:"port"`
			}
			if json.Unmarshal(b, &v) == nil && v.Add != "" {
				return v.Add, fmt.Sprint(v.Port)
			}
		}
		return "", ""
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || u.Port() == "" {
		return "", ""
	}
	return u.Hostname(), u.Port()
}

// rankReasons is the visitor's ranks with a sentence for each: how the line
// did on their network (or in their country) this week, and for how many users.
func (s *Server) rankReasons(r *http.Request, u *store.User, l pageLang) (map[pathKey]pathRank, func(pathRank) string) {
	none := func(pathRank) string { return "" }
	if s.St.GetSetting(ispOrderSetting, "true") != "true" {
		return nil, none
	}
	asn, cc, org := s.clientNetName(r, u)
	if asn == 0 && cc == "" {
		return nil, none
	}
	ranks, scope := s.ispRanks(asn, cc, time.Now())
	where := ""
	switch scope {
	case "operator":
		where = operatorName(asn, org, l)
		if where == "" {
			where = l.t("yourNet")
		}
		where = l.t("onNet") + " " + where
	case "country":
		where = l.t("inCountry")
		if p := regions.Get(cc); p != nil {
			where = strings.ReplaceAll(l.t("inPlace"), "{country}", p.NameIn(l.code()))
		}
	}
	return ranks, func(rk pathRank) string {
		switch rk.Class {
		case "good":
			if rk.Who > 1 {
				return strings.NewReplacer("{where}", where, "{n}", l.num(rk.Who)).Replace(l.t("whyGood"))
			}
			return strings.ReplaceAll(l.t("whyGood1"), "{where}", where)
		case "weak":
			return strings.ReplaceAll(l.t("whyWeak"), "{where}", where)
		}
		return ""
	}
}

// operatorNames are the networks most visitors connect from, by the names
// people call them (Persian, English); web/src/lib/operators.ts keeps the same list.
var operatorNames = map[uint32][2]string{
	44244: {"ایرانسل", "Irancell"}, 197207: {"همراه اول", "MCI"}, 58224: {"مخابرات", "TCI"}, 57218: {"رایتل", "RighTel"},
	31549: {"شاتل", "Shatel"}, 16322: {"پارس‌آنلاین", "ParsOnline"}, 43754: {"آسیاتک", "Asiatech"}, 12880: {"زیرساخت", "ITC"},
	48159: {"زیرساخت", "TIC"}, 50810: {"مبین‌نت", "Mobinnet"}, 49100: {"پیشگامان", "Pishgaman"}, 42337: {"رسپینا", "Respina"},
	25184: {"افرانت", "Afranet"}, 24631: {"فن‌آوا", "Fanava"}, 202468: {"ابر آروان", "ArvanCloud"}, 56402: {"های‌وب", "HiWeb"},
}

// orgSuffix is what registry names add that people never say.
var orgSuffix = regexp.MustCompile(`(?i)\b(private joint stock|public joint stock|joint stock|company|co|ltd|llc|inc|pjsc|jsc|gmbh|corporation|limited|s\.?a)\b\.?`)

// operatorName is a network's everyday name, or its registry name without
// the company words and empty brackets ("Noyan Abr Arvan Co. ( Private Joint
// Stock)" is "Noyan Abr Arvan").
func operatorName(asn uint32, org string, l pageLang) string {
	if n, ok := operatorNames[asn]; ok {
		if l.fa() {
			return n[0]
		}
		return n[1]
	}
	s := orgSuffix.ReplaceAllString(org, "")
	s = strings.NewReplacer("()", "", "( )", "", "(  )", "").Replace(strings.Join(strings.Fields(s), " "))
	return strings.Trim(strings.Join(strings.Fields(s), " "), " ,.-(")
}

// pageChart is the usage chart's data: the last 24 hours and 30 days, with
// what is left and when the time ends (the page draws the forecast).
type pageChart struct {
	Hours     []int64 `json:"h"`
	HourStart int64   `json:"hs"`
	Days      []int64 `json:"d"`
	DayStart  int64   `json:"ds"`
	Left      int64   `json:"left"` // bytes, -1 without a data limit
	Expire    int64   `json:"exp"`  // unix, 0 without an end date
	Avg       int64   `json:"avg"`  // a day, over the last 7 days
}

func (s *Server) pageChartFor(u *store.User, now time.Time) pageChart {
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -29)
	hour0 := now.Truncate(time.Hour).Add(-23 * time.Hour)
	c := pageChart{Hours: make([]int64, 24), HourStart: hour0.Unix(), Days: make([]int64, 30), DayStart: day0.Unix(), Left: -1, Expire: u.ExpireAt}
	pts, _ := s.St.UsageSeries(u.ID, day0.Unix())
	for _, p := range pts {
		b := p.Up + p.Down
		t := time.Unix(p.Hour, 0).In(now.Location())
		d := int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).Sub(day0).Hours()/24 + .5)
		if d >= 0 && d < 30 {
			c.Days[d] += b
		}
		if h := int((p.Hour - c.HourStart) / 3600); h >= 0 && h < 24 {
			c.Hours[h] += b
		}
	}
	var week int64
	for _, b := range c.Days[23:] {
		week += b
	}
	c.Avg = week / 7
	if u.DataLimit > 0 {
		c.Left = max(0, u.DataLimit-u.Used())
	}
	return c
}

// pageOrder is one of the visitor's own orders.
type pageOrder struct {
	Code, When, Plan, Amount string
	Status, Class, Page      string
}

func (s *Server) pageOrders(r *http.Request, u *store.User, l pageLang) []pageOrder {
	list, err := s.St.Orders(store.OrderFilter{UserID: u.ID, Limit: 12})
	if err != nil {
		return nil
	}
	set := billing.LoadSettings(s.St)
	out := []pageOrder{}
	for _, o := range list {
		if o.Status == store.OrderCancelled || o.Status == store.OrderExpired {
			continue
		}
		at := o.CreatedAt
		if o.PaidAt > 0 {
			at = o.PaidAt
		}
		text, class := l.orderStatus(o.Status)
		plan := o.PlanName
		if o.Terms != nil && o.Terms.Name != "" {
			plan = o.Terms.Name
		}
		out = append(out, pageOrder{Code: o.Code, When: l.date(time.Unix(at, 0)), Plan: plan, Amount: l.amount(o.Amount, set.Cur(o.Currency)) + " " + billing.Label(set.Cur(o.Currency), l.code()),
			Status: text, Class: class, Page: s.ShopURL(r) + "o/" + o.Token})
		if len(out) == 5 {
			break
		}
	}
	return out
}

// pagePlate is what the membership plate says besides the figures.
type pagePlate struct {
	Plan    string // the plan of the latest paid order ("" when none)
	Since   string // member since
	TimePct int    // days left of the plan's days, -1 when it cannot be said
}

func (s *Server) pagePlateFor(u *store.User, v userView, l pageLang) pagePlate {
	// a member since their first paid order if that came first (an account
	// moved here keeps the payments it had)
	since := u.CreatedAt
	if paid, err := s.St.Orders(store.OrderFilter{UserID: u.ID, Status: store.OrderPaid, Limit: 500}); err == nil {
		for _, o := range paid {
			at := o.CreatedAt
			if o.PaidAt > 0 && o.PaidAt < at {
				at = o.PaidAt
			}
			if at > 0 && at < since {
				since = at
			}
		}
	}
	p := pagePlate{Since: l.date(time.Unix(since, 0)), TimePct: -1}
	total := u.DurationDays
	if list, err := s.St.Orders(store.OrderFilter{UserID: u.ID, Status: store.OrderPaid, Limit: 1}); err == nil && len(list) > 0 {
		o := list[0]
		p.Plan = o.PlanName
		if o.Terms != nil {
			if o.Terms.Name != "" {
				p.Plan = o.Terms.Name
			}
			if o.Terms.Days > 0 {
				total = o.Terms.Days
			}
		}
	}
	if v.DaysLeft != nil && total > 0 {
		p.TimePct = int(math.Round(math.Min(1, float64(*v.DaysLeft)/float64(total)) * 100))
	}
	return p
}

// livePage is the page's live feed (GET <subscription>/live): its state,
// figures, devices and routes, so an open page stays current.
type livePage struct {
	At      int64        `json:"at"`
	State   pageState    `json:"state"`
	Left    string       `json:"left"`
	LeftPct int          `json:"leftPct"`
	Days    string       `json:"days"`
	Used    string       `json:"used"`
	Limit   string       `json:"limit"`
	Devices []pageDevice `json:"devices"`
	Map     *routeMap    `json:"map"`
}

func (s *Server) subLive(w http.ResponseWriter, r *http.Request, u *store.User) {
	now := time.Now()
	l := s.pageLangFor(w, r)
	v := s.view(r, u, s.Mgr.OnlineUsers(60))
	data := map[string]any{"Days": daysText(v.DaysLeft)}
	s.pageFigures(data, u, l)
	views := sortedViews(s.deviceViews(u))
	_, want := s.lineNodes(s.configsFor(u))
	m, _ := s.pageRoutes(views, want, l, r.URL.Query().Get("clip"))
	writeJSON(w, 200, livePage{At: now.Unix(), State: s.pageStateOf(u, v, now.Unix(), l), Left: data["LeftTx"].(string),
		LeftPct: data["LeftPct"].(int), Days: data["DaysTx"].(string), Used: data["UsedTx"].(string), Limit: data["LimitTx"].(string),
		Devices: pageDevices(views, now, l), Map: m})
}
