package routing

import (
	"encoding/json"
	"fmt"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/warp"
)

// ServersKey holds the WARP choices of the servers that do not follow the
// shared one, by server id: 0 is this server, the others are its nodes.
const ServersKey = "warp_servers"

// Choice is what one server sends through WARP.
type Choice struct {
	Warp          string   `json:"warp"`          // off, sites or all
	WarpGroups    []string `json:"warpGroups"`    // sites: the site lists
	WarpDomains   []string `json:"warpDomains"`   // sites: other domains
	DirectDomains []string `json:"directDomains"` // all: domains that never go through WARP
}

// WarpChoice is the WARP part of the settings.
func (s Settings) WarpChoice() Choice {
	return Choice{Warp: s.Warp, WarpGroups: s.WarpGroups, WarpDomains: s.WarpDomains, DirectDomains: s.DirectDomains}
}

// With puts a server's own WARP choice in place of the shared one. A server
// with WARP off sends nothing through it, the countries' own sites included.
func (s Settings) With(c Choice) Settings {
	s.Warp, s.WarpGroups, s.WarpDomains, s.DirectDomains = c.Warp, c.WarpGroups, c.WarpDomains, c.DirectDomains
	if s.Warp == WarpOff && s.Domestic == DomesticWarp {
		s.Domestic = DomesticDirect
	}
	return s
}

// Clean checks and normalises a choice.
func (c *Choice) Clean() error {
	switch c.Warp {
	case WarpOff, WarpSites, WarpAll:
	case "":
		c.Warp = WarpOff
	default:
		return fmt.Errorf("unknown WARP choice: %s", c.Warp)
	}
	var groups []string
	for _, g := range c.WarpGroups {
		if GroupSite(g) == "" {
			return fmt.Errorf("unknown site group: %s", g)
		}
		groups = append(groups, g)
	}
	c.WarpGroups = groups
	var err error
	if c.WarpDomains, err = CleanDomains(c.WarpDomains); err != nil {
		return err
	}
	if c.DirectDomains, err = CleanDomains(c.DirectDomains); err != nil {
		return err
	}
	if c.Warp == WarpSites && len(c.WarpGroups) == 0 && len(c.WarpDomains) == 0 {
		return fmt.Errorf("choose at least one site or domain for WARP, or send everything through it")
	}
	return nil
}

// Choices are the servers' own WARP choices.
func Choices(st *store.Store) map[int64]Choice {
	out := map[int64]Choice{}
	if raw := st.GetSetting(ServersKey, ""); raw != "" {
		json.Unmarshal([]byte(raw), &out)
	}
	for id, c := range out {
		if c.Warp == "" {
			c.Warp = WarpOff
			out[id] = c
		}
	}
	return out
}

// SaveChoices checks and stores the servers' own choices; none leaves every
// server on the shared one.
func SaveChoices(st *store.Store, choices map[int64]Choice) (map[int64]Choice, error) {
	out := make(map[int64]Choice, len(choices))
	for id, c := range choices {
		if err := c.Clean(); err != nil {
			return nil, err
		}
		out[id] = c
	}
	if len(out) == 0 {
		return out, st.SetSetting(ServersKey, "")
	}
	b, _ := json.Marshal(out)
	return out, st.SetSetting(ServersKey, string(b))
}

// For is what server id applies: the shared settings, with its own WARP
// choice when it has one. A node's store holds what the panel sent it, so
// there For(st, 0) is exactly that.
func For(st *store.Store, id int64) Settings {
	s := Load(st)
	if c, ok := Choices(st)[id]; ok {
		s = s.With(c)
	}
	return s
}

// Device is what may be shown of a WARP device: never its keys or token.
type Device struct {
	Transport string `json:"transport"` // masque or wireguard
	Type      string `json:"type"`
	AddressV4 string `json:"addressV4"`
	AddressV6 string `json:"addressV6"`
	Endpoint  string `json:"endpoint"`
	Created   int64  `json:"created"`
	License   bool   `json:"license"` // a WARP+ key is bound
}

// DeviceOf is what may be shown of a device, nil for none.
func DeviceOf(a *warp.Account) *Device {
	if a == nil {
		return nil
	}
	t := warp.WireGuard
	if a.Masque() {
		t = warp.MASQUE
	}
	return &Device{Transport: t, Type: a.Type, AddressV4: a.AddressV4, AddressV6: a.AddressV6, Endpoint: a.Endpoint, Created: a.Created, License: a.License != ""}
}
