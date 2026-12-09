//go:build devseed

package server

import (
	"fmt"
	"os"
	"time"

	"github.com/pedramrj/dunvex/internal/bridge"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// seededBridgeID is the id of the sample Bridge relay, so the sync loop skips it.
var seededBridgeID int64

func init() {
	seedNodes = func(s *Server) {
		if os.Getenv("DUNVEX_DEV_SEED") != "1" {
			return
		}
		go seedBridgeRelay(s)
	}
	skipSync = func(n *store.Node) bool {
		return n.ID != 0 && (n.ID == seededBridgeID || (os.Getenv("DUNVEX_DEV_SEED") == "1" && (n.Name == "Frankfurt" || n.Name == "Helsinki" || n.Name == seedMoscow)))
	}
}

// seedBridgeRelay inserts one bridge relay named "Tehran" and keeps a lifelike
// live status on it so the Servers page renders the carrier console.
func seedBridgeRelay(s *Server) {
	name := "Tehran"
	var id int64
	for _, n := range mustNodes(s) {
		if n.Name == name {
			id = n.ID
		}
	}
	if id == 0 {
		n := &store.Node{Name: name, Address: "10.10.0.2", AgentPort: 62050, Fingerprint: "seedseedseedseed",
			Enabled: true, Role: store.RoleRelay, RelayMode: store.RelayBridge, CertSHA256: "aa11bb22cc33"}
		_ = ensureBridgeKeys(n)
		n.SetBridge(store.DefaultBridgeSettings())
		if err := s.St.CreateNode(n); err != nil {
			return
		}
		id = n.ID
	}
	seededBridgeID = id
	seedHistory(s)
	seedShowcase(s)
	seedIran(s, id)
	go func() { time.Sleep(25 * time.Second); seedSnapshots(s) }() // once the sample devices are online
	for {
		s.hub().setSeedStatus(id)
		s.seedNetReport(id)
		seedRegions(s)
		for _, n := range mustNodes(s) {
			if !n.IsRelay() && (n.Name == "Frankfurt" || n.Name == "Helsinki") {
				s.hub().setSeedServer(n.ID, n.Name)
			}
		}
		time.Sleep(3 * time.Second)
	}
}

func mustNodes(s *Server) []*store.Node { l, _ := s.St.Nodes(); return l }

// setSeedStatus writes a fresh, lifelike status onto a seeded node.
func (h *nodeHub) setSeedStatus(id int64) {
	now := time.Now().Unix()
	jitter := func(base int64) int64 { return base + (now%7)*base/40 }
	st := &node.Status{
		Version: "1.36.0", Hostname: "ir-dc-01", PublicIP: "10.10.0.2", Uptime: 86400 * 3,
		CPU: 9, MemUsed: 300 << 20, MemTotal: 2 << 30, DiskUsed: 6 << 30, DiskTotal: 40 << 30,
		NetUp: uint64(jitter(2_000_000)), NetDown: uint64(jitter(21_000_000)), OS: "linux", Arch: "amd64", Time: now,
		Forwards: []relay.Stat{
			{Forward: relay.Forward{Name: "Reality", Listen: 443, Network: "tcp", Reverse: true}, Listening: true, Conns: 37, Up: 4 << 30, Down: 51 << 30},
			{Forward: relay.Forward{Name: "Hysteria2", Listen: 443, Network: "udp", Reverse: true}, Listening: true, Conns: 12, Up: 1 << 30, Down: 18 << 30},
		},
		Bridge: &relay.BridgeStat{Links: 2, Since: now - 5400, Carriers: []bridge.CarrierStat{
			{Name: "faketcp", Up: true, RTTMs: 48, LossPct: 1, RateDown: jitter(17_800_000), RateUp: jitter(2_100_000)},
			{Name: "udp", Up: true, RTTMs: 44, LossPct: 0, RateDown: jitter(9_200_000), RateUp: jitter(1_000_000)},
			{Name: "icmp", Up: true, RTTMs: 53, LossPct: 3, RateDown: jitter(6_300_000), RateUp: 520_000, CapMBps: 22},
			{Name: "tls-cdn", Up: false, RTTMs: -1, LossPct: 100, LastErr: "the relay refused the connection (throttled by the ISP)", LastFail: now - 120},
		}},
		CoreErrors: map[string]string{}, InboundErrors: map[int64]string{},
		Probe: &relay.ProbeReport{At: now - 240, Results: []relay.ProbeResult{}}, // its rounds are seeded in seedIran
	}
	l := h.state(id)
	h.mu.Lock()
	l.Status, l.Error, l.Fails, l.LastOK, l.LastTry = st, "", 0, now, now
	l.RateUp, l.RateDown = 2_100_000, 23_800_000
	h.mu.Unlock()
}

// setSeedServer keeps a seeded protocol server looking alive.
func (h *nodeHub) setSeedServer(id int64, name string) {
	now := time.Now().Unix()
	k := int64(1)
	if name == "Helsinki" {
		k = 2
	}
	st := &node.Status{Version: "1.40.1", Hostname: name, PublicIP: "198.51.100.2" + fmt.Sprint(k), Uptime: 86400 * 11,
		CPU: float64(14 + (now%9)*k), MemUsed: (700 + uint64(now%50)) << 20, MemTotal: 4 << 30, DiskUsed: 11 << 30, DiskTotal: 80 << 30,
		NetUp: uint64(900_000 / k), NetDown: uint64(9_000_000 / k), OS: "linux", Arch: "amd64", Time: now,
		CoreErrors: map[string]string{}, InboundErrors: map[int64]string{}, Warp: &node.WarpState{}}
	if name == "Frankfurt" { // its own WARP device; Helsinki has none yet
		st.Warp.Device = &routing.Device{Transport: "masque", Type: "free", AddressV4: "172.16.0.2", AddressV6: "2606:4700:110:8d4e::2", Created: now - 6*86400}
	}
	l := h.state(id)
	h.mu.Lock()
	l.Status, l.Error, l.Fails, l.LastOK, l.LastTry = st, "", 0, now, now
	l.RateUp, l.RateDown = int64(900_000/k+now%40_000), int64(9_000_000/k+now%400_000)
	h.mu.Unlock()
}

// seedIran gives the sample relay two rounds of the check from Iran (a few
// configs blocked since the last one) and the servers' addresses some wear,
// once, for screenshots.
func seedIran(s *Server, relayID int64) {
	n, err := s.St.NodeByID(relayID)
	if err != nil {
		return
	}
	if rows, _ := s.St.ProbesOf(relayID); len(rows) == 0 {
		now := time.Now().Unix()
		var before, after []relay.ProbeResult
		for i, it := range s.iranTargets() {
			ok := relay.ProbeResult{InboundID: it.InboundID, Addr: it.Addr, SNI: it.SNI, Status: relay.ProbeOK, ConnectMS: 38 + i*3}
			if it.SNI != "" {
				ok.TLSMS = 52 + i*4
			}
			r := ok
			switch {
			case i == 1 && it.SNI != "":
				r.Status, r.Stage, r.Error = relay.ProbeReset, relay.StageAfter, "reset right after the TLS handshake"
			case i == 3:
				r = relay.ProbeResult{InboundID: it.InboundID, Addr: it.Addr, SNI: it.SNI, Status: relay.ProbeTimeout, Stage: relay.StageTCP, Error: "no answer to the connection"}
			}
			before, after = append(before, ok), append(after, r)
		}
		s.ingestProbe(n, &relay.ProbeReport{At: now - 26*3600, Results: before})
		s.ingestProbe(n, &relay.ProbeReport{At: now - 4*60, Results: after})
	}
	s.wearTick()
	gb := int64(1 << 30)
	if w, err := s.St.WearOf(0); err == nil && w.Bytes == 0 {
		inbounds, _ := s.St.Inbounds()
		for _, in := range inbounds {
			if in.NodeID == 0 {
				s.St.AddTraffic(time.Now(), nil, map[int64]store.Traffic{in.ID: {Up: 3 * gb, Down: 36 * gb}})
				break
			}
		}
	}
	for _, x := range mustNodes(s) {
		if x.IsRelay() {
			continue
		}
		if w, err := s.St.WearOf(x.ID); err == nil && w.Bytes == 0 {
			inbounds, _ := s.St.Inbounds()
			for _, in := range inbounds {
				if in.NodeID == x.ID {
					down := int64(48)
					if x.Name == "Helsinki" {
						down = 9
					}
					s.St.AddNodeTraffic(x.ID, x.StatsSeq+1, time.Now(), nil, map[int64]store.Traffic{in.ID: {Up: 4 * gb, Down: down * gb}})
					break
				}
			}
		}
	}
}
