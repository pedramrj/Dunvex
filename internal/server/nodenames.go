package server

// More names of a server or relay (store.NodeName): several names on one
// address, each giving users the configs once more. A server's direct names
// give a copy of every protocol at the name, its CDN names the CDN protocols
// through the CDN; a relay's names give a copy of every relayed config. With
// NamesOnly the configs come only through the names, not the bare address.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// MaxNodeNames is how many names one server may have.
const MaxNodeNames = 20

// cleanNodeNames checks a server's names against itself, this server's names
// and every other server's.
func (s *Server) cleanNodeNames(n *store.Node, list []store.NodeName) ([]store.NodeName, string) {
	if len(list) > MaxNodeNames {
		return nil, fmt.Sprintf("at most %d names per server", MaxNodeNames)
	}
	out := []store.NodeName{}
	seen := map[string]bool{}
	for _, x := range list {
		name := domains.Normalize(x.Name)
		if name == "" {
			continue
		}
		if !cdn.IsHostname(name) {
			return nil, fmt.Sprintf("%q is not a domain name", x.Name)
		}
		if seen[name] || name == n.Domain {
			return nil, name + " is listed twice"
		}
		role := x.Role
		if role == "" {
			role = domains.Direct
		}
		switch {
		case role != domains.Direct && role != domains.CDN:
			return nil, "a name is either direct or behind a CDN"
		case role == domains.CDN && n.IsRelay():
			return nil, "a relay takes direct names only: a CDN in front of it would reach the relay, not the protocols"
		}
		label := strings.TrimSpace(x.Label)
		if len([]rune(label)) > domains.MaxLabel {
			return nil, fmt.Sprintf("a label of up to %d characters", domains.MaxLabel)
		}
		seen[name] = true
		out = append(out, store.NodeName{Name: name, Role: role, Label: label, Configs: x.Configs})
	}
	if l := domains.Load(s.St); true {
		for _, x := range out {
			if l.Find(x.Name) != nil {
				return nil, x.Name + " is a name of this server (the Domains page)"
			}
		}
	}
	others, _ := s.St.Nodes()
	for _, o := range others {
		if o.ID == n.ID {
			continue
		}
		for _, x := range out {
			if o.Domain == x.Name {
				return nil, x.Name + " is the domain of " + o.Name
			}
			for _, y := range o.Names {
				if y.Name == x.Name {
					return nil, x.Name + " is already a name of " + o.Name
				}
			}
		}
	}
	return out, ""
}

// namesOnly reports whether users get an inbound of a node only through the
// node's names.
func namesOnly(in *store.Inbound, nodes map[int64]*store.Node) bool {
	n := nodes[in.NodeID]
	return in.NodeID != 0 && n != nil && n.NamesOnly && len(n.ConfigNames("")) > 0 && strings.TrimSpace(in.Str("address")) == ""
}

// nameVariants are an inbound of a node at the node's other names: every
// protocol at each direct name (its TLS name stays the node's), the CDN
// protocols through each CDN name (the CDN's certificate, never the node's).
// An inbound with its own link address keeps it.
func nameVariants(in *store.Inbound, p *protocol.Preset, title string, env protocol.Env, nodes map[int64]*store.Node) []cdnVariant {
	n := nodes[in.NodeID]
	if in.NodeID == 0 || n == nil || strings.TrimSpace(in.Str("address")) != "" {
		return nil
	}
	name := in.Remark
	if name == "" {
		name = p.Name
	}
	label := func(l string) string {
		if title != "" {
			return title + " · " + n.Name + " · " + l + " · " + name
		}
		return n.Name + " · " + l + " · " + name
	}
	var out []cdnVariant
	for _, x := range n.ConfigNames(domains.Direct) {
		out = append(out, cdnVariant{withParam(in, "address", x.Name), label(x.Title()), directEnv(in, env), "name", x.Name})
	}
	if p.Group == "cdn" {
		for _, x := range n.ConfigNames(domains.CDN) {
			e := env
			e.SelfSigned, e.CertSHA256 = false, ""
			e.Domain, e.Host = x.Name, x.Name
			e.ECH, e.Download = nil, nil
			head := "CDN"
			if x.Label != "" {
				head = x.Label
			}
			out = append(out, cdnVariant{cdnCopy(in, x.Name, x.Name), label(head), e, "cdn", x.Name})
		}
	}
	return out
}

// relayCopy is an inbound as reached through a relay, at its address or one
// of its names.
type relayCopy struct {
	in   *store.Inbound
	name string
	key  string // the relay's address (relayKey) or one of its names
}

// relayCopies are the configs of an inbound through relay r: at its address
// (unless it gives them only through its names) and at each of its names.
func relayCopies(in *store.Inbound, p *protocol.Preset, title string, r *store.Node) []relayCopy {
	base := viaRelay(in, r)
	names := r.ConfigNames(domains.Direct)
	var out []relayCopy
	if (!r.NamesOnly || len(names) == 0) && usesName(in, relayKey(r.ID)) {
		out = append(out, relayCopy{base, relayRemark(in, p, title, r), relayKey(r.ID)})
	}
	name := in.Remark
	if name == "" {
		name = p.Name
	}
	for _, x := range names {
		if !usesName(in, x.Name) {
			continue
		}
		remark := r.Name + " · " + x.Title() + " · " + name
		if title != "" {
			remark = title + " · " + remark
		}
		out = append(out, relayCopy{withParam(base, "address", x.Name), remark, x.Name})
	}
	return out
}

// ---------------------------------------------------------------- API

// putNodeNames saves a server's names (PUT /nodes/{id}/names).
func (s *Server) putNodeNames(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	var in struct {
		Names     []store.NodeName `json:"names"`
		NamesOnly bool             `json:"namesOnly"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	names, msg := s.cleanNodeNames(n, in.Names)
	if msg != "" {
		fail(w, 400, msg)
		return
	}
	n.Names, n.NamesOnly = names, in.NamesOnly
	if err := s.St.UpdateNode(n); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.St.Log("settings", "%s changed the names of %s (%d)", adminOf(r).Username, n.Name, len(names))
	// check the new names' DNS in the background
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var all []string
		for _, x := range names {
			all = append(all, x.Name)
		}
		if len(all) > 0 {
			s.runDNSChecks(ctx, all)
		}
	}()
	writeJSON(w, 200, s.viewNode(n, nil))
}

// pointNodeName makes one of a server's names point at it through Cloudflare
// (POST /nodes/{id}/point): proxied for a CDN name, DNS only otherwise.
func (s *Server) pointNodeName(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	var in struct {
		Name    string `json:"name"`
		Token   string `json:"token"`
		Replace bool   `json:"replace"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	name, proxied := domains.Normalize(in.Name), false
	found := name == n.Domain && n.Domain != ""
	for _, x := range n.Names {
		if x.Name == name {
			found, proxied = true, x.Role == domains.CDN
		}
	}
	if !found {
		fail(w, 404, "that name is not one of this server's")
		return
	}
	token := s.cfToken(in.Token)
	if token == "" {
		fail(w, 400, "paste your Cloudflare API token, or keep one on the Domains page")
		return
	}
	ip := net.ParseIP(n.Address)
	if ip == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, n.Address)
		cancel()
		for _, a := range addrs {
			if a.IP.To4() != nil {
				ip = a.IP
				break
			}
		}
		if err != nil || ip == nil {
			fail(w, 502, "the server's IPv4 address is not known")
			return
		}
	}
	if ip.To4() == nil {
		fail(w, 400, "the server has no IPv4 address to point the name at")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	cf := &cdn.Cloudflare{Base: s.CloudflareAPI, Token: token}
	res, err := cf.Point(ctx, cdn.PointOptions{Domain: name, IPv4: ip.String(), Proxied: proxied, Replace: in.Replace})
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	if res.Done {
		s.St.Log("settings", "%s pointed %s at %s through Cloudflare", adminOf(r).Username, name, n.Name)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			time.Sleep(3 * time.Second)
			s.runDNSChecks(ctx, []string{name})
		}()
	}
	writeJSON(w, 200, map[string]any{"result": res})
}

func nodeNameList(n *store.Node) []string {
	out := make([]string, 0, len(n.Names))
	for _, x := range n.Names {
		out = append(out, x.Name)
	}
	return out
}
