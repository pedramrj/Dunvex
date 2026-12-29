// Package routing holds the server's routing choices: what is blocked, how
// the served countries' own sites are handled ("domestic": Iran's, China's…,
// internal/regions), and what leaves through Cloudflare WARP.
package routing

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/pedramrj/dunvex/internal/regions"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/warp"
)

// Setting keys.
const (
	Key        = "routing"
	AccountKey = "warp_account"
)

// What the served countries' own sites do on the server.
const (
	DomesticDirect = "direct" // through the server's own address
	DomesticBlock  = "block"  // refused: the devices reach them themselves
	DomesticWarp   = "warp"
)

// What goes through WARP.
const (
	WarpOff   = "off"
	WarpSites = "sites"
	WarpAll   = "all"
)

// Settings are the routing choices.
type Settings struct {
	BlockAds       bool     `json:"blockAds"`
	BlockAdult     bool     `json:"blockAdult"`
	Domestic       string   `json:"domestic"`       // what the served countries' own sites do on the server
	ClientDomestic bool     `json:"clientDomestic"` // subscriptions send the user's country's sites straight from the device
	Warp           string   `json:"warp"`
	WarpGroups     []string `json:"warpGroups"`
	WarpDomains    []string `json:"warpDomains"`
	BlockDomains   []string `json:"blockDomains"`
	DirectDomains  []string `json:"directDomains"` // never through WARP
	Names          string   `json:"names"`         // how the servers look names up (resolver.Auto, HTTPS, System)

	// filtering (filter.go)
	Block    []string `json:"block"`    // site lists (filter ids) blocked for everyone
	BlockIPs []string `json:"blockIPs"` // addresses and networks blocked for everyone
	Notice   bool     `json:"notice"`   // a blocked web page shows the notice page instead of failing
	Kids     Kids     `json:"kids"`
	Ended    Ended    `json:"ended"`
	Guard    Guard    `json:"guard"`

	// Countries are the countries the panel serves (their own setting,
	// internal/regions): the server's domestic rule covers their sites.
	Countries []string `json:"-"`
}

// MarshalJSON writes the old names of the domestic choices as well, for node
// agents and API callers from before the countries.
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	return json.Marshal(struct {
		plain
		Iran       string `json:"iran"`
		ClientIran bool   `json:"clientIran"`
	}{plain(s), s.Domestic, s.ClientDomestic})
}

// UnmarshalJSON also reads the names these choices had when they were about
// Iran alone ("iran", "clientIran"), so saved settings and older API
// callers keep their meaning.
func (s *Settings) UnmarshalJSON(b []byte) error {
	type plain Settings
	if err := json.Unmarshal(b, (*plain)(s)); err != nil {
		return err
	}
	var old struct {
		Domestic       *string `json:"domestic"`
		ClientDomestic *bool   `json:"clientDomestic"`
		Iran           *string `json:"iran"`
		ClientIran     *bool   `json:"clientIran"`
	}
	if json.Unmarshal(b, &old) == nil {
		if old.Domestic == nil && old.Iran != nil {
			s.Domestic = *old.Iran
		}
		if old.ClientDomestic == nil && old.ClientIran != nil {
			s.ClientDomestic = *old.ClientIran
		}
	}
	return nil
}

// Group is a list of sites that can go through WARP together.
type Group struct {
	ID   string `json:"id"`
	Site string `json:"-"` // the geosite code
}

// Groups are the site lists offered for WARP, in display order.
var Groups = []Group{
	{"ai", "category-ai-!cn"}, // ChatGPT, Gemini, Claude, Copilot…
	{"google", "google"},
	{"youtube", "youtube"},
	{"netflix", "netflix"},
	{"disney", "disney"},
	{"spotify", "spotify"},
	{"meta", "meta"},
	{"x", "x"},
}

// Site lists used by the rules (the countries' own are in internal/regions).
const (
	SiteAds   = "category-ads-all"
	SiteAdult = "category-porn"
)

// GroupSite is the geosite code of a group id.
func GroupSite(id string) string {
	for _, g := range Groups {
		if g.ID == id {
			return g.Site
		}
	}
	return ""
}

// Defaults: everything direct, the users' own countries' sites direct on the devices too.
func Defaults() Settings {
	return Settings{Domestic: DomesticDirect, ClientDomestic: true, Warp: WarpOff, Kids: DefaultKids(), Ended: DefaultEnded(), Guard: DefaultGuard(),
		Countries: []string{regions.Default}}
}

// Load reads the settings (defaults when none were saved).
func Load(st *store.Store) Settings {
	s := Defaults()
	if raw := st.GetSetting(Key, ""); raw != "" {
		json.Unmarshal([]byte(raw), &s)
	}
	if s.Domestic == "" {
		s.Domestic = DomesticDirect
	}
	if s.Warp == "" {
		s.Warp = WarpOff
	}
	s.Countries = regions.Served(st.GetSetting)
	return s
}

// Account is the server's WARP device, nil when none is registered.
func Account(st *store.Store) *warp.Account {
	raw := st.GetSetting(AccountKey, "")
	if raw == "" {
		return nil
	}
	var a warp.Account
	if json.Unmarshal([]byte(raw), &a) != nil || a.PrivateKey == "" || a.PeerKey == "" {
		return nil
	}
	return &a
}

// SaveAccount stores (or, with nil, forgets) the WARP device.
func SaveAccount(st *store.Store, a *warp.Account) error {
	if a == nil {
		return st.SetSetting(AccountKey, "")
	}
	b, _ := json.Marshal(a)
	return st.SetSetting(AccountKey, string(b))
}

// UsesWarp reports whether any traffic is sent through WARP.
func (s Settings) UsesWarp() bool { return s.Warp != WarpOff || s.Domestic == DomesticWarp }

// Active reports whether the server applies rules beyond the basic ones
// (private addresses and BitTorrent), so every protocol should follow them.
func (s Settings) Active() bool {
	return s.BlockAds || s.BlockAdult || s.Domestic != DomesticDirect || s.UsesWarp() || len(s.BlockDomains) > 0 ||
		len(s.Block) > 0 || len(s.BlockIPs) > 0 || s.Kids.On || s.Ended.On || s.Guard.On
}

// WarpSiteCodes are the geosite codes sent through WARP.
func (s Settings) WarpSiteCodes() []string {
	if s.Warp != WarpSites {
		return nil
	}
	var out []string
	for _, id := range s.WarpGroups {
		if c := GroupSite(id); c != "" {
			out = append(out, c)
		}
	}
	return out
}

var domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// CleanDomains turns what people paste (URLs, *.example.com, one per line or
// comma) into bare domain names.
func CleanDomains(list []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range list {
		for _, d := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' || r == '،' }) {
			d = strings.ToLower(strings.TrimSpace(d))
			if strings.Contains(d, "://") {
				if u, err := url.Parse(d); err == nil {
					d = u.Hostname()
				}
			}
			d = strings.TrimPrefix(strings.TrimPrefix(d, "*."), ".")
			if i := strings.IndexAny(d, "/:"); i >= 0 {
				d = d[:i]
			}
			if d == "" || seen[d] {
				continue
			}
			if !domainRe.MatchString(d) || len(d) > 253 {
				return nil, fmt.Errorf("%q is not a domain name", d)
			}
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) > 500 {
		return nil, fmt.Errorf("at most 500 domains per list")
	}
	return out, nil
}

// Clean checks and normalises settings before they are saved.
func (s *Settings) Clean() error {
	switch s.Domestic {
	case DomesticDirect, DomesticBlock, DomesticWarp:
	case "":
		s.Domestic = DomesticDirect
	default:
		return fmt.Errorf("unknown choice for the countries' own sites: %s", s.Domestic)
	}
	switch s.Names {
	case resolver.Auto, resolver.HTTPS, resolver.System:
	default:
		return fmt.Errorf("unknown choice for looking names up: %s", s.Names)
	}
	w := s.WarpChoice()
	if err := w.Clean(); err != nil {
		return err
	}
	s.Warp, s.WarpGroups, s.WarpDomains, s.DirectDomains = w.Warp, w.WarpGroups, w.WarpDomains, w.DirectDomains
	var err error
	if s.BlockDomains, err = CleanDomains(s.BlockDomains); err != nil {
		return err
	}
	return s.cleanFilters()
}

// Save checks and stores the settings.
func Save(st *store.Store, s Settings) (Settings, error) {
	if err := s.Clean(); err != nil {
		return s, err
	}
	b, _ := json.Marshal(s)
	s.Countries = regions.Served(st.GetSetting) // as Load reads them back
	return s, st.SetSetting(Key, string(b))
}
