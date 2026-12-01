package routing

// Filtering: site lists, domains and addresses blocked for everyone, a
// stricter set for users tagged as children, the notice page a blocked web
// page shows instead of an error, and the recharge notice users whose plan
// ended see for a few days. The rules run in Xray and sing-box; users with
// per-user rules (children, ended plans) get only those cores' protocols.

import (
	"fmt"
	"net"
	"strings"
)

// Filter is one site list that can be blocked.
type Filter struct {
	ID    string   `json:"id"`
	Sites []string `json:"-"` // geosite codes
}

// Filters are the lists offered, in display order (codes checked against the
// geosite.dat Dunvex installs: a code missing there would stop Xray).
var Filters = []Filter{
	{"adult", []string{SiteAdult}},
	{"ads", []string{SiteAds}},
	{"social", []string{"category-social-media-!cn"}},
	{"tiktok", []string{"tiktok"}},
	{"games", []string{"category-games-!cn"}},
	{"crypto", []string{"category-cryptocurrency"}},
	{"vpn", []string{"category-vpnservices", "category-proxy-tunnels", "category-anticensorship"}}, // other ways around the filter
	{"doh", []string{"category-doh"}}, // browsers' own DNS, which would skip the lists
	{"trackers", []string{"category-public-tracker"}},
}

// FilterSites are the geosite codes of filter ids (unknown ids are skipped).
func FilterSites(ids []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		for _, f := range Filters {
			if f.ID != id {
				continue
			}
			for _, c := range f.Sites {
				if !seen[c] {
					seen[c] = true
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func knownFilter(id string) bool {
	for _, f := range Filters {
		if f.ID == id {
			return true
		}
	}
	return false
}

// Kids are the rules for users tagged as children.
type Kids struct {
	On      bool     `json:"on"`
	Tag     string   `json:"tag"`     // the user tag that marks a child
	Block   []string `json:"block"`   // filter ids
	Domains []string `json:"domains"` // more domains
}

// Ended is what users whose plan ran out see for a while: their apps still
// connect, but only the panel's own pages open and web pages show the
// recharge notice.
type Ended struct {
	On    bool     `json:"on"`
	Days  int      `json:"days"`  // after the plan ran out (a data limit keeps it until recharged)
	Allow []string `json:"allow"` // more domains they may still open (a shop, support)
}

// Guard is the security warning: sites on threat lists (phishing, malware,
// scams) show a warning page with the reason first, and open only when the
// user chooses to go on.
type Guard struct {
	On      bool     `json:"on"`
	Lists   []string `json:"lists"`   // threat lists (GuardLists)
	Domains []string `json:"domains"` // more domains the owner flags
	Trust   []string `json:"trust"`   // domains never warned about
	Strict  bool     `json:"strict"`  // nobody may go on
	Minutes int      `json:"minutes"` // how long a choice to go on lasts
	Calm    bool     `json:"calm"`    // a quieter page instead of the alarming one
}

// GuardLists are the threat lists offered.
var GuardLists = []string{"threats", "fake"}

// DefaultGuard uses both lists; a choice to go on lasts half an hour.
func DefaultGuard() Guard { return Guard{Lists: []string{"threats", "fake"}, Minutes: 30} }

// GuardOn reports whether the warning has anything to warn about.
func (s Settings) GuardOn() bool {
	return s.Guard.On && (len(s.Guard.Lists) > 0 || len(s.Guard.Domains) > 0)
}

// DefaultKids blocks adult sites and the ways around the filter.
func DefaultKids() Kids { return Kids{Tag: "kids", Block: []string{"adult", "vpn", "doh"}} }

// DefaultEnded keeps users who ran out on the notice for three days.
func DefaultEnded() Ended { return Ended{Days: 3} }

// BlockSites are the site lists blocked for everyone (the older switches
// included).
func (s Settings) BlockSites() []string {
	ids := append([]string{}, s.Block...)
	if s.BlockAds {
		ids = append(ids, "ads")
	}
	if s.BlockAdult {
		ids = append(ids, "adult")
	}
	return FilterSites(ids)
}

// KidsTag is the tag that marks children, "" when the rules are off.
func (s Settings) KidsTag() string {
	if !s.Kids.On {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(s.Kids.Tag))
}

// NeedsNotice reports whether the notice page server must run.
func (s Settings) NeedsNotice() bool { return s.Notice || s.Kids.On || s.Ended.On || s.GuardOn() }

// CleanIPs checks addresses and networks (one per line or comma).
func CleanIPs(list []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range list {
		for _, v := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' || r == '،' }) {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			if ip := net.ParseIP(v); ip != nil {
				v = ip.String()
			} else if _, n, err := net.ParseCIDR(v); err == nil {
				v = n.String()
			} else {
				return nil, fmt.Errorf("%q is not an address or network", v)
			}
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) > 500 {
		return nil, fmt.Errorf("at most 500 addresses per list")
	}
	return out, nil
}

// cleanFilters checks the filter part of the settings.
func (s *Settings) cleanFilters() error {
	check := func(ids []string) ([]string, error) {
		var out []string
		seen := map[string]bool{}
		for _, id := range ids {
			if !knownFilter(id) {
				return nil, fmt.Errorf("unknown site list: %s", id)
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out, nil
	}
	var err error
	if s.Block, err = check(s.Block); err != nil {
		return err
	}
	if s.BlockIPs, err = CleanIPs(s.BlockIPs); err != nil {
		return err
	}
	if s.Kids.Tag = strings.ToLower(strings.TrimSpace(s.Kids.Tag)); s.Kids.Tag == "" {
		s.Kids.Tag = "kids"
	}
	if s.Kids.Block, err = check(s.Kids.Block); err != nil {
		return err
	}
	if s.Kids.Domains, err = CleanDomains(s.Kids.Domains); err != nil {
		return err
	}
	if s.Ended.Days < 1 || s.Ended.Days > 60 {
		s.Ended.Days = 3
	}
	if s.Ended.Allow, err = CleanDomains(s.Ended.Allow); err != nil {
		return err
	}
	var lists []string
	for _, id := range s.Guard.Lists {
		ok := false
		for _, g := range GuardLists {
			ok = ok || g == id
		}
		if !ok {
			return fmt.Errorf("unknown threat list: %s", id)
		}
		if !contains(lists, id) {
			lists = append(lists, id)
		}
	}
	s.Guard.Lists = lists
	if s.Guard.Domains, err = CleanDomains(s.Guard.Domains); err != nil {
		return err
	}
	if s.Guard.Trust, err = CleanDomains(s.Guard.Trust); err != nil {
		return err
	}
	if s.Guard.Minutes < 1 || s.Guard.Minutes > 1440 {
		s.Guard.Minutes = 30
	}
	return nil
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}
