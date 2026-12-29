package server

import (
	"net/http"
	"slices"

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
// as long as no line it cannot read stands beside them.
func (s *Server) cdnReads(ins []*store.Inbound) (out []*store.Inbound) {
	front := len(domains.Load(s.St).CDNs()) > 0
	for _, id := range entryLive(s.entryNets()) {
		front = front || entryEdge(id) // Cloudflare's tunnel and Worker end the TLS too
	}
	if !front {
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
// returns why it could not; the caller applies it.
func (s *Server) sealCDN() (added bool, why string) {
	ins, _ := s.St.Inbounds()
	l := s.cdnReads(ins)
	if len(l) == 0 {
		return false, ""
	}
	made, _, msg := s.addInbound(inboundRequest{Preset: protocol.SealedCDN, prefer: l[0].Port})
	if msg != "" {
		return false, msg
	}
	s.St.SetSetting(CDNSealKey, "yes")
	users, _ := s.St.Users()
	for _, u := range users { // who is limited to some protocols, one of those lines among them, gets it too
		if len(u.InboundIDs) > 0 && slices.ContainsFunc(l, func(in *store.Inbound) bool { return u.AllowsInbound(in.ID) }) {
			u.InboundIDs = append(u.InboundIDs, made.ID)
			if err := s.St.UpdateUser(u); err != nil {
				return true, err.Error()
			}
		}
	}
	return true, ""
}

// autoSeal is sealCDN for an installation that began with it: with the first
// line a CDN can read, once.
func (s *Server) autoSeal() bool {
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
	ins, err := s.St.Inbounds()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	switch a.Key {
	case askOvpnIPv6:
		for _, in := range ovpnUndecided(ins) {
			protocol.MarkOvpnFiles(in)
			in.Params[protocol.OvpnIPv6] = a.Yes
			if err := s.St.UpdateInbound(in); err != nil {
				fail(w, 500, err.Error())
				return
			}
		}
	case askPlain: // yes: users go on getting them
		for _, in := range plainUndecided(ins) {
			if in.Params == nil {
				in.Params = map[string]any{}
			}
			in.Params[protocol.PlainHeld] = !a.Yes
			if err := s.St.UpdateInbound(in); err != nil {
				fail(w, 500, err.Error())
				return
			}
		}
	case askCDNSeal:
		if !a.Yes {
			s.St.SetSetting(CDNSealKey, "no")
		} else if _, why := s.sealCDN(); why != "" {
			fail(w, 400, why)
			return
		}
	default:
		fail(w, 400, "unknown question")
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
