package server

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/routing"
)

// domesticLists are one country's sites and addresses that subscriptions
// send straight from the device instead of through the VPN ("domestic
// direct"): its own domains, the geosite.dat lists of its sites and the
// geoip.dat list of its addresses (internal/regions).
type domesticLists struct {
	cc                           string // upper case, as Clash's GEOIP rule wants it
	suffix, full, keyword, regex []string
	cidr4                        []string // IPv4 only: keeps the profile small
}

var domesticCache struct {
	sync.Mutex
	key   string
	lists map[string]*domesticLists
}

// domesticDirect returns country p's lists when subscriptions should route
// its sites directly (nil when the owner turned that off).
func (s *Server) domesticDirect(p *regions.Profile) *domesticLists {
	if p == nil || !routing.Load(s.St).ClientDomestic {
		return nil
	}
	dir := ""
	if s.Mgr != nil {
		dir = s.Mgr.Xray.BinDir
	}
	site, ip := filepath.Join(dir, "geosite.dat"), filepath.Join(dir, "geoip.dat")
	key := ""
	for _, f := range []string{site, ip} {
		if st, err := os.Stat(f); err == nil {
			key += fmt.Sprintf("%d:%d;", st.Size(), st.ModTime().UnixNano())
		}
	}
	domesticCache.Lock()
	defer domesticCache.Unlock()
	if domesticCache.key != key || domesticCache.lists == nil {
		domesticCache.key, domesticCache.lists = key, map[string]*domesticLists{}
	}
	if l := domesticCache.lists[p.Code]; l != nil {
		return l
	}
	l := &domesticLists{cc: p.Code, suffix: append([]string{}, p.Suffixes...)} // the country's own domains, even without the lists
	if dir != "" {
		for _, code := range p.Sites {
			ds, err := geodata.Site(site, code)
			if err != nil {
				continue // this geosite.dat has no list for the country: its domains and addresses still go
			}
			for _, d := range ds {
				switch d.Kind {
				case geodata.Suffix:
					l.suffix = append(l.suffix, d.Value)
				case geodata.Full:
					l.full = append(l.full, d.Value)
				case geodata.Keyword:
					l.keyword = append(l.keyword, d.Value)
				case geodata.Regex:
					l.regex = append(l.regex, d.Value)
				}
			}
		}
		if nets, err := geodata.IP(ip, p.IP); err == nil {
			for _, n := range nets {
				if n.IP.To4() != nil && len(n.IP) == 4 {
					l.cidr4 = append(l.cidr4, n.String())
				}
			}
		}
	}
	domesticCache.lists[p.Code] = l
	return l
}

// singboxDomains is the domain part as a sing-box rule.
func (l *domesticLists) singboxDomains() obj {
	r := obj{"domain_suffix": l.suffix}
	if len(l.full) > 0 {
		r["domain"] = l.full
	}
	if len(l.keyword) > 0 {
		r["domain_keyword"] = l.keyword
	}
	if len(l.regex) > 0 {
		r["domain_regex"] = l.regex
	}
	return r
}

// xrayDomains is the domain part in Xray's rule syntax.
func (l *domesticLists) xrayDomains() []string {
	var out []string
	for _, d := range l.suffix {
		out = append(out, "domain:"+d)
	}
	for _, d := range l.full {
		out = append(out, "full:"+d)
	}
	out = append(out, l.keyword...) // a plain word matches as a keyword
	for _, d := range l.regex {
		out = append(out, "regexp:"+d)
	}
	return out
}

// clashRules are Clash Meta rule lines that send the country's sites direct.
// noResolve keeps the address rule from looking names up.
func (l *domesticLists) clashRules(noResolve bool) []string {
	var out []string
	for _, d := range l.suffix {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	for _, d := range l.full {
		out = append(out, "DOMAIN,"+d+",DIRECT")
	}
	for _, d := range l.keyword {
		out = append(out, "DOMAIN-KEYWORD,"+d+",DIRECT")
	}
	for _, d := range l.regex {
		out = append(out, "DOMAIN-REGEX,"+d+",DIRECT")
	}
	if noResolve {
		return append(out, "GEOIP,"+l.cc+",DIRECT,no-resolve")
	}
	return append(out, "GEOIP,"+l.cc+",DIRECT")
}

// clashDNS are the resolvers a Clash profile looks names up with: the
// country's own where the usual ones are blocked there (internal/regions).
func clashDNS(p *regions.Profile) []string {
	if p != nil && len(p.DNS) > 0 {
		return append([]string{}, p.DNS...)
	}
	return []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}
}
