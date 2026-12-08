package engine

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/regions"
)

// domesticSet is the served countries' own sites as this server can name
// them: the geosite.dat lists that are in the file (a missing one would stop
// Xray), the countries' own domains and the geoip.dat codes in the file.
type domesticSet struct {
	sites, suffixes, ips []string
}

func (d domesticSet) empty() bool {
	return len(d.sites) == 0 && len(d.suffixes) == 0 && len(d.ips) == 0
}

var datCodes struct {
	sync.Mutex
	m map[string]datCodesEntry
}

type datCodesEntry struct {
	size, mod int64
	have      map[string]bool
}

// codesIn is the set of codes in a .dat file (lower case), read once per change.
func codesIn(path string) map[string]bool {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	datCodes.Lock()
	defer datCodes.Unlock()
	if e, ok := datCodes.m[path]; ok && e.size == st.Size() && e.mod == st.ModTime().UnixNano() {
		return e.have
	}
	codes, err := geodata.Codes(path)
	if err != nil {
		return nil
	}
	have := make(map[string]bool, len(codes))
	for _, c := range codes {
		have[c] = true
	}
	if datCodes.m == nil {
		datCodes.m = map[string]datCodesEntry{}
	}
	datCodes.m[path] = datCodesEntry{st.Size(), st.ModTime().UnixNano(), have}
	return have
}

// domestic is the plan's served countries' own sites ("" lists without the .dat files).
func (rp *routePlan) domestic() domesticSet {
	var d domesticSet
	if rp.dat == "" {
		return d
	}
	sites, ips := codesIn(filepath.Join(rp.dat, "geosite.dat")), codesIn(filepath.Join(rp.dat, "geoip.dat"))
	for _, c := range rp.set.Countries {
		p := regions.Get(c)
		if p == nil {
			continue
		}
		for _, s := range p.Sites {
			if sites[s] {
				d.sites = append(d.sites, s)
			}
		}
		d.suffixes = append(d.suffixes, p.Suffixes...)
		if ips[p.IP] {
			d.ips = append(d.ips, p.IP)
		}
	}
	return d
}
