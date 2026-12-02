package server

// The subscription page's richer parts: the membership plate's facts, the
// line cards (one per config: its protocol family, server, path, and how it
// has done lately on the visitor's own network), the routes map that is there
// even before the first connection, the usage chart's hours and days, the
// visitor's own orders, and the live feed that keeps the page current. Every
// fact is this subscription's own; nothing about anyone else reaches the page.

import (
	"html/template"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/protocol"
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
	if v.Online {
		return pageState{"online", "on live", l.t("online")}
	}
	return pageState{"active", "on", l.t("active")}
}

// pageLine is one config as a card in the gallery.
type pageLine struct {
	I              int    // its place in the list (element ids)
	Name           string // as the apps show it
	Proto          string // the preset's name ("VLESS Reality")
	Group          string // reality | cdn | udp | classic
	Net            string // TCP or UDP
	Server, CC     string // the server it reaches, and its country
	Srv, Rly       int    // the server's and the relay's place in the routes map (-1: none)
	Relay          string // the relay it goes through ("" straight)
	CDN            bool
	Rank           string // good | weak | "" (too little to say), on the visitor's network
	Desc           string
	Link, File     string
	Download, Hint string
	Note           string
	QR             template.HTML
}

// routeMap is the map of the visitor's own routes: the servers their lines
// reach (there before the first connection) and the places they connect from.
type routeMap struct {
	Land    string        `json:"land,omitempty"` // the 2.5° land mask, hex (the live feed leaves it out)
	W       int           `json:"w,omitempty"`
	H       int           `json:"h,omitempty"`
	Servers []routeServer `json:"servers"`
	Devices []routeDevice `json:"devices"`
}

type routeServer struct {
	mapPoint
	CC    string `json:"cc"`
	Relay bool   `json:"relay"`
}

type routeDevice struct {
	mapPoint
	I       int   `json:"i"`       // the device's place in the page's list
	Servers []int `json:"servers"` // indexes into Servers
}

// pageRoutes places the servers in want (node ids, 0 is this server) and the
// devices' places with the servers each reached. Places are rounded to a
// tenth of a degree; no address is sent.
func (s *Server) pageRoutes(views []deviceView, want []int64) (*routeMap, map[int64]int) {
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
			m.Servers = append(m.Servers, routeServer{mapPoint{round1(sv.Place.Lat), round1(sv.Place.Lon), sv.Name}, sv.Place.CC, sv.Role == "relay"})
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
		dev := routeDevice{mapPoint: mapPoint{round1(d.Place.Lat), round1(d.Place.Lon), d.Place.City}, I: i, Servers: []int{}}
		for _, id := range d.Via {
			if j := add(id); j >= 0 {
				dev.Servers = append(dev.Servers, j)
			}
		}
		m.Devices = append(m.Devices, dev)
	}
	m.Land, m.W, m.H = landMaskHex, landMaskW, landMaskH
	return m, idx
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
	ranks := s.ranksFor(r, u)
	names := map[int64]string{}
	ccs := map[int64]string{}
	for _, sv := range s.mapServers() {
		names[sv.ID] = sv.Name
		if sv.Place != nil {
			ccs[sv.ID] = sv.Place.CC
		}
	}
	out := make([]pageLine, 0, len(entries))
	for i, c := range entries {
		ln := pageLine{I: i, Name: c.Name, Link: c.Link, Note: c.Note, CDN: c.Via != "", Srv: -1, Rly: -1}
		if p := protocol.Get(c.Preset); p != nil {
			ln.Proto, ln.Group, ln.Net = p.Name, p.Group, strings.ToUpper(p.Network)
			ln.Desc = p.Desc
			if !l.en && p.DescFa != "" {
				ln.Desc = p.DescFa
			}
		}
		nid := node[c.InboundID]
		ln.Server, ln.CC = names[nid], ccs[nid]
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
		}
		out = append(out, ln)
	}
	return out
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
	cur := billing.LoadSettings(s.St).Currency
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
		out = append(out, pageOrder{Code: o.Code, When: l.date(time.Unix(at, 0)), Plan: plan, Amount: l.money(o.Amount) + " " + cur,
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
	p := pagePlate{Since: l.date(time.Unix(u.CreatedAt, 0)), TimePct: -1}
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
	m, _ := s.pageRoutes(views, want)
	m.Land, m.W, m.H = "", 0, 0
	writeJSON(w, 200, livePage{At: now.Unix(), State: s.pageStateOf(u, v, now.Unix(), l), Left: data["LeftTx"].(string),
		LeftPct: data["LeftPct"].(int), Days: data["DaysTx"].(string), Used: data["UsedTx"].(string), Limit: data["LimitTx"].(string),
		Devices: pageDevices(views, now, l), Map: m})
}
