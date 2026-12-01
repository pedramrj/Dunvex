//go:build devseed

package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	mrand "math/rand"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/store"
)

// seedHistory fills an empty panel with three months of lifelike history for
// screenshots and demos: users, hourly traffic, operator and protocol stats,
// sales, sign-in events and notice-page views. Built only with -tags devseed
// and run only with DUNVEX_DEV_SEED=1; never part of a release. It runs once:
// a panel that already has users is left alone.
func seedHistory(s *Server) {
	seedNoticeHits(s)
	if n, _ := s.St.Users(); len(n) > 0 {
		return
	}
	rng := mrand.New(mrand.NewSource(42))
	now := time.Now()
	hex8 := func() string { b := make([]byte, 8); rand.Read(b); return hex.EncodeToString(b) }
	uuid := func() string {
		b := make([]byte, 16)
		rand.Read(b)
		return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	}

	// protocols on this server, and two more servers
	type proto struct {
		preset, remark string
		port           int
		weight         float64
	}
	protos := []proto{
		{"vless-reality-vision", "Main", 2443, 0.34}, {"hysteria2", "Fast", 4444, 0.18}, {"vless-ws-tls", "CDN", 2087, 0.14},
		{"vless-reality-xhttp", "", 8443, 0.12}, {"tuic", "", 4445, 0.07}, {"trojan-reality", "", 2096, 0.06},
		{"shadowsocks-2022", "Backup", 8388, 0.05}, {"anytls", "", 4447, 0.04},
	}
	var ins []*store.Inbound
	for _, p := range protos {
		in := &store.Inbound{Preset: p.preset, Remark: p.remark, Port: p.port, Enabled: true, Params: map[string]any{}, CreatedAt: now.Add(-100 * 24 * time.Hour).Unix()}
		if err := s.St.CreateInbound(in); err == nil {
			ins = append(ins, in)
		}
	}
	for i, name := range []string{"Frankfurt", "Helsinki"} {
		n := &store.Node{Name: name, Address: fmt.Sprintf("198.51.100.%d", 20+i), AgentPort: 62050, Fingerprint: hex8() + hex8(), Enabled: true,
			Role: store.RoleServer, CreatedAt: now.Add(-80 * 24 * time.Hour).Unix()}
		if err := s.St.CreateNode(n); err == nil {
			in := &store.Inbound{Preset: "vless-reality-vision", Remark: name, Port: 443, Enabled: true, Params: map[string]any{}, NodeID: n.ID, CreatedAt: n.CreatedAt}
			if s.St.CreateInbound(in) == nil {
				ins = append(ins, in)
				protos = append(protos, proto{in.Preset, name, 443, 0.09 - float64(i)*0.03})
			}
		}
	}
	if len(ins) == 0 {
		return
	}

	// users: the devices the engine seed shows first, then more
	names := []string{"taraneh", "kaveh-android", "parisa", "sara-iphone", "farhad", "behnam-mac", "office-1", "yasaman", "arash-tv",
		"negar", "dariush", "family-pack", "reza", "shirin", "omid", "mina", "pouya", "elham", "kian", "nazanin", "babak", "leila",
		"amir-laptop", "hoda", "sina", "roya", "nima", "mahsa", "ali-desk", "zahra", "hamed", "golnaz", "bijan", "ladan", "soroush",
		"atena", "peyman", "maryam", "kourosh", "niloufar", "office-2", "office-3", "trial-1", "trial-2", "trial-3", "vip-arman",
		"vip-sahar", "sepideh", "farzad", "tina"}
	type seedUser struct {
		u      *store.User
		weight float64
		from   int64 // first hour with traffic
	}
	var users []seedUser
	gb := int64(1 << 30)
	for i, name := range names {
		created := now.Add(-time.Duration(rng.Intn(88)+1) * 24 * time.Hour).Add(-time.Duration(rng.Intn(24)) * time.Hour)
		if i < 15 {
			created = now.Add(-time.Duration(60+rng.Intn(30)) * 24 * time.Hour)
		}
		limit := []int64{30, 50, 50, 100, 100, 200, 0}[rng.Intn(7)] * gb
		days := []int{30, 30, 30, 60, 90}[rng.Intn(5)]
		exp := now.Add(time.Duration(rng.Intn(days+10)-8) * 24 * time.Hour).Unix()
		tags := []string{}
		switch {
		case i%9 == 0:
			tags = append(tags, "vip")
		case i%7 == 0:
			tags = append(tags, "family")
		case strings.HasPrefix(name, "trial"):
			tags = append(tags, "trial")
			limit, exp = 2*gb, now.Add(time.Duration(rng.Intn(3)-1)*24*time.Hour).Unix()
		}
		u := &store.User{Name: name, UUID: uuid(), Password: hex8(), SubToken: hex8() + hex8(), Enabled: i != 37, DataLimit: limit,
			ExpireAt: exp, DurationDays: days, ResetPeriod: "none", InboundIDs: []int64{}, CreatedAt: created.Unix(), Tags: tags,
			IPLimit: []int{0, 2, 3}[rng.Intn(3)]}
		if err := s.St.CreateUser(u); err != nil {
			continue
		}
		users = append(users, seedUser{u, 0.3 + rng.Float64()*1.7*float64(1+i%3), created.Unix() / 3600})
	}

	// hourly traffic: a daily rhythm (quiet at dawn, peak at night Tehran time),
	// weekends a little busier, slow growth over the months
	tx, err := s.St.DB.Begin()
	if err != nil {
		return
	}
	startHour := now.Add(-90*24*time.Hour).Unix() / 3600
	endHour := now.Unix() / 3600
	used := map[int64][2]int64{}
	for h := startHour; h <= endHour; h++ {
		local := time.Unix(h*3600, 0).UTC().Add(210 * time.Minute)
		hr := float64(local.Hour())
		rhythm := 0.25 + 0.75*math.Pow(math.Max(0, math.Sin((hr-7)/24*2*math.Pi)), 1.4) + 0.35*math.Exp(-math.Pow(hr-22, 2)/6)
		if local.Weekday() == time.Thursday || local.Weekday() == time.Friday {
			rhythm *= 1.18
		}
		growth := 0.6 + 0.4*float64(h-startHour)/float64(endHour-startHour+1)
		for _, su := range users {
			if h < su.from || rng.Float64() < 0.35 {
				continue
			}
			down := int64(su.weight * rhythm * growth * (40 + rng.Float64()*160) * float64(1<<20))
			up := down / int64(6+rng.Intn(6))
			tx.Exec(`INSERT INTO usage(user_id,hour,up,down) VALUES(?,?,?,?)`, su.u.ID, h, up, down)
			x := used[su.u.ID]
			used[su.u.ID] = [2]int64{x[0] + up, x[1] + down}
		}
	}
	for id, x := range used {
		tx.Exec(`UPDATE users SET lifetime_used=?, used_up=?, used_down=?, last_online_at=? WHERE id=?`, x[0]+x[1], x[0]/3, x[1]/3, now.Unix()-int64(rng.Intn(4000)), id)
	}

	// operators and protocols by day
	type op struct {
		asn    uint32
		org    string
		cc     string
		weight float64
	}
	ops := []op{
		{44244, "MTN Irancell", "IR", 0.31}, {197207, "Mobile Communication Company of Iran PLC", "IR", 0.24},
		{58224, "Iran Telecommunication Company PJS", "IR", 0.14}, {57218, "Rightel Communication Service Company PJS", "IR", 0.06},
		{31549, "Shatel", "IR", 0.06}, {16322, "Pars Online PJS", "IR", 0.04}, {43754, "Asiatech Data Transmission company", "IR", 0.04},
		{50810, "Mobinnet", "IR", 0.03}, {3320, "Deutsche Telekom AG", "DE", 0.03}, {7922, "Comcast Cable Communications, LLC", "US", 0.02},
		{9121, "Turk Telekom", "TR", 0.02}, {5384, "Emirates Telecommunications Group Company PJSC", "AE", 0.01},
	}
	for _, o := range ops {
		tx.Exec(`INSERT INTO isp_orgs(asn,org,cc) VALUES(?,?,?) ON CONFLICT(asn) DO UPDATE SET org=excluded.org, cc=excluded.cc`, o.asn, o.org, o.cc)
	}
	var relayID int64
	for _, n := range mustNodes(s) {
		if n.IsRelay() {
			relayID = n.ID
		}
	}
	today := now.Unix() / 86400
	for d := today - 89; d <= today; d++ {
		for ui, su := range users {
			if d*24 < su.from || rng.Float64() < 0.3 {
				continue
			}
			o := ops[(ui*7+int(d%3))%len(ops)]
			if ui%5 == 0 {
				o = ops[ui%3]
			}
			pi := (ui + int(d%2)) % len(ins)
			via := int64(0)
			if relayID != 0 && ins[pi].NodeID == 0 && ui%6 == 1 {
				via = relayID
			}
			b := int64(su.weight * protos[pi].weight * 6 * (0.6 + rng.Float64()) * float64(gb) * o.weight * 3)
			tx.Exec(`INSERT INTO isp_usage(day,asn,cc,inbound_id,via,who,bytes) VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(day,asn,cc,inbound_id,via,who) DO UPDATE SET bytes=bytes+excluded.bytes`,
				d, o.asn, o.cc, ins[pi].ID, via, "u:"+su.u.Name, b)
		}
	}

	// sign-in events: the owner every few days, failures now and then
	ips := []string{"5.120.44.17", "185.220.101.4", "45.95.147.12", "91.98.30.2", "103.152.36.8"}
	for d := 0; d < 90; d++ {
		at := now.Add(-time.Duration(d)*24*time.Hour - time.Duration(rng.Intn(20))*time.Hour).Unix()
		if d%2 == 0 {
			tx.Exec(`INSERT INTO events(at,kind,message) VALUES(?,?,?)`, at, "auth", "admin admin signed in from 5.120.44.17")
		}
		for k := 0; k < rng.Intn(6); k++ {
			who := []string{"admin", "root", "test", "administrator"}[rng.Intn(4)]
			tx.Exec(`INSERT INTO events(at,kind,message) VALUES(?,?,?)`, at-int64(k*91), "auth",
				fmt.Sprintf("failed sign-in for %q from %s (wrong password)", who, ips[1+rng.Intn(len(ips)-1)]))
		}
		if d%9 == 3 {
			tx.Exec(`INSERT INTO events(at,kind,message) VALUES(?,?,?)`, at, "user", fmt.Sprintf("%s used 4 devices at once (limit 3) and is paused for 10 minutes", names[rng.Intn(len(names))]))
		}
	}
	tx.Commit()

	// plans and paid orders
	var plans []*store.Plan
	for i, p := range []struct {
		name  string
		price int64
		gb    int64
		days  int
	}{{"Bronze · 30 GB", 150_000, 30, 30}, {"Silver · 60 GB", 250_000, 60, 30}, {"Gold · 120 GB", 420_000, 120, 30}, {"Family · 300 GB", 890_000, 300, 60}} {
		pl := &store.Plan{Name: p.name, Price: p.price, DataLimit: p.gb * gb, Days: p.days, Enabled: true, Sort: i, InboundIDs: []int64{}}
		if s.St.SavePlan(pl) == nil {
			plans = append(plans, pl)
		}
	}
	if len(plans) > 0 {
		methods := []string{store.PayCard, store.PayCard, store.PayZarinpal, store.PayUSDT, store.PayManual}
		for d := 89; d >= 0; d-- {
			for k := 0; k < rng.Intn(4)+int(float64(90-d)/40); k++ {
				pl := plans[[]int{0, 0, 1, 1, 1, 2, 2, 3}[rng.Intn(8)]]
				at := now.Add(-time.Duration(d)*24*time.Hour - time.Duration(rng.Intn(23))*time.Hour)
				st := store.OrderPaid
				switch r := rng.Intn(20); {
				case r == 0:
					st = store.OrderRejected
				case r == 1:
					st = store.OrderExpired
				case r == 2 && d < 2:
					st = store.OrderReview
				}
				kind := store.OrderRenew
				if rng.Intn(3) == 0 {
					kind = store.OrderNew
				}
				o := &store.Order{Code: hex8()[:6], Token: hex8() + hex8(), Kind: kind, PlanID: pl.ID, PlanName: pl.Name, Amount: pl.Price,
					Method: methods[rng.Intn(len(methods))], Status: st, Contact: fmt.Sprintf("@buyer%d", rng.Intn(70)), CreatedAt: at.Unix()}
				if st == store.OrderPaid {
					o.PaidAt, o.DoneAt = at.Unix()+int64(rng.Intn(3000)), at.Unix()+3000
				}
				s.St.CreateOrder(o)
			}
		}
	}

}

// seedNoticeHits fills the notice pages' view counts once (kept in a setting
// from then on).
func seedNoticeHits(s *Server) {
	if s.St.GetSetting(hitsSetting, "") == "" && len(notice.HitsSnapshot().Days) == 0 {
		rng := mrand.New(mrand.NewSource(7))
		today := time.Now().Unix() / 86400
		var h notice.Hits
		for d := today - 89; d <= today; d++ {
			h.Days = append(h.Days,
				notice.HitDay{Day: d, Kind: "blocked", N: int64(20 + rng.Intn(60))},
				notice.HitDay{Day: d, Kind: "warning:threats", N: int64(rng.Intn(14))},
				notice.HitDay{Day: d, Kind: "warning:fake", N: int64(rng.Intn(6))},
				notice.HitDay{Day: d, Kind: "ended", N: int64(rng.Intn(25))},
				notice.HitDay{Day: d, Kind: "proceed", N: int64(rng.Intn(3))})
		}
		for i, host := range []string{"ads.doubleclick.net", "bet-casino.example", "free-crypto-gift.example", "login-verify-bank.example",
			"tracker.example-analytics.io", "adult.example", "torrent-tracker.example", "shop-discount-90.example"} {
			kind := "blocked"
			if i == 2 || i == 3 || i == 7 {
				kind = "warning:threats"
			}
			h.Hosts = append(h.Hosts, notice.HostHit{Host: host, Kind: kind, N: int64(900/(i+1) + rng.Intn(40))})
		}
		notice.LoadHits(h)
	}
}
