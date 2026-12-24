package regions

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
)

var techniques = map[string]bool{TechFET: true, TechTLSinTLS: true, TechSNI: true, TechQUIC: true, TechIPVolume: true, TechIPRanges: true,
	TechThrottle: true, TechProtoFP: true, TechECH: true, TechWhitelist: true, TechMobile: true, TechShutdown: true, TechVoIP: true,
	TechDNS: true, TechMITM: true, TechVPNSites: true, TechApps: true}

var camouflage = map[string]bool{CamoSelf: true, CamoECH: true, CamoWhitelist: true, CamoFragment: true, CamoPortHop: true, CamoRotate: true, CamoRelay: true}

// The countries the task names are all there, Iran first.
func TestEveryCountry(t *testing.T) {
	want := []string{"IR", "CN", "RU", "TM", "MM", "PK", "TR", "AE", "SA", "QA", "OM", "EG", "BY", "VN", "UZ", "KZ", "VE", "CU", "ET"}
	got := Codes()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("codes = %v, want %v", got, want)
	}
	if Get(Default) == nil || Get("ir") == nil || Get(" ir ") == nil || Get("XX") != nil || Get("") != nil {
		t.Fatal("Get")
	}
}

func TestProfilesComplete(t *testing.T) {
	groups := map[string]bool{}
	for _, p := range protocol.All() {
		groups[p.Group] = true
	}
	for _, p := range All() {
		where := p.Code
		if Clean(p.Code) != p.Code || len(p.Code) != 2 || p.Flag() == "" {
			t.Errorf("%s: bad code", where)
		}
		for name, v := range map[string]string{"name": p.Name, "nameFa": p.NameFa, "note": p.Note, "noteFa": p.NoteFa, "legal": p.Legal, "legalFa": p.LegalFa, "tld": p.TLD} {
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s: no %s", where, name)
			}
		}
		if _, err := time.Parse("2006-01-02", p.Updated); err != nil {
			t.Errorf("%s: updated %q", where, p.Updated)
		}
		if p.IP != strings.ToLower(p.Code) {
			t.Errorf("%s: geoip code %q", where, p.IP)
		}
		if len(p.Suffixes) == 0 || p.Suffixes[0] != strings.ToLower(p.Code) {
			t.Errorf("%s: its own domain should come first: %v", where, p.Suffixes)
		}
		for _, x := range append(append([]string{}, p.Techniques...), p.Shutdowns...) {
			if !techniques[x] {
				t.Errorf("%s: unknown technique %q", where, x)
			}
		}
		for _, x := range p.Camouflage {
			if !camouflage[x] {
				t.Errorf("%s: unknown camouflage %q", where, x)
			}
		}
		if len(p.Camouflage) == 0 {
			t.Errorf("%s: no camouflage advice", where)
		}
		if p.CDN != CDNGood && p.CDN != CDNMixed && p.CDN != CDNPoor {
			t.Errorf("%s: cdn %q", where, p.CDN)
		}
		seen := map[string]bool{}
		for _, x := range append(append([]string{}, p.Prefer...), p.Avoid...) {
			if seen[x] {
				t.Errorf("%s: %q both preferred and avoided (or twice)", where, x)
			}
			seen[x] = true
			if g, ok := strings.CutPrefix(x, "group:"); ok {
				if !groups[g] {
					t.Errorf("%s: unknown group %q", where, g)
				}
			} else if protocol.Get(x) == nil {
				t.Errorf("%s: unknown preset %q", where, x)
			}
		}
		for _, list := range [][]string{p.Foreign, p.Domestic} {
			if len(list) < 3 {
				t.Errorf("%s: too few sites to check: %v", where, list)
			}
			for _, h := range list {
				host, port, err := net.SplitHostPort(h)
				if err != nil || host == "" || port != "443" {
					t.Errorf("%s: bad site %q", where, h)
				}
			}
		}
		for _, d := range p.DNS {
			if !strings.HasPrefix(d, "https://") {
				t.Errorf("%s: DNS %q is not DNS over HTTPS", where, d)
			}
		}
		if p.HasTechnique(TechWhitelist) && !hasCamo(p, CamoRelay) {
			t.Errorf("%s: a whitelist country needs the in-country relay advice", where)
		}
		pr := p.Probes()
		if len(pr["domestic"]) != len(p.Domestic) || !strings.HasPrefix(pr["foreign"][0], "https://") || strings.Contains(pr["foreign"][0], ":443") {
			t.Errorf("%s: probes %v", where, pr)
		}
	}
	// China's foreign sites must not be blocked there or served from inside it
	for _, h := range Get("CN").Foreign {
		if strings.Contains(h, "google") || strings.Contains(h, "apple") || strings.Contains(h, "microsoft") {
			t.Errorf("CN: %s is blocked or has copies in China", h)
		}
	}
	if !Get("CN").ICP || Get("IR").ICP {
		t.Error("only China needs an ICP filing")
	}
}

func hasCamo(p *Profile, c string) bool {
	for _, x := range p.Camouflage {
		if x == c {
			return true
		}
	}
	return false
}

func TestRank(t *testing.T) {
	cn, ru := Get("CN"), Get("RU")
	if cn.Rank("vless-reality-vision", "reality") != 0 || cn.Rank("shadowsocks", "classic") <= Neutral || cn.Rank("tuic", "udp") != Neutral {
		t.Fatal("CN ranks")
	}
	if ru.Rank("vless-ws-tls", "cdn") <= Neutral || ru.Rank("amneziawg", "udp") >= Neutral {
		t.Fatal("RU: CDN configs go last, AmneziaWG first")
	}
	var none *Profile
	if none.Rank("x", "y") != Neutral {
		t.Fatal("nil profile")
	}
}

func TestHelpers(t *testing.T) {
	// no emoji has the Lion and Sun: a lion and a sun stand for the flag of Iran
	if ir := "\U0001F981\u2600\uFE0F"; Flag("IR") != ir || Flag("ir") != ir || Get("IR").Flag() != ir || Flag("DE") != "🇩🇪" || Flag("i") != "" || Flag("1R") != "" {
		t.Fatalf("flags: %q %q", Flag("IR"), Flag("DE"))
	}
	if got := CleanList([]string{"ru", "XX", "IR", "ir", " cn "}); strings.Join(got, ",") != "IR,CN,RU" {
		t.Fatalf("CleanList = %v", got)
	}
	c := []string{"ZZ", "RU", "IR", "AA"}
	SortCodes(c)
	if strings.Join(c, ",") != "IR,RU,AA,ZZ" {
		t.Fatalf("SortCodes = %v", c)
	}
	if Get("TR").DomainHint() != "relay.example.com.tr" || Get("IR").DomainHint() != "relay.example.ir" {
		t.Fatal("DomainHint")
	}
}
