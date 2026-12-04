//go:build devseed

package server

import (
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/relay"
)

// The sample relay's network watch: heavy filtering for two days (abroad
// connects, most TLS handshakes are cut), after a week that went back and
// forth. It follows what the admin does on the Servers page, so the hold and
// the emergency configs' switch can be tried in the demo.
var seedNet struct {
	sync.Mutex
	mode     string // the hold last seen
	heldAt   int64
	forced   bool
	forcedAt int64
}

// seedNetReport puts the network report on the sample relay's live status.
func (s *Server) seedNetReport(id int64) {
	n, err := s.St.NodeByID(id)
	if err != nil || n == nil {
		return
	}
	sd := n.Bridge().Shutdown
	now := time.Now().Unix()
	day := int64(86400)
	seedNet.Lock()
	if sd.Watch != seedNet.mode {
		seedNet.mode, seedNet.heldAt = sd.Watch, now
	}
	if sd.EmergencyForce != seedNet.forced {
		seedNet.forced, seedNet.forcedAt = sd.EmergencyForce, now
	}
	heldAt, forcedAt := seedNet.heldAt, seedNet.forcedAt
	seedNet.Unlock()

	detected := relay.NetFiltered
	rep := &relay.NetReport{State: detected.String(), Since: now - 2*day - 5*3600, Mode: "auto", Detected: detected.String(),
		Last: &relay.Round{At: now - 37, Foreign: 4, ForeignTCP: 3, ForeignTLS: 1, Reset: 2, DomesticN: 4, Domestic: 4,
			PingN: 3, Ping: 3, LookupN: 2, Lookup: 2, BridgeUp: true, BridgeVia: "faketcp udp icmp"},
		History: []relay.NetChange{
			{At: now - 9*day - 3*3600, From: "normal", To: "filtered", Why: "detected"},
			{At: now - 8*day - 7*3600, From: "filtered", To: "normal", Why: "detected"},
			{At: now - 4*day - 2*3600, From: "normal", To: "filtered", Why: "detected"},
			{At: now - 3*day - 9*3600, From: "filtered", To: "normal", Why: "detected"},
			{At: now - 2*day - 5*3600, From: "normal", To: "filtered", Why: "detected"},
		}}
	state := detected
	switch held, ok := relay.ParseNetState(sd.Watch); {
	case sd.Watch == "off":
		state = relay.NetNormal
		rep.Mode, rep.Detected = "off", ""
		rep.History = append(rep.History, relay.NetChange{At: heldAt, From: detected.String(), To: state.String(), Why: "watch turned off"})
	case ok:
		state = held
		rep.Mode = held.String()
		if held != detected {
			rep.History = append(rep.History, relay.NetChange{At: heldAt, From: detected.String(), To: held.String(), Why: "held by the admin"})
		}
	}
	if state != detected {
		rep.Since = heldAt
	}
	rep.State = state.String()
	if sd.EmergencyDomain != "" {
		from := relay.NetState(sd.EmergencyFrom)
		if from <= 0 {
			from = relay.NetWhitelist
		}
		em := &relay.EmergencyStat{CertExpiry: now + 71*day}
		if sd.EmergencyForce || state >= from {
			em.Awake, em.Since = true, rep.Since
			if sd.EmergencyForce {
				em.Since = forcedAt
			}
			em.Streams = 3 + (now-em.Since)/9
		}
		rep.Emergency = em
	}
	h := s.hub()
	l := h.state(id)
	h.mu.Lock()
	if l.Status != nil {
		l.Status.Net = rep
	}
	h.mu.Unlock()
}
