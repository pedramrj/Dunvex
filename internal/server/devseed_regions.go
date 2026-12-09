//go:build devseed

package server

// The demo's countries: the panel serves Iran, China, Russia and Turkey; a
// few users and a relay stand outside Iran, and OONI's view is on with sample
// counts. Built only with -tags devseed and run only with DUNVEX_DEV_SEED=1;
// never part of a release. The demo never reaches OONI: its API address
// points nowhere, and the sample counts are kept fresh instead.

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net"
	"time"

	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

func init() {
	ooniBase, ooniPause = "http://127.0.0.1:1", 0
}

// seedMoscow is the sample relay in Russia.
const seedMoscow = "Moscow"

// seedRegions sets the countries up once, then keeps the sample relay in
// Russia alive and OONI's sample counts fresh (call it every few seconds).
func seedRegions(s *Server) {
	const key = "dev_seed_regions_v1"
	if s.St.GetSetting(key, "") == "" {
		seedRegionsOnce(s)
		s.St.SetSetting(key, fmt.Sprint(time.Now().Unix()))
	}
	for _, n := range mustNodes(s) {
		if n.Name == seedMoscow && n.IsRelay() {
			s.hub().setSeedRelay(n.ID)
		}
	}
	s.seedOONI()
}

func seedRegionsOnce(s *Server) {
	now := time.Now()
	if s.St.GetSetting(regions.ServedKey, "") == "" {
		s.St.SetSetting(regions.ServedKey, "IR,CN,RU,TR")
		s.St.SetSetting(regions.DefaultKey, "IR")
	}
	tags, _ := json.Marshal(map[string]string{"cn-office": "CN"})
	s.St.SetSetting(regions.TagsKey, string(tags))
	s.St.SetSetting(ooniOnSetting, "true")

	// users outside Iran: one the owner placed, one by a tag, two found by
	// where they fetched their subscriptions from
	gb := int64(1 << 30)
	for _, c := range []struct {
		name, region, seen string
		tags               []string
	}{{"ivan", "RU", "", nil}, {"andrei", "", "RU", nil}, {"mei", "", "", []string{"cn-office"}}, {"elif", "", "TR", nil}} {
		if u, _ := s.St.UserByName(c.name); u != nil {
			continue
		}
		tags := c.tags
		if tags == nil {
			tags = []string{}
		}
		u := &store.User{Name: c.name, UUID: util.UUID(), Password: util.RandomString(12), SubToken: util.RandomString(24), Enabled: true,
			DataLimit: 50 * gb, ExpireAt: now.Add(21 * 24 * time.Hour).Unix(), DurationDays: 30, ResetPeriod: "none", InboundIDs: []int64{},
			CreatedAt: now.Add(-9 * 24 * time.Hour).Unix(), Tags: tags, Region: c.region, RegionSeen: c.seen}
		s.St.CreateUser(u)
	}
	if u, _ := s.St.UserByName("dariush"); u != nil { // his phone is on a Turkish network
		s.St.SetUserRegionSeen(u.ID, "TR")
	}

	// their operators this fortnight, so the IP wear splits by country
	inbounds, _ := s.St.Inbounds()
	var ids []int64
	for _, in := range inbounds {
		if in.NodeID == 0 && in.Enabled {
			ids = append(ids, in.ID)
		}
	}
	ops := []struct {
		asn      uint32
		org, cc  string
		who      string
		gbPerDay int64
	}{
		{12389, "PJSC Rostelecom", "RU", "u:ivan", 2}, {8359, "MTS PJSC", "RU", "u:andrei", 1},
		{4134, "Chinanet", "CN", "u:mei", 1}, {9121, "Turk Telekom", "TR", "u:elif", 1},
	}
	today := now.Unix() / 86400
	for _, o := range ops {
		s.St.DB.Exec(`INSERT INTO isp_orgs(asn,org,cc) VALUES(?,?,?) ON CONFLICT(asn) DO UPDATE SET org=excluded.org, cc=excluded.cc`, o.asn, o.org, o.cc)
		for d := today - 13; d <= today && len(ids) > 0; d++ {
			s.St.DB.Exec(`INSERT INTO isp_usage(day,asn,cc,inbound_id,via,who,bytes) VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(day,asn,cc,inbound_id,via,who) DO UPDATE SET bytes=excluded.bytes`,
				d, o.asn, o.cc, ids[int(d)%len(ids)], 0, o.who, o.gbPerDay*gb)
		}
	}

	// a relay in Russia, with two rounds of the check seen from there
	var moscow *store.Node
	for _, n := range mustNodes(s) {
		if n.Name == seedMoscow {
			moscow = n
		}
	}
	if moscow == nil {
		moscow = &store.Node{Name: seedMoscow, Address: "10.10.0.3", AgentPort: 62050, Fingerprint: "seedmoscowseedmo",
			Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayForward, Country: "RU", CertSHA256: "dd44ee55ff66"}
		if s.St.CreateNode(moscow) != nil {
			return
		}
	}
	if rows, _ := s.St.ProbesOf(moscow.ID); len(rows) == 0 {
		preset := map[int64]string{}
		for _, in := range inbounds {
			preset[in.ID] = in.Preset
		}
		at := now.Unix()
		var before, after []relay.ProbeResult
		for i, it := range s.iranTargets() {
			ok := relay.ProbeResult{InboundID: it.InboundID, Addr: it.Addr, SNI: it.SNI, Status: relay.ProbeOK, ConnectMS: 61 + i*4}
			if it.SNI != "" {
				ok.TLSMS = 83 + i*5
			}
			r := ok
			if preset[it.InboundID] == "vless-ws-tls" { // through the CDN: cut after the handshake there
				r.Status, r.Stage, r.Error = relay.ProbeReset, relay.StageAfter, "reset right after the TLS handshake"
			}
			before, after = append(before, ok), append(after, r)
		}
		s.ingestProbe(moscow, &relay.ProbeReport{At: at - 30*3600, Results: before})
		s.ingestProbe(moscow, &relay.ProbeReport{At: at - 7*60, Results: after})
	}
}

// setSeedRelay keeps the sample relay in Russia looking alive.
func (h *nodeHub) setSeedRelay(id int64) {
	now := time.Now().Unix()
	st := &node.Status{
		Version: "1.36.0", Hostname: "ru-msk-01", PublicIP: "10.10.0.3", Uptime: 86400 * 6,
		CPU: float64(6 + now%5), MemUsed: 240 << 20, MemTotal: 2 << 30, DiskUsed: 5 << 30, DiskTotal: 30 << 30,
		NetUp: uint64(700_000 + now%9_000), NetDown: uint64(6_400_000 + now%90_000), OS: "linux", Arch: "amd64", Time: now,
		Forwards: []relay.Stat{
			{Forward: relay.Forward{Name: "Reality", Listen: 443, Network: "tcp"}, Listening: true, Conns: 9, Up: 1 << 30, Down: 12 << 30},
		},
		CoreErrors: map[string]string{}, InboundErrors: map[int64]string{},
		Probe: &relay.ProbeReport{At: now - 420, Results: []relay.ProbeResult{}},
	}
	l := h.state(id)
	h.mu.Lock()
	l.Status, l.Error, l.Fails, l.LastOK, l.LastTry = st, "", 0, now, now
	l.RateUp, l.RateDown = 700_000, 6_400_000
	h.mu.Unlock()
}

// seedOONI writes sample counts for every name in every served country while
// OONI's view is on, and keeps them a few minutes old so nothing asks OONI.
func (s *Server) seedOONI() {
	if !s.ooniOn() {
		return
	}
	last := s.ooniLast()
	if last.Error == "" && len(last.Rows) > 0 && time.Since(time.Unix(last.At, 0)) < 8*time.Minute {
		return
	}
	now := time.Now().UTC().Add(-3 * time.Minute)
	res := ooniResults{At: now.Unix(), Since: now.AddDate(0, 0, -ooniDays).Format("2006-01-02"), Rows: []ooniRow{}}
	// how much blocking each country shows for a name other sites share
	share := map[string]float64{"IR": 0.06, "CN": 0.35, "RU": 0.14, "TR": 0.02}
	for _, cc := range s.regionsServed() {
		for i, name := range s.ooniNames() {
			h := fnv.New32a()
			h.Write([]byte(cc + name))
			v := int(h.Sum32() % 1000)
			r := ooniRow{CC: cc, Name: name}
			if net.ParseIP(name) == nil {
				r.Measured = 40 + v%360
				f := share[cc]
				if cc == "CN" && i == 0 {
					f = 0.8 // the first name looks blocked there
				}
				r.Failure = r.Measured / 25
				bad := int(float64(r.Measured-r.Failure) * f)
				r.Confirmed = bad / 4
				r.Anomaly = bad - r.Confirmed
				r.OK = r.Measured - r.Failure - bad
			} else {
				r.Measured, r.OK = v%4, v%4 // addresses: too few to say
			}
			r.Status = ooniStatus(r)
			res.Rows = append(res.Rows, r)
		}
	}
	b, _ := json.Marshal(res)
	s.St.SetSetting(ooniResultsSetting, string(b))
}
