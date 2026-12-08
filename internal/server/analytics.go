package server

import (
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/analytics"
	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// Analytics: one answer per range for the Analytics page (traffic, users and
// devices, protocols, servers and relays, operators and countries, sales,
// security and filtering, health, the machine), and a drill-down into any one
// protocol, server, operator, country, user or plan. Every figure is read from
// the counters the server already keeps; nothing is sampled or estimated.

// analyticsRange turns ?range= into a span and a bucket size: hours up to a
// week, days beyond.
func analyticsRange(r *http.Request) (name string, span, step int64) {
	switch r.URL.Query().Get("range") {
	case "24h":
		return "24h", 86400, 3600
	case "30d":
		return "30d", 30 * 86400, 86400
	case "90d":
		return "90d", 90 * 86400, 86400
	default:
		return "7d", 7 * 86400, 3600
	}
}

// viewerOffset is the viewer's clock in seconds east of UTC (?tz= in minutes,
// as JavaScript's -getTimezoneOffset()).
func viewerOffset(r *http.Request) int64 {
	m, err := strconv.ParseInt(r.URL.Query().Get("tz"), 10, 64)
	if err != nil || m < -14*60 || m > 14*60 {
		_, off := time.Now().Zone()
		return int64(off)
	}
	return m * 60
}

// bucketStart is the start of the bucket t falls in, on the viewer's clock.
func bucketStart(t, step, off int64) int64 { return (t+off)/step*step - off }

type analyticsSpan struct {
	name               string
	from, to, step     int64
	off                int64
	prevFrom, prevTo   int64
	ispSince, ispPrevS int64 // days (unix / 86400)
}

func spanOf(r *http.Request) analyticsSpan {
	name, span, step := analyticsRange(r)
	off := viewerOffset(r)
	now := time.Now().Unix()
	from := bucketStart(now-span, step, off) + step
	return analyticsSpan{name: name, from: from, to: now, step: step, off: off,
		prevFrom: from - span, prevTo: from, ispSince: from / 86400, ispPrevS: (from - span) / 86400}
}

func (s *Server) analytics(w http.ResponseWriter, r *http.Request) {
	sp := spanOf(r)
	now := time.Now()
	out := map[string]any{"range": sp.name, "from": sp.from, "to": sp.to, "step": sp.step, "offset": sp.off,
		"version": s.Version, "ispKeepDays": ispKeepDays}

	// ------------------------------------------------ traffic
	series, _ := s.an().TrafficBuckets(0, sp.from, sp.step, sp.off)
	series = fillBuckets(series, sp.from, sp.to, sp.step)
	var tu, td int64
	peak := store.Bucket{}
	for _, b := range series {
		tu, td = tu+b.Up, td+b.Down
		if b.Up+b.Down > peak.Up+peak.Down {
			peak = b
		}
	}
	prev, _ := s.an().TrafficBuckets(0, sp.prevFrom, sp.step, sp.off)
	var pu, pd int64
	for _, b := range prev {
		if b.T < sp.prevTo {
			pu, pd = pu+b.Up, pd+b.Down
		}
	}
	week, _ := s.an().TrafficByHourOfWeek(now.Unix()-28*86400, sp.off)
	out["traffic"] = map[string]any{
		"series": series, "total": map[string]int64{"up": tu, "down": td}, "prev": map[string]int64{"up": pu, "down": pd},
		"peak": peak, "week": week, "live": s.Mgr.Live(),
	}

	// ------------------------------------------------ users and devices
	users, _ := s.St.Users()
	byName := map[string]*store.User{}
	statuses := map[string]int{}
	expiring := map[string]int{"d1": 0, "d3": 0, "d7": 0, "d30": 0}
	var created, prevCreated int
	createdSeries := map[int64]int64{}
	nearLimit := 0
	for _, u := range users {
		byName[u.Name] = u
		st := u.Status(now.Unix())
		statuses[st]++
		if u.CreatedAt >= sp.from {
			created++
			createdSeries[bucketStart(u.CreatedAt, sp.step, sp.off)]++
		} else if u.CreatedAt >= sp.prevFrom {
			prevCreated++
		}
		if st == "active" && u.ExpireAt > now.Unix() {
			left := u.ExpireAt - now.Unix()
			for k, d := range map[string]int64{"d1": 1, "d3": 3, "d7": 7, "d30": 30} {
				if left <= d*86400 {
					expiring[k]++
				}
			}
		}
		if st == "active" && u.DataLimit > 0 && u.Used()*100 >= u.DataLimit*80 {
			nearLimit++
		}
	}
	createdList := []store.Count{}
	for t, n := range createdSeries {
		createdList = append(createdList, store.Count{T: t, N: n})
	}
	sort.Slice(createdList, func(i, j int) bool { return createdList[i].T < createdList[j].T })
	active, _ := s.an().ActiveUsers(sp.from, sp.step, sp.off)
	active = fillCounts(active, sp.from, sp.to, sp.step)
	activeN := s.an().DistinctUsers(sp.from, sp.to+1)
	prevActiveN := s.an().DistinctUsers(sp.prevFrom, sp.prevTo)
	top, _ := s.an().UserTotals(sp.from, 12)
	online := s.Mgr.OnlineUsers(60)
	devCounts := s.Mgr.DeviceCounts()
	devices, multi := 0, 0
	for _, n := range devCounts {
		devices += n
		if n > 1 {
			multi++
		}
	}
	out["users"] = map[string]any{
		"total": len(users), "statuses": statuses, "online": len(online), "devices": devices, "multiDevice": multi,
		"active": active, "activeCount": activeN, "prevActive": prevActiveN,
		"created": createdList, "createdCount": created, "prevCreated": prevCreated,
		"expiring": expiring, "nearLimit": nearLimit, "top": top,
	}

	// ------------------------------------------------ protocols
	inbounds, _ := s.St.Inbounds()
	nodes, _ := s.St.Nodes()
	nodeName := map[int64]string{0: ""}
	for _, n := range nodes {
		nodeName[n.ID] = n.Name
	}
	byInbound := map[string]store.ISPPart{}
	if parts, err := s.an().ISPBreakdown(sp.ispSince, store.ISPFilter{}, "inbound", 0); err == nil {
		for _, p := range parts {
			byInbound[p.Key] = p
		}
	}
	protos := []map[string]any{}
	for _, in := range inbounds {
		p := protocol.Get(in.Preset)
		name, group := in.Preset, ""
		if p != nil {
			name, group = p.Name, p.Group
		}
		part := byInbound[strconv.FormatInt(in.ID, 10)]
		rate := s.Mgr.InboundRate(in.ID)
		protos = append(protos, map[string]any{"id": in.ID, "preset": in.Preset, "name": name, "group": group, "remark": in.Remark,
			"port": in.Port, "node": in.NodeID, "nodeName": nodeName[in.NodeID], "enabled": in.Enabled,
			"bytes": part.Bytes, "users": part.Who, "lifetime": in.Up + in.Down, "rateUp": rate.Up, "rateDown": rate.Down})
	}
	sort.SliceStable(protos, func(i, j int) bool { return protos[i]["bytes"].(int64) > protos[j]["bytes"].(int64) })
	out["protocols"] = protos

	// ------------------------------------------------ servers and relays
	viaParts := map[string]store.ISPPart{}
	if parts, err := s.an().ISPBreakdown(sp.ispSince, store.ISPFilter{}, "via", 0); err == nil {
		for _, p := range parts {
			viaParts[p.Key] = p
		}
	}
	serverBytes := map[int64]int64{}
	serverUsers := map[int64]int64{}
	for _, in := range inbounds {
		part := byInbound[strconv.FormatInt(in.ID, 10)]
		serverBytes[in.NodeID] += part.Bytes
		serverUsers[in.NodeID] = max(serverUsers[in.NodeID], part.Who)
	}
	sys := s.Sys.Get()
	var liveUp, liveDown int64
	if l := s.Mgr.Live(); len(l) > 0 {
		liveUp, liveDown = l[len(l)-1].Up, l[len(l)-1].Down
	}
	servers := []map[string]any{{"id": 0, "name": s.serverName(), "cc": s.ccOf(0), "kind": "local", "online": true, "bytes": serverBytes[0],
		"users": serverUsers[0], "rateUp": liveUp, "rateDown": liveDown, "cpu": sys.CPU, "mem": pct(sys.MemUsed, sys.MemTotal), "inbounds": countInbounds(inbounds, 0)}}
	for _, n := range nodes {
		v := s.viewNode(n, inbounds)
		kind := "server"
		bytesN, usersN := serverBytes[n.ID], serverUsers[n.ID]
		if n.IsRelay() {
			kind = "relay"
			if n.IsBridge() {
				kind = "bridge"
			}
			part := viaParts[strconv.FormatInt(n.ID, 10)]
			bytesN, usersN = part.Bytes, part.Who
		}
		row := map[string]any{"id": n.ID, "name": n.Name, "kind": kind, "online": v.Online, "enabled": n.Enabled, "bytes": bytesN,
			"users": usersN, "rateUp": v.RateUp, "rateDown": v.RateDown, "inbounds": v.Inbounds, "target": n.RelayTarget, "targetName": v.TargetName, "cc": v.CC}
		if v.Status != nil {
			row["cpu"] = v.Status.CPU
			if v.Status.MemTotal > 0 {
				row["mem"] = float64(v.Status.MemUsed) * 100 / float64(v.Status.MemTotal)
			}
			if v.Status.Bridge != nil {
				row["carriers"] = v.Status.Bridge.Carriers
			}
		}
		servers = append(servers, row)
	}
	out["servers"] = servers

	// ------------------------------------------------ operators and countries
	orgs, _ := s.St.ISPOrgs()
	ops := []map[string]any{}
	if parts, err := s.an().ISPBreakdown(sp.ispSince, store.ISPFilter{}, "asn", 40); err == nil {
		for _, p := range parts {
			asn, _ := strconv.ParseUint(p.Key, 10, 32)
			o := orgs[uint32(asn)]
			ops = append(ops, map[string]any{"asn": asn, "org": o[0], "cc": firstNonEmpty(p.CC, o[1]), "bytes": p.Bytes, "users": p.Who})
		}
	}
	out["operators"] = ops
	countries, _ := s.an().ISPBreakdown(sp.ispSince, store.ISPFilter{}, "cc", 40)
	out["countries"] = countries
	ispDays, _ := s.an().ISPBreakdown(sp.ispSince, store.ISPFilter{}, "day", 0)
	out["ispDays"] = ispDays
	out["devicesNow"] = s.devicesNow()

	// ------------------------------------------------ sales
	out["sales"] = s.salesStats(sp)

	// ------------------------------------------------ security and filtering
	events, _ := s.an().EventCounts(sp.from, sp.off, "")
	failed, _ := s.an().EventCounts(sp.from, sp.off, "failed sign-in")
	prevFailed, _ := s.an().EventCounts(sp.prevFrom, sp.off, "failed sign-in")
	failedN, prevFailedN := int64(0), int64(0)
	for _, e := range failed {
		failedN += e.N
	}
	for _, e := range prevFailed {
		if e.T < sp.prevTo {
			prevFailedN += e.N
		}
	}
	hits := notice.HitsSnapshot()
	hitDays := []notice.HitDay{}
	hitTotals := map[string]int64{}
	for _, d := range hits.Days {
		if d.Day >= sp.ispSince {
			hitDays = append(hitDays, d)
			k := d.Kind
			if strings.HasPrefix(k, "warning:") {
				k = "warning"
			}
			hitTotals[k] += d.N
		}
	}
	if len(hits.Hosts) > 20 {
		hits.Hosts = hits.Hosts[:20]
	}
	recentFails, _ := s.an().EventsSince(sp.from, "auth", "failed sign-in", 30)
	out["security"] = map[string]any{
		"events": events, "failed": failed, "failedCount": failedN, "prevFailed": prevFailedN, "recentFails": recentFails,
		"hits": hitDays, "hitTotals": hitTotals, "hosts": hits.Hosts, "filter": s.filterSummary(),
	}

	// ------------------------------------------------ health and the machine
	out["health"] = s.healthView()
	out["system"] = map[string]any{"now": sys, "history": s.Sys.History(), "cores": s.Mgr.CoreStatuses()}
	writeJSON(w, 200, out)
}

func countInbounds(list []*store.Inbound, node int64) int {
	n := 0
	for _, in := range list {
		if in.NodeID == node {
			n++
		}
	}
	return n
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// devicesNow sorts the devices seen in the last five minutes by country,
// operator, protocol and server.
func (s *Server) devicesNow() map[string]any {
	type kv struct {
		Key   string `json:"key"`
		Label string `json:"label,omitempty"`
		CC    string `json:"cc,omitempty"`
		N     int    `json:"n"`
	}
	cc, op, in, via := map[string]int{}, map[string]*kv{}, map[string]int{}, map[string]int{}
	own := s.ownAddrs()
	list := s.Mgr.AllDevices()
	if len(list) > 5000 {
		list = list[:5000]
	}
	for _, d := range list {
		ip := net.ParseIP(d.IP)
		if ip == nil || own[d.IP] {
			continue
		}
		w := s.locate(ip)
		if w.Place != nil {
			cc[w.Place.CC]++
		}
		if w.Net != nil && w.Net.ASN > 0 {
			k := strconv.FormatUint(uint64(w.Net.ASN), 10)
			if op[k] == nil {
				op[k] = &kv{Key: k, Label: w.Net.Org}
				if w.Place != nil {
					op[k].CC = w.Place.CC
				}
			}
			op[k].N++
		}
		for _, id := range d.Inbounds {
			in[strconv.FormatInt(id, 10)]++
		}
		if d.Relay != 0 {
			via["relay:"+strconv.FormatInt(d.Relay, 10)]++
		}
		for _, v := range d.Via {
			via[strconv.FormatInt(v, 10)]++
		}
	}
	flat := func(m map[string]int) []kv {
		out := []kv{}
		for k, n := range m {
			out = append(out, kv{Key: k, N: n})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N })
		return out
	}
	ops := []kv{}
	for _, v := range op {
		ops = append(ops, *v)
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].N > ops[j].N })
	if len(ops) > 20 {
		ops = ops[:20]
	}
	return map[string]any{"total": len(list), "countries": flat(cc), "operators": ops, "protocols": flat(in), "servers": flat(via)}
}

// filterSummary is what Filtering & safety has turned on, for the security tab.
func (s *Server) filterSummary() map[string]any {
	set := routing.Load(s.St)
	return map[string]any{
		"guard": set.Guard.On, "guardLists": len(set.Guard.Lists), "guardDomains": len(set.Guard.Domains), "strict": set.Guard.Strict,
		"kids": set.Kids.On, "notice": set.Notice, "blockLists": len(set.Block), "blockDomains": len(set.BlockDomains),
		"blockIPs": len(set.BlockIPs), "ended": set.Ended.On, "ads": set.BlockAds, "adult": set.BlockAdult,
	}
}

type moneyBucket struct {
	T      int64 `json:"t"`
	Amount int64 `json:"amount"`
	Count  int64 `json:"count"`
}

type moneyPart struct {
	Key    string `json:"key"`
	Label  string `json:"label,omitempty"`
	Amount int64  `json:"amount"`
	Count  int64  `json:"count"`
}

func (s *Server) salesStats(sp analyticsSpan) map[string]any {
	set := billing.LoadSettings(s.St)
	orders, _ := s.an().OrdersSince(sp.prevFrom)
	series := map[int64]*moneyBucket{}
	plans, methods, kinds := map[string]*moneyPart{}, map[string]*moneyPart{}, map[string]*moneyPart{}
	statuses := map[string]int{}
	var total, count, prevTotal, prevCount, open int64
	add := func(m map[string]*moneyPart, k, label string, amt int64) {
		if m[k] == nil {
			m[k] = &moneyPart{Key: k, Label: label}
		}
		m[k].Amount += amt
		m[k].Count++
	}
	buyers := map[string]bool{}
	base := set.CurrencyCode
	others := map[string]*moneyPart{} // money in the shop's other currencies, kept apart
	for _, o := range orders {
		if o.CreatedAt >= sp.from {
			statuses[o.Status]++
			if o.Status == store.OrderPending || o.Status == store.OrderReview {
				open++
			}
		}
		if o.Status != store.OrderPaid || o.PaidAt == 0 {
			continue
		}
		if o.Currency != "" && o.Currency != base {
			if o.PaidAt >= sp.from {
				add(others, o.Currency, "", o.Amount)
			}
			continue
		}
		switch {
		case o.PaidAt >= sp.from:
			total += o.Amount
			count++
			b := bucketStart(o.PaidAt, max(sp.step, 86400), sp.off)
			if series[b] == nil {
				series[b] = &moneyBucket{T: b}
			}
			series[b].Amount += o.Amount
			series[b].Count++
			add(plans, strconv.FormatInt(o.PlanID, 10), o.PlanName, o.Amount)
			add(methods, o.Method, "", o.Amount)
			add(kinds, o.Kind, "", o.Amount)
			if o.Contact != "" {
				buyers[o.Contact] = true
			} else if o.UserID != 0 {
				buyers["u"+strconv.FormatInt(o.UserID, 10)] = true
			}
		case o.PaidAt >= sp.prevFrom && o.PaidAt < sp.prevTo:
			prevTotal += o.Amount
			prevCount++
		}
	}
	flatM := func(m map[string]*moneyPart) []moneyPart {
		out := []moneyPart{}
		for _, v := range m {
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Amount > out[j].Amount })
		return out
	}
	list := []moneyBucket{}
	for _, b := range series {
		list = append(list, *b)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].T < list[j].T })
	return map[string]any{"currency": set.Currency, "currencyCode": base, "others": flatM(others), "series": list, "total": total, "count": count, "prevTotal": prevTotal,
		"prevCount": prevCount, "open": open, "buyers": len(buyers), "byPlan": flatM(plans), "byMethod": flatM(methods),
		"byKind": flatM(kinds), "statuses": statuses}
}

// ---------------------------------------------------------------- drill-down

func (s *Server) analyticsDrill(w http.ResponseWriter, r *http.Request) {
	sp := spanOf(r)
	q := r.URL.Query()
	dim, key := q.Get("dim"), strings.TrimSpace(q.Get("key"))
	inbounds, _ := s.St.Inbounds()
	nodes, _ := s.St.Nodes()
	users, _ := s.St.Users()
	userID := map[string]int64{}
	for _, u := range users {
		userID[u.Name] = u.ID
	}
	var f store.ISPFilter
	out := map[string]any{"dim": dim, "key": key, "range": sp.name, "from": sp.from, "step": sp.step}
	switch dim {
	case "protocol":
		id, _ := strconv.ParseInt(key, 10, 64)
		in, err := s.St.InboundByID(id)
		if err != nil {
			fail(w, 404, "no such protocol")
			return
		}
		f.Inbound = id
		name := in.Preset
		if p := protocol.Get(in.Preset); p != nil {
			name = p.Name
		}
		out["title"], out["sub"] = name, in.Remark
		out["port"] = in.Port
	case "server":
		id, _ := strconv.ParseInt(key, 10, 64)
		out["title"] = s.serverName()
		if id != 0 {
			n, err := s.St.NodeByID(id)
			if err != nil {
				fail(w, 404, "no such server")
				return
			}
			out["title"] = n.Name
			if n.IsRelay() {
				f.Via = id
				out["relay"] = true
				break
			}
		}
		for _, in := range inbounds {
			if in.NodeID == id {
				f.Inbounds = append(f.Inbounds, in.ID)
			}
		}
		if len(f.Inbounds) == 0 {
			f.Inbounds = []int64{-1}
		}
	case "operator":
		asn, err := strconv.ParseUint(key, 10, 32)
		if err != nil || asn == 0 {
			fail(w, 400, "bad operator")
			return
		}
		f.ASN = uint32(asn)
		orgs, _ := s.St.ISPOrgs()
		out["title"], out["cc"] = orgs[uint32(asn)][0], orgs[uint32(asn)][1]
	case "country":
		if len(key) != 2 {
			fail(w, 400, "bad country")
			return
		}
		f.CC = strings.ToUpper(key)
		out["title"] = f.CC
	case "user":
		id, _ := strconv.ParseInt(key, 10, 64)
		u, err := s.St.UserByID(id)
		if err != nil {
			fail(w, 404, "no such user")
			return
		}
		f.Who = "u:" + u.Name
		out["title"] = u.Name
		series, _ := s.an().TrafficBuckets(u.ID, sp.from, sp.step, sp.off)
		out["traffic"] = fillBuckets(series, sp.from, sp.to, sp.step)
		out["user"] = s.view(r, u, s.Mgr.OnlineUsers(60))
	case "plan":
		s.drillPlan(w, sp, key, out)
		return
	default:
		fail(w, 400, "unknown dimension")
		return
	}
	days, _ := s.an().ISPBreakdown(sp.ispSince, f, "day", 0)
	out["days"] = days
	label := func(parts []store.ISPPart, kind string) []map[string]any {
		res := []map[string]any{}
		for _, p := range parts {
			row := map[string]any{"key": p.Key, "bytes": p.Bytes, "users": p.Who, "cc": p.CC}
			switch kind {
			case "inbound":
				id, _ := strconv.ParseInt(p.Key, 10, 64)
				for _, in := range inbounds {
					if in.ID == id {
						name := in.Preset
						if pr := protocol.Get(in.Preset); pr != nil {
							name = pr.Name
							row["group"] = pr.Group
						}
						row["label"], row["port"], row["remark"] = name, in.Port, in.Remark
					}
				}
			case "via":
				id, _ := strconv.ParseInt(p.Key, 10, 64)
				row["label"] = ""
				for _, n := range nodes {
					if n.ID == id {
						row["label"] = n.Name
					}
				}
			case "who":
				name := strings.TrimPrefix(p.Key, "u:")
				row["label"], row["id"] = name, userID[name]
			}
			res = append(res, row)
		}
		return res
	}
	parts := map[string]any{}
	if dim != "protocol" {
		l, _ := s.an().ISPBreakdown(sp.ispSince, f, "inbound", 12)
		parts["protocols"] = label(l, "inbound")
	}
	if dim != "operator" {
		l, _ := s.an().ISPBreakdown(sp.ispSince, f, "asn", 12)
		orgs, _ := s.St.ISPOrgs()
		rows := label(l, "asn")
		for _, row := range rows {
			asn, _ := strconv.ParseUint(row["key"].(string), 10, 32)
			row["label"] = orgs[uint32(asn)][0]
		}
		parts["operators"] = rows
	}
	if dim != "country" {
		l, _ := s.an().ISPBreakdown(sp.ispSince, f, "cc", 12)
		parts["countries"] = label(l, "cc")
	}
	if dim != "user" {
		l, _ := s.an().ISPBreakdown(sp.ispSince, f, "who", 12)
		parts["users"] = label(l, "who")
	}
	if dim != "server" || out["relay"] == nil {
		l, _ := s.an().ISPBreakdown(sp.ispSince, f, "via", 8)
		parts["relays"] = label(l, "via")
	}
	out["parts"] = parts
	writeJSON(w, 200, out)
}

func (s *Server) drillPlan(w http.ResponseWriter, sp analyticsSpan, key string, out map[string]any) {
	id, _ := strconv.ParseInt(key, 10, 64)
	orders, _ := s.an().OrdersSince(sp.from)
	base := billing.LoadSettings(s.St).CurrencyCode // the sums are in the shop's own currency
	series := map[int64]*moneyBucket{}
	methods := map[string]*moneyPart{}
	var total, count int64
	recent := []*store.Order{}
	for _, o := range orders {
		if o.PlanID != id {
			continue
		}
		if out["title"] == nil || out["title"] == "" {
			out["title"] = o.PlanName
		}
		if len(recent) < 20 {
			recent = append(recent, o)
		}
		if o.Status != store.OrderPaid || o.PaidAt < sp.from || o.Currency != "" && o.Currency != base {
			continue
		}
		total += o.Amount
		count++
		b := bucketStart(o.PaidAt, max(sp.step, 86400), sp.off)
		if series[b] == nil {
			series[b] = &moneyBucket{T: b}
		}
		series[b].Amount += o.Amount
		series[b].Count++
		if methods[o.Method] == nil {
			methods[o.Method] = &moneyPart{Key: o.Method}
		}
		methods[o.Method].Amount += o.Amount
		methods[o.Method].Count++
	}
	if p, err := s.St.PlanByID(id); err == nil {
		out["title"], out["plan"] = p.Name, p
	}
	list := []moneyBucket{}
	for _, b := range series {
		list = append(list, *b)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].T < list[j].T })
	ml := []moneyPart{}
	for _, m := range methods {
		ml = append(ml, *m)
	}
	sort.Slice(ml, func(i, j int) bool { return ml[i].Amount > ml[j].Amount })
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	out["money"], out["total"], out["count"], out["methods"], out["orders"] = list, total, count, ml, recent
	out["currency"], out["currencyCode"] = billing.LoadSettings(s.St).Currency, base
	writeJSON(w, 200, out)
}

// ---------------------------------------------------------------- live

// analyticsLive is the cheap, frequent part: rates right now.
func (s *Server) analyticsLive(w http.ResponseWriter, r *http.Request) {
	inbounds, _ := s.St.Inbounds()
	rates := map[string]any{}
	for _, in := range inbounds {
		rt := s.Mgr.InboundRate(in.ID)
		if rt.Up != 0 || rt.Down != 0 {
			rates[strconv.FormatInt(in.ID, 10)] = rt
		}
	}
	nodes, _ := s.St.Nodes()
	nodeRates := map[string]any{}
	for _, n := range nodes {
		l := s.hub().snapshot(n.ID)
		nodeRates[strconv.FormatInt(n.ID, 10)] = map[string]any{"up": l.RateUp, "down": l.RateDown}
	}
	devices := 0
	for _, n := range s.Mgr.DeviceCounts() {
		devices += n
	}
	writeJSON(w, 200, map[string]any{"t": time.Now().Unix(), "live": s.Mgr.Live(), "inbounds": rates, "nodes": nodeRates,
		"online": len(s.Mgr.OnlineUsers(60)), "devices": devices, "system": s.Sys.Get()})
}

// ---------------------------------------------------------------- page hits kept

const hitsSetting = "notice_hits"

// RunAnalytics keeps the notice pages' view counts across restarts: loads
// them at start, saves them every two minutes while they change.
func (s *Server) RunAnalytics(stop <-chan struct{}) {
	if raw := s.St.GetSetting(hitsSetting, ""); raw != "" {
		var h notice.Hits
		if json.Unmarshal([]byte(raw), &h) == nil {
			notice.LoadHits(h)
		}
	}
	save := func() {
		if h, ok := notice.TakeHitsIfChanged(); ok {
			if b, err := json.Marshal(h); err == nil {
				s.St.SetSetting(hitsSetting, string(b))
			}
		}
	}
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			save()
			return
		case <-t.C:
			save()
		}
	}
}

func pct(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}

// fillBuckets returns one bucket for every step from `from` to `to` (missing
// ones as zero), so a chart's time axis has no holes.
func fillBuckets(in []store.Bucket, from, to, step int64) []store.Bucket {
	have := make(map[int64]store.Bucket, len(in))
	for _, b := range in {
		have[b.T] = b
	}
	out := make([]store.Bucket, 0, (to-from)/step+1)
	for t := from; t <= to; t += step {
		b, ok := have[t]
		if !ok {
			b = store.Bucket{T: t}
		}
		out = append(out, b)
	}
	return out
}

// fillCounts is fillBuckets for counts.
func fillCounts(in []store.Count, from, to, step int64) []store.Count {
	have := make(map[int64]int64, len(in))
	for _, c := range in {
		have[c.T] = c.N
	}
	out := make([]store.Count, 0, (to-from)/step+1)
	for t := from; t <= to; t += step {
		out = append(out, store.Count{T: t, N: have[t]})
	}
	return out
}

// an is where the Analytics answers read their numbers: the source set on the
// server, else the store.
func (s *Server) an() analytics.Source {
	if s.Analytics != nil {
		return s.Analytics
	}
	return s.St
}
