package server

// One protocol on several servers. Under a protocol's names, every other server
// can be ticked, as a relay is; ticking one runs the same protocol there too: a
// copy (store.CopyOfParam) with keys, a port and names of its own, so users get
// configs from that server as well. The copy follows its original: what the
// owner chooses (the site Reality borrows, the fingerprint, on or off, the name)
// is carried over on every save of the original. Unticking the server, or
// deleting the original, deletes the copy. Users who may use the protocol may
// use its copies.

import (
	"fmt"
	"slices"
	"sort"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// withCopies is a user's list of protocols with the copies of those protocols
// among inbounds: a copy comes with its protocol. An empty list (every
// protocol) stays empty.
func withCopies(ids []int64, inbounds []*store.Inbound) []int64 {
	if len(ids) == 0 {
		return ids
	}
	out := append([]int64(nil), ids...)
	for _, in := range inbounds {
		if c := in.CopyOf(); c != 0 && slices.Contains(ids, c) && !slices.Contains(out, in.ID) {
			out = append(out, in.ID)
		}
	}
	return out
}

// copiesOf lists the copies of inbound id by the server they run on.
func (s *Server) copiesOf(id int64) map[int64]*store.Inbound {
	out := map[int64]*store.Inbound{}
	list, _ := s.St.Inbounds()
	for _, in := range list {
		if in.CopyOf() == id {
			out[in.NodeID] = in
		}
	}
	return out
}

// copyTargets are the servers a copy of in can run on: this server and every
// other server that is not a relay, but not the one in runs on.
func (s *Server) copyTargets(in *store.Inbound) []*store.Node {
	out := []*store.Node{}
	if in.NodeID != 0 {
		out = append(out, &store.Node{ID: 0})
	}
	list, _ := s.St.Nodes()
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	for _, n := range list {
		if n.ID != in.NodeID && !n.IsRelay() && n.Enabled {
			out = append(out, n)
		}
	}
	return out
}

// copyBlocked says why a copy of in cannot run on server nodeID ("" = it can).
func (s *Server) copyBlocked(in *store.Inbound, p *protocol.Preset, nodeID int64) string {
	if protocol.DNSRouted(p) {
		return "a DNS tunnel needs a tunnel domain of its own on each server: add it on that server from Add protocol"
	}
	if msg := s.checkServer(nodeID, p); msg != "" {
		return msg
	}
	if nodeID == 0 && p.NeedsDomain && s.domainOf(0) == "" {
		return p.Name + " needs a domain. Set your domain in Settings first."
	}
	if protocol.IsGecko(p, in) {
		if msg := s.geckoBlocked(nodeID, p); msg != "" {
			return msg
		}
	}
	if in.Bool(protocol.SelfSiteParam) && p.Security == "reality" && s.domainOf(nodeID) == "" {
		return "this Reality uses its server's own name, and that server has no domain: give it one on the Servers page first"
	}
	return s.onePerServer(p, nodeID)
}

// addCopy runs in on server nodeID too: the same protocol and choices, on its
// original's port where that is free there.
func (s *Server) addCopy(in *store.Inbound, nodeID int64) (*store.Inbound, string) {
	p := protocol.Get(in.Preset)
	if p == nil {
		return nil, "unknown protocol"
	}
	if msg := s.copyBlocked(in, p, nodeID); msg != "" {
		return nil, msg
	}
	params := protocol.CopyParams(p, in.Params)
	params[store.CopyOfParam] = in.ID
	if protocol.IsPlain(p) {
		params[protocol.PlainHeld] = protocol.Held(in) // users who have its original get the copy too
	}
	c, _, msg := s.addInbound(inboundRequest{Preset: in.Preset, Remark: in.Remark, Params: params, NodeID: nodeID, prefer: in.Port})
	if msg != "" {
		return nil, msg
	}
	if !in.Enabled {
		c.Enabled = false
		s.St.UpdateInbound(c)
	}
	return c, ""
}

// setCopies makes in run on exactly the servers in want besides its own: a copy
// is added on each new one and taken off each server no longer wanted. It
// returns what could not be done, one line a server.
func (s *Server) setCopies(in *store.Inbound, want []int64) []string {
	if in.CopyOf() != 0 {
		return nil // a copy's servers are its original's to choose
	}
	label := in.Remark
	if p := protocol.Get(in.Preset); label == "" && p != nil {
		label = p.Name
	}
	have := s.copiesOf(in.ID)
	names := map[int64]string{0: "this server"}
	open := map[int64]bool{}
	for _, n := range s.copyTargets(in) {
		open[n.ID] = true
		if n.ID != 0 {
			names[n.ID] = n.Name
		}
	}
	var problems []string
	for _, id := range want {
		if have[id] != nil || id == in.NodeID {
			continue
		}
		if !open[id] {
			problems = append(problems, fmt.Sprintf("server %d: not a server this protocol can run on", id))
			continue
		}
		if _, msg := s.addCopy(in, id); msg != "" {
			problems = append(problems, names[id]+": "+msg)
		} else {
			s.St.Log("inbound", "%s now runs on %s too", label, names[id])
		}
	}
	for id, c := range have {
		if !slices.Contains(want, id) && open[id] {
			s.St.DeleteInbound(c.ID)
			s.St.Log("inbound", "%s no longer runs on %s", label, names[id])
		}
	}
	return problems
}

// syncCopies carries an original's choices to its copies: what the owner
// chose, whether it is on, and its name. Keys, ports and names stay the copy's.
func (s *Server) syncCopies(in *store.Inbound) {
	p := protocol.Get(in.Preset)
	if p == nil || in.CopyOf() != 0 {
		return
	}
	for _, c := range s.copiesOf(in.ID) {
		c.Params = protocol.Defaults(p, protocol.FollowParams(p, in.Params, c.Params), s.domainOf(c.NodeID))
		c.Enabled, c.Remark = in.Enabled, in.Remark
		s.St.UpdateInbound(c)
	}
}

// dropCopies deletes the copies of an original that is being deleted.
func (s *Server) dropCopies(in *store.Inbound) {
	for _, c := range s.copiesOf(in.ID) {
		s.St.DeleteInbound(c.ID)
	}
}
