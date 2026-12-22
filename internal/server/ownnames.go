package server

import (
	"net"
	"sort"
	"strings"

	"github.com/pedramrj/dunvex/internal/domains"
)

// ownNames lists the domains behind every name of this panel and its servers,
// as they were registered (example.com for vpn.example.com). Whoever looks such
// a name up has the server's address, so the panel covers them, and everything
// under them, in presentation mode (web/src/lib/present.ts). The machine's own
// name is one of them: it shows wherever the owner gave the server no other.
func (s *Server) ownNames() []string {
	have := map[string]bool{}
	add := func(names ...string) {
		for _, v := range names {
			v = domains.Normalize(v)
			if !strings.Contains(v, ".") || net.ParseIP(v) != nil {
				continue // empty, or an address: that one is covered wherever it stands
			}
			if r := registered(v); r != "" {
				v = r
			}
			have[v] = true
		}
	}
	for _, d := range domains.Load(s.St).Domains {
		add(d.Name)
	}
	for _, k := range []string{"host", "domain", "sub_base_url"} {
		add(s.St.GetSetting(k, ""))
	}
	nodes, _ := s.St.Nodes()
	for _, n := range nodes {
		add(n.Address, n.Domain)
		for _, x := range n.Names {
			add(x.Name)
		}
		bs := n.Bridge()
		add(bs.TLSDomain, bs.DNSZone, bs.Shutdown.PollCDN, bs.Shutdown.RDNSZone, bs.Shutdown.EmergencyDomain)
	}
	inbounds, _ := s.St.Inbounds()
	for _, in := range inbounds {
		// not "sni": with Reality and its like that is the site it looks like
		add(in.Str("host"), in.Str("address"), in.Str("xdnsDomain"))
	}
	if s.Sys != nil {
		host := domains.Normalize(s.Sys.Get().Hostname)
		add(host)
		if short, _, _ := strings.Cut(host, "."); hosted(short) {
			have[short] = true
		}
	}
	nets := s.entryNets()
	for _, id := range []string{entryTunnel, entryWorker} {
		_, host := s.edgeFor(id, nets[id])
		add(nets[id].Host, host)
	}
	out := make([]string, 0, len(have))
	for v := range have {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// hosted tells a machine name that a hosting company gave (vmi1234567,
// vps-1a2b3c4d), which also stands under a domain of theirs, from a word like
// "ubuntu" or "node1" that stands in the panel's own texts too.
func hosted(name string) bool {
	digits := 0
	for _, r := range name {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return digits >= 3 && digits < len(name)
}
