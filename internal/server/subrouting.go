package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

// clashRules are Clash rule lines that send the country's sites direct.
// noResolve keeps the address rule from looking names up: it then serves the
// connections that come with an address, and a site of the country that is on
// none of its lists goes through the VPN.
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

// foreignDNS are the resolvers a profile asks for foreign names, through the
// VPN where the app can.
var foreignDNS = []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}

// nearDNS are the resolvers a device in country p asks without the VPN: the
// country's own where the usual ones are blocked there (internal/regions).
func nearDNS(p *regions.Profile) []string {
	if p != nil && len(p.DNS) > 0 {
		return p.DNS
	}
	return foreignDNS
}

// The Clash cores, as far as their DNS goes.
const (
	clashOld    = iota // asks every resolver directly, or is not known to do better
	clashMihomo        // sends its questions by the rules (respect-rules), and those for direct sites elsewhere
	clashStash         // sends its questions by the rules (follow-rule), and picks a resolver by a site list
)

// mihomoDNS is the first version with both respect-rules and
// direct-nameserver, of mihomo itself and of the apps that name themselves
// instead of the mihomo they hold (theirs of spring 2025 at the latest).
var mihomoDNS = []struct{ app, version string }{
	{"mihomo/", "1.19.0"}, {"clash.meta/", "1.19.0"},
	{"clashmetaforandroid/", "2.11.6"}, {"clash-verge/", "2.2.0"}, {"flclash/", "0.8.80"},
	{"mihomo.party/", "1.7.0"}, {"clashx meta/", "1.4.10"}, {"nyanpasu/", "2.0.0"},
}

// clashCore is the core of the app that fetched a Clash profile, by its
// User-Agent. A wrong guess must not cost anybody their names: an app nobody
// knows here counts as old.
func clashCore(r *http.Request) int {
	ua := strings.ToLower(r.UserAgent())
	if strings.Contains(ua, "stash") {
		// one that asks by the rules but has no proxy-server-nameserver would ask
		// for the server's own name through the server. It is there from iOS 3.6
		// and macOS 4.3 on, and the Mac went from 3.2 to 4.0: what lies between 4.0
		// and 4.3 is a Mac without it (stash.wiki, DNS server and release notes)
		v := uaVersion(ua, "stash/")
		if compareVersions(v, "3.6.0") >= 0 && compareVersions(v, "4.0.0") < 0 || compareVersions(v, "4.3.0") >= 0 {
			return clashStash
		}
		return clashOld
	}
	for _, m := range mihomoDNS {
		if v := uaVersion(ua, m.app); v != "" {
			if compareVersions(v, m.version) >= 0 {
				return clashMihomo
			}
			return clashOld
		}
	}
	if containsAny(ua, "mihomo", "clash.meta", "koala", "clash-party") {
		return clashMihomo // younger than that, or no version given
	}
	return clashOld
}

// clashDNS is the dns part of a Clash profile. A core that can sends the
// questions for foreign names through the VPN, by the profile's own rules, and
// asks the near resolvers only for what is opened without it: the VPN server's
// own name (a question that goes through the line it is asked for would never
// end) and the country's own sites. An old one asks the near resolvers, as it
// always did. cut: there is no line to ask through.
func clashDNS(core int, p *regions.Profile, cut bool) string {
	list := func(l []string) string { return "[" + strings.Join(l, ", ") + "]" }
	near := list(nearDNS(p))
	b := "dns:\n  enable: true\n  enhanced-mode: fake-ip\n"
	if core == clashOld || cut {
		return b + "  nameserver: " + near + "\n"
	}
	b += "  nameserver: " + list(foreignDNS) + "\n  proxy-server-nameserver: " + near + "\n"
	if core == clashMihomo {
		return b + "  respect-rules: true\n  direct-nameserver: " + near + "\n"
	}
	b += "  follow-rule: true\n"
	if p != nil && p.Code == "CN" {
		b += "  nameserver-policy:\n    \"geosite:cn\": " + near + "\n" // their CDNs then answer with an address in China
	}
	return b
}
