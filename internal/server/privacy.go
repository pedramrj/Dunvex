package server

import (
	"net/http"
	"slices"
	"sync"

	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// The privacy questions: gaps an update could close for the people who use
// this panel today, but only on its owner's word, because a device or a saved
// link may depend on the way it was. Each is asked once, on the Protocols
// page; the answer is kept, and the question does not come back.

// The questions, by key (the panel has a sentence and two buttons for each).
const (
	askOvpnIPv6 = "ovpn6"   // OpenVPN lines from before let IPv6 past the VPN
	askCDNSeal  = "cdnseal" // a CDN reads the VLESS and Trojan lines behind it
	askPlain    = "plain"   // users get SOCKS or HTTP lines, which have no encryption
)

// CDNSealKey is where the choice about the CDN line that the CDN cannot read
// is kept: "" not asked yet, "auto" a new installation, which gets it by itself
// with the first line a CDN can read, "yes" it was added, "no" it is not wanted.
const CDNSealKey = "cdn_sealed"

// privacyMu lets one answer through at a time, from the first look at what is
// there to the last change: two people may press a button in the same moment.
var privacyMu sync.Mutex

// privacyAsk is one open question: how many protocols it is about, and their names.
type privacyAsk struct {
	Key   string   `json:"key"`
	Names []string `json:"names"`
}

// privacyAsks are the questions that wait for the owner.
func (s *Server) privacyAsks() []privacyAsk {
	out := []privacyAsk{}
	ins, _ := s.St.Inbounds()
	if l := ovpnUndecided(ins); len(l) > 0 {
		out = append(out, privacyAsk{askOvpnIPv6, inboundNames(l)})
	}
	if l := plainUndecided(ins); len(l) > 0 {
		out = append(out, privacyAsk{askPlain, inboundNames(l)})
	}
	if s.St.GetSetting(CDNSealKey, "") == "" {
		if l := s.cdnReads(ins); len(l) > 0 {
			out = append(out, privacyAsk{askCDNSeal, inboundNames(l)})
		}
	}
	return out
}

// cdnReads are this server's lines that a CDN stands in front of and can read,
// as long as no line it cannot read stands beside them. Besides a CDN name it
// counts Cloudflare's named tunnel, which ends the TLS too and carries that
// line; a Worker passes only WebSocket on and a quick tunnel only one protocol,
// so with those alone it would close nothing.
func (s *Server) cdnReads(ins []*store.Inbound) (out []*store.Inbound) {
	nets := s.entryNets()
	tunnel := nets[entryTunnel].Mode == tunnelNamed && slices.Contains(entryLive(nets), entryTunnel)
	if !tunnel && len(domains.Load(s.St).CDNs()) == 0 {
		return nil
	}
	for _, in := range ins {
		if in.NodeID != 0 {
			continue
		}
		if in.Preset == protocol.SealedCDN {
			return nil
		}
		if p := protocol.Get(in.Preset); in.Enabled && p != nil && p.Content == "cdn" {
			out = append(out, in)
		}
	}
	return out
}

// sealCDN adds the line a CDN cannot read beside those it can, on the port of
// the first of them: that one is open and reaches the server already. It
// returns why it could not; the caller holds privacyMu, and applies it.
func (s *Server) sealCDN() (added bool, why string) {
	ins, _ := s.St.Inbounds()
	l := s.cdnReads(ins)
	if len(l) == 0 {
		return false, ""
	}
	in := inboundRequest{Preset: protocol.SealedCDN, prefer: l[0].Port}
	if s.ownECH() != nil {
		if in.Port = s.portWithoutECH(ins, l[0].Port); in.Port == 0 {
			return false, "no port that a CDN passes on is free (2053, 2083, 2087, 2096, 8443, 443), and sharing one would take this server's own ECH from the line on it. Free one of them first"
		}
	}
	made, _, msg := s.addInbound(in)
	if msg != "" {
		return false, msg
	}
	s.St.SetSetting(CDNSealKey, "yes")
	// whoever is limited to some protocols, one of those lines among them, gets
	// it too: the users of today, and those whom a plan or the trial gives the
	// same list later, at a renewal too
	limited := func(ids []int64) bool {
		return slices.ContainsFunc(l, func(in *store.Inbound) bool { return slices.Contains(ids, in.ID) })
	}
	users, _ := s.St.Users()
	for _, u := range users {
		if limited(u.InboundIDs) {
			u.InboundIDs = append(u.InboundIDs, made.ID)
			if err := s.St.UpdateUser(u); err != nil {
				return true, err.Error()
			}
		}
	}
	plans, _ := s.St.Plans(false)
	for _, p := range plans {
		if limited(p.InboundIDs) {
			p.InboundIDs = append(p.InboundIDs, made.ID)
			if err := s.St.SavePlan(p); err != nil {
				return true, err.Error()
			}
		}
	}
	if t := bot.LoadTrial(s.St); limited(t.Inbounds) {
		t.Inbounds = append(t.Inbounds, made.ID)
		bot.SaveTrial(s.St, t)
	}
	return true, ""
}

// portWithoutECH is the sealed line's port while this server's own ECH is on
// (0: there is none). A line that has its port to itself holds the ECH keys
// there and its links carry ech=; the front of a shared port has none, and those
// links would end. So it goes where no line loses them: beside the first line
// when that shares its port already, else on the next port a CDN passes on.
func (s *Server) portWithoutECH(ins []*store.Inbound, first int) int {
	p, panel := protocol.Get(protocol.SealedCDN), s.panelPort()
	for i, port := range append([]int{first}, cdnPorts(p)...) {
		if i > 0 && port == panel || slices.ContainsFunc(ins, func(in *store.Inbound) bool {
			return in.NodeID == 0 && in.Port == port && protocol.PathRouted(protocol.Get(in.Preset)) && !protocol.Fronted(ins, in, panel)
		}) {
			continue
		}
		if s.portTaken(0, port, 0, p, "/sealed") == "" && !s.portBusy(0, port, p) {
			return port
		}
	}
	return 0
}

// autoSeal is sealCDN for an installation that began with it: with the first
// line a CDN can read, once.
func (s *Server) autoSeal() bool {
	privacyMu.Lock()
	defer privacyMu.Unlock()
	if s.St.GetSetting(CDNSealKey, "") != "auto" {
		return false
	}
	added, why := s.sealCDN()
	if why != "" {
		s.St.Log("inbound", "the line a CDN cannot read was not added: %s", why)
	}
	return added
}

// inboundNames are the names of ins as the owner knows them, each once.
func inboundNames(ins []*store.Inbound) (names []string) {
	seen := map[string]bool{}
	for _, in := range ins {
		name := in.Remark
		if p := protocol.Get(in.Preset); name == "" && p != nil {
			name = p.Name
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// ovpnUndecided are the OpenVPN inbounds made before OvpnIPv6 existed whose
// owner has not picked yet.
func ovpnUndecided(ins []*store.Inbound) (out []*store.Inbound) {
	for _, in := range ins {
		if _, decided := in.Params[protocol.OvpnIPv6]; protocol.IsOpenVPN(protocol.Get(in.Preset)) && !decided {
			out = append(out, in)
		}
	}
	return out
}

// plainUndecided are the lines without encryption from before PlainHeld, which
// users get, and whose owner has not said yet whether they should.
func plainUndecided(ins []*store.Inbound) (out []*store.Inbound) {
	for _, in := range ins {
		if _, decided := in.Params[protocol.PlainHeld]; in.Enabled && protocol.IsPlain(protocol.Get(in.Preset)) && !decided {
			out = append(out, in)
		}
	}
	return out
}

func (s *Server) getPrivacy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"asks": s.privacyAsks()})
}

// answerPrivacy keeps the owner's answer to one question and puts it to work.
func (s *Server) answerPrivacy(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Key string `json:"key"`
		Yes bool   `json:"yes"`
	}
	if err := readJSON(r, &a); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if code, why := s.settle(a.Key, a.Yes); why != "" {
		fail(w, code, why)
		return
	}
	s.St.Log("inbound", "privacy question %s answered: %v", a.Key, a.Yes)
	out := map[string]any{"asks": s.privacyAsks()}
	s.KickNodes()
	if s.Mgr != nil {
		if err := s.Mgr.Apply(); err != nil {
			out["warning"] = err.Error()
		}
	}
	writeJSON(w, 200, out)
}

// settle does what the owner answered. It returns why it could not, with a
// status.
func (s *Server) settle(key string, yes bool) (int, string) {
	privacyMu.Lock()
	defer privacyMu.Unlock()
	ins, err := s.St.Inbounds()
	if err != nil {
		return 500, err.Error()
	}
	switch key {
	case askOvpnIPv6:
		for _, in := range ovpnUndecided(ins) {
			protocol.MarkOvpnFiles(in)
			in.Params[protocol.OvpnIPv6] = yes
			if err := s.St.UpdateInbound(in); err != nil {
				return 500, err.Error()
			}
		}
	case askPlain: // yes: users go on getting them
		for _, in := range plainUndecided(ins) {
			if in.Params == nil {
				in.Params = map[string]any{}
			}
			in.Params[protocol.PlainHeld] = !yes
			if err := s.St.UpdateInbound(in); err != nil {
				return 500, err.Error()
			}
			s.syncCopies(in) // the same line on other servers
		}
	case askCDNSeal:
		if !yes {
			s.St.SetSetting(CDNSealKey, "no")
		} else if _, why := s.sealCDN(); why != "" {
			return 400, why
		}
	default:
		return 400, "unknown question"
	}
	return 0, ""
}
