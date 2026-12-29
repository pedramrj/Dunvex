package engine

// Shared TLS ports (internal/front): the CDN protocols on one port listen
// on loopback without TLS; the front takes the TLS and sends each request on
// by its path. The panel's HTTPS server serves the panel's port itself and
// asks the front first; other shared ports get a listener of their own.

import (
	"fmt"

	"github.com/pedramrj/dunvex/internal/front"
	"github.com/pedramrj/dunvex/internal/porthop"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// decoyKey keeps the decoy site's loopback port apart in internalPort.
const decoyKey = int64(1) << 41

// selfSiteProblem says why a Reality inbound cannot steal this server's own
// name ("" when it can): it needs the server's certificate for that name, and
// on the panel's port its visitors would come straight back to it.
func selfSiteProblem(in *store.Inbound, env protocol.Env, shared int) string {
	sni := in.Str("sni")
	switch {
	case in.Port == shared:
		return fmt.Sprintf("\"steal oneself\" cannot be on the panel's port %d (the panel already serves this name there); choose another port", in.Port)
	case env.CertFile == "" || env.SelfSigned:
		return "\"steal oneself\" needs this server's real certificate (Domains › Certificate)"
	case sni == "" || sni == protocol.DefaultReality:
		return "\"steal oneself\" needs one of this server's own domains as its SNI"
	}
	if err := front.CertCovers(env.CertFile, sni); err != nil {
		return fmt.Sprintf("\"steal oneself\": %v; set the SNI to a domain of this server that its certificate covers", err)
	}
	return ""
}

// hopProblem says why a port hopping range cannot be used ("" when it can):
// it must not catch another protocol's port (or the panel's), or another
// range, nor hold its own port twice.
func hopProblem(r porthop.Rule, in *store.Inbound, all []*store.Inbound, shared int, taken []porthop.Rule) string {
	if r.Overlaps(in.Port) {
		return fmt.Sprintf("the port hopping range %d-%d holds the protocol's own port %d; choose a range beside it", r.From, r.To, in.Port)
	}
	if shared > 0 && r.Overlaps(shared) {
		return fmt.Sprintf("the port hopping range %d-%d holds the panel's port %d", r.From, r.To, shared)
	}
	for _, o := range all {
		if o.ID != in.ID && o.NodeID == in.NodeID && o.Enabled && r.Overlaps(o.Port) {
			name := o.Preset
			if q := protocol.Get(o.Preset); q != nil {
				name = q.Name
			}
			return fmt.Sprintf("the port hopping range %d-%d holds port %d of %s; choose another range", r.From, r.To, o.Port, name)
		}
	}
	for _, t := range taken {
		if r.From <= t.To && t.From <= r.To {
			return fmt.Sprintf("the port hopping range %d-%d overlaps another protocol's range %d-%d", r.From, r.To, t.From, t.To)
		}
	}
	return ""
}

// applyDecoy runs the decoy HTTPS site while a Reality inbound steals this
// server's own name.
func (m *Manager) applyDecoy(b built, ierrs map[int64]string) {
	addr := b.decoy
	if len(b.decoyIn) == 0 {
		addr = ""
	}
	env := m.Env()
	if err := m.decoy.Apply(addr, env.CertFile, env.KeyFile); err != nil {
		for _, id := range b.decoyIn {
			ierrs[id] = err.Error()
		}
	}
}

func (m *Manager) applyFront(b built, ierrs map[int64]string) {
	if m.Front == nil {
		return
	}
	shared := 0
	if m.SharedPort != nil {
		shared = m.SharedPort()
	}
	env := m.Env()
	m.Front.SetOld(env.OldCertFile, env.OldKeyFile)
	for port, err := range m.Front.Apply(b.fronts, shared, env.CertFile, env.KeyFile) {
		for _, id := range b.frontIn[port] {
			ierrs[id] = fmt.Sprintf("port %d: %v", port, err)
		}
	}
}
