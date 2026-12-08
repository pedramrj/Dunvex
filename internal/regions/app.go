package regions

import "encoding/json"

// The Dunvex app (clients/) carries the profiles too, as regions.json in this
// folder, written from the profiles in regions.go so the panel and the app
// agree on them. TestAppFile fails when a profile changes and the file does
// not; rewrite it with
//
//	DUNVEX_WRITE_REGIONS=1 go test ./internal/regions -run TestAppFile
//
// and give the app the new copy. The app's own subscription format is to get
// the user's country, its direct lists and the sites its network watch tries
// from the panel (appCountry in internal/server), so the copy matters most to
// an app that has no subscription yet.

// AppFileVersion is the version of regions.json's format.
const AppFileVersion = 1

// AppFile is the profiles as the app carries them.
type AppFile struct {
	V         int          `json:"v"`
	Countries []AppCountry `json:"countries"` // in the panel's order
}

// AppCountry is one profile as the app uses it.
type AppCountry struct {
	Code    string            `json:"code"`    // ISO 3166-1 alpha-2, upper case
	Names   map[string]string `json:"names"`   // by language code; "en" is always there
	Updated string            `json:"updated"` // the newest finding behind the profile (YYYY-MM-DD)

	// Prefer and Avoid are presets (an ID, or "group:<group>" for a whole
	// family) to list first, best first, and last.
	Prefer []string `json:"prefer"`
	Avoid  []string `json:"avoid"`

	CDN       string   `json:"cdn"`       // how configs through Cloudflare's CDN fare there: good, mixed or poor
	Shutdowns []string `json:"shutdowns"` // how the internet was cut there: shutdown, whitelist, mobile

	Direct AppDirect `json:"direct"` // what goes straight from the device when direct routing is on
	DNS    AppDNS    `json:"dns"`
	Probes AppProbes `json:"probes"` // what the app's network watch tries
}

// AppDirect is the country's own sites and addresses.
type AppDirect struct {
	Geosite  []string `json:"geosite"`  // geosite.dat lists
	Geoip    string   `json:"geoip"`    // the geoip.dat code
	Suffixes []string `json:"suffixes"` // the country's own domains
}

// AppDNS are the resolvers for the country's own names.
type AppDNS struct {
	Domestic []string `json:"domestic"` // DNS-over-HTTPS; empty: the device's usual ones work there
}

// AppProbes are sites as https:// URLs: domestic ones are inside the
// country, foreign ones abroad and normally reachable from it.
type AppProbes struct {
	Domestic []string `json:"domestic"`
	Foreign  []string `json:"foreign"`
}

// App is every profile as the app carries it.
func App() AppFile {
	f := AppFile{V: AppFileVersion}
	for _, p := range All() {
		probes := p.Probes()
		f.Countries = append(f.Countries, AppCountry{
			Code:      p.Code,
			Names:     map[string]string{"en": p.Name, "fa": p.NameFa},
			Updated:   p.Updated,
			Prefer:    list(p.Prefer),
			Avoid:     list(p.Avoid),
			CDN:       p.CDN,
			Shutdowns: list(p.Shutdowns),
			Direct:    AppDirect{Geosite: list(p.Sites), Geoip: p.IP, Suffixes: list(p.Suffixes)},
			DNS:       AppDNS{Domestic: list(p.DNS)},
			Probes:    AppProbes{Domestic: list(probes["domestic"]), Foreign: list(probes["foreign"])},
		})
	}
	return f
}

// AppJSON is App as regions.json holds it.
func AppJSON() []byte {
	b, _ := json.MarshalIndent(App(), "", "  ")
	return append(b, '\n')
}

// list is a copy of a that is never nil, so the file has [] where a list is empty.
func list(a []string) []string { return append([]string{}, a...) }
