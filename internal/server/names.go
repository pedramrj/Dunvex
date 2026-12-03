package server

// A protocol's choice of names: which of the ways to reach it users get
// configs for. The keys are the server's own address (keyDirect), a name (a CDN
// name, another name of this server, a node's or a relay's name), or a relay's
// own address (relayKey). A protocol that picked none gives every one, as
// before. The list also shows the other servers the protocol can run on
// (serverKey): those are no names to pick but copies of the protocol, ticked
// where one runs (copies.go).

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// namesParam is the inbound parameter that holds the choice.
const namesParam = "names"

// keyDirect is the server's own address (its main domain, or its IP).
const keyDirect = "@direct"

// relayKey is a relay's own address.
func relayKey(id int64) string { return "@relay:" + strconv.FormatInt(id, 10) }

// serverKey is another server the protocol can run on (0: this one).
func serverKey(id int64) string { return "@server:" + strconv.FormatInt(id, 10) }

// pickedNames is an inbound's choice ("" entries dropped); nil: every name.
func pickedNames(in *store.Inbound) []string {
	var out []string
	switch v := in.Params[namesParam].(type) {
	case []string:
		out = v
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	keep := out[:0:0]
	for _, s := range out {
		if s = strings.TrimSpace(s); s != "" {
			keep = append(keep, strings.ToLower(s))
		}
	}
	return keep
}

// usesName reports whether inbound in gives a config through key.
func usesName(in *store.Inbound, key string) bool {
	list := pickedNames(in)
	if len(list) == 0 {
		return true
	}
	key = strings.ToLower(key)
	for _, k := range list {
		if k == key {
			return true
		}
	}
	return false
}

// nameOption is one way to reach a protocol, for the choice.
type nameOption struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`         // direct, cdn, mirror, name, relay; node or main: another server
	Name   string `json:"name"`         // the address users' apps connect to
	Label  string `json:"label"`        // how its configs are named ("" = the name)
	Server string `json:"server"`       // the server or relay it reaches
	CC     string `json:"cc,omitempty"` // that server's country
	// another server: whether the protocol runs there (a copy), the copy, and
	// why it cannot run there
	NodeID int64  `json:"nodeId,omitempty"`
	On     bool   `json:"on,omitempty"`
	Copy   int64  `json:"copy,omitempty"`
	Note   string `json:"note,omitempty"`
}

// nameOptions lists every way users can reach inbound in, in the order the
// configs come.
func (s *Server) nameOptions(in *store.Inbound) []nameOption {
	p := protocol.Get(in.Preset)
	if p == nil {
		return nil
	}
	nodes := s.nodeMap()
	local := s.Env()
	out := []nameOption{}
	ccs := map[int64]string{} // each server's country, by where its address is
	for _, m := range s.mapServers() {
		if m.Place != nil {
			ccs[m.ID] = strings.ToUpper(m.Place.CC)
		}
	}
	home := ccs[in.NodeID]
	server := s.mainName()
	mainName := server // this server, whichever the protocol runs on
	direct := local.Host
	if n := nodes[in.NodeID]; in.NodeID != 0 && n != nil {
		server, direct = n.Name, n.Address
	}
	if a := strings.TrimSpace(in.Str("address")); a != "" {
		direct = a
	}
	out = append(out, nameOption{Key: keyDirect, Kind: "direct", Name: direct, Server: server, CC: home})
	if in.NodeID == 0 {
		cl := s.cdnLinks(local)
		if cl.on(in, p) {
			for _, c := range cl.cdns {
				out = append(out, nameOption{Key: c.d.Name, Kind: "cdn", Name: c.d.Name, Label: c.d.Label, Server: server, CC: home})
			}
		}
		if strings.TrimSpace(in.Str("address")) == "" {
			for _, m := range cl.mirrors {
				if p.Security == "tls" || m.All {
					out = append(out, nameOption{Key: m.Name, Kind: "mirror", Name: m.Name, Label: m.Label, Server: server, CC: home})
				}
			}
		}
	} else if n := nodes[in.NodeID]; n != nil && strings.TrimSpace(in.Str("address")) == "" {
		for _, x := range n.ConfigNames(domains.Direct) {
			out = append(out, nameOption{Key: x.Name, Kind: "name", Name: x.Name, Label: x.Label, Server: n.Name, CC: home})
		}
		if p.Group == "cdn" {
			for _, x := range n.ConfigNames(domains.CDN) {
				out = append(out, nameOption{Key: x.Name, Kind: "cdn", Name: x.Name, Label: x.Label, Server: n.Name, CC: home})
			}
		}
	}
	for _, r := range relaysFor(in, p, nodes) {
		out = append(out, nameOption{Key: relayKey(r.ID), Kind: "relay", Name: r.Address, Server: r.Name, CC: ccs[r.ID]})
		for _, x := range r.ConfigNames(domains.Direct) {
			out = append(out, nameOption{Key: x.Name, Kind: "relay", Name: x.Name, Label: x.Label, Server: r.Name, CC: ccs[r.ID]})
		}
	}
	if in.CopyOf() == 0 {
		have := s.copiesOf(in.ID)
		for _, n := range s.copyTargets(in) {
			o := nameOption{Key: serverKey(n.ID), Kind: "node", NodeID: n.ID, Name: n.Address, Server: n.Name, CC: ccs[n.ID]}
			if n.Domain != "" {
				o.Name = n.Domain
			}
			if n.ID == 0 {
				o.Kind, o.Name, o.Server = "main", local.Host, mainName
			}
			if c := have[n.ID]; c != nil {
				o.On, o.Copy = true, c.ID
			} else {
				o.Note = s.copyBlocked(in, p, n.ID)
			}
			out = append(out, o)
		}
	}
	return out
}

// inboundNames lists the ways to reach a protocol and its choice
// (GET /inbounds/{id}/names).
func (s *Server) inboundNames(w http.ResponseWriter, r *http.Request) {
	in, err := s.St.InboundByID(pathID(r))
	if err != nil {
		fail(w, 404, "protocol not found")
		return
	}
	picked := pickedNames(in)
	if picked == nil {
		picked = []string{}
	}
	writeJSON(w, 200, map[string]any{"options": s.nameOptions(in), "picked": picked})
}
