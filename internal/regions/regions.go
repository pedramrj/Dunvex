// Package regions holds the country profiles: how each country filters the
// internet and what the panel does for users there (the order of their
// configs, the sites their apps reach directly, the DNS for those, what a
// relay in that country checks to tell a shutdown from a normal day, and what
// the panel tells the owner). Every claim behind a profile is dated and
// sourced in docs/COUNTRIES.md; Updated is the date of the newest one.
package regions

import (
	"sort"
	"strings"
)

// Default is the country users are counted in when nothing else says.
const Default = "IR"

// Techniques a censor was seen using (the panel names them, i18n-regions.ts).
const (
	TechFET       = "fet"        // passive blocking of fully encrypted traffic
	TechTLSinTLS  = "tls-in-tls" // TLS-inside-TLS detection
	TechSNI       = "sni"        // blocking by the TLS name
	TechQUIC      = "quic"       // QUIC or UDP blocked, throttled or filtered by name
	TechIPVolume  = "ip-volume"  // an address blocked after it carried a lot of traffic
	TechIPRanges  = "ip-ranges"  // whole address ranges blocked (hosting providers, CDNs)
	TechThrottle  = "throttle"   // throttling (a site, an app or foreign hosting)
	TechProtoFP   = "proto-fp"   // VPN protocols blocked by their fingerprint (WireGuard, OpenVPN)
	TechECH       = "ech"        // Encrypted ClientHello blocked
	TechWhitelist = "whitelist"  // only approved sites or addresses reachable
	TechMobile    = "mobile"     // mobile internet shut down
	TechShutdown  = "shutdown"   // the internet shut down, nationally or by region
	TechVoIP      = "voip"       // internet calls blocked
	TechDNS       = "dns"        // DNS tampering or blocked resolvers
	TechMITM      = "mitm"       // TLS interception with a state certificate
	TechVPNSites  = "vpn-sites"  // VPN providers' sites and apps blocked
	TechApps      = "apps"       // messaging and social apps blocked
)

// Camouflage advice keys, best first (the panel names them).
const (
	CamoSelf      = "self"      // Reality "steal oneself": the SNI is this server's own name
	CamoECH       = "ech"       // a CDN with ECH on
	CamoWhitelist = "whitelist" // names on the country's whitelist, through a relay inside it
	CamoFragment  = "fragment"  // the TLS fragment
	CamoPortHop   = "port-hop"  // Hysteria2 port hopping
	CamoRotate    = "rotate"    // move to a fresh address before it wears out
	CamoRelay     = "relay"     // a relay inside the country
)

// CDN ratings: how configs through Cloudflare's CDN fare in the country.
const (
	CDNGood  = "good"
	CDNMixed = "mixed"
	CDNPoor  = "poor"
)

// Profile is one country.
type Profile struct {
	Code    string `json:"code"` // ISO 3166-1 alpha-2, upper case
	Name    string `json:"name"`
	NameFa  string `json:"nameFa"`
	Updated string `json:"updated"` // the newest finding behind the profile (YYYY-MM-DD; the 1st when a source gives only the month)

	Techniques []string `json:"techniques"` // what the censor was seen doing (Tech*)
	Shutdowns  []string `json:"shutdowns"`  // how the internet was cut there (Tech* shutdown kinds)

	// Prefer lists presets (by ID, or "group:<group>") that the subscription
	// puts first for users there, best first; Avoid those it puts last
	// (reported detected there). Nothing is hidden: the order only helps.
	Prefer []string `json:"prefer"`
	Avoid  []string `json:"avoid"`

	CDN        string   `json:"cdn"`        // CDN* rating
	Camouflage []string `json:"camouflage"` // Camo* advice, best first
	SNIs       []string `json:"snis"`       // names reported on the country's whitelist (CamoWhitelist)

	// Sites are geosite.dat lists of the country's sites, Suffixes its own
	// domains (both go straight from the device when "domestic direct" is on);
	// IP is the geoip.dat code of its addresses.
	Sites    []string `json:"sites"`
	Suffixes []string `json:"suffixes"`
	IP       string   `json:"ip"`

	// DNS are DNS-over-HTTPS resolvers reachable from inside the country for
	// its own names (empty: the apps' usual ones work there).
	DNS []string `json:"dns,omitempty"`

	// Foreign and Domestic are sites (host:port) a relay in the country tries
	// to tell a normal day from filtering, a whitelist or a shutdown: Foreign
	// ones are hosted abroad and normally reachable from there, Domestic ones
	// inside the country.
	Foreign  []string `json:"foreign"`
	Domestic []string `json:"domestic"`

	TLD string `json:"tld"`           // the country's domain, for a relay's own name ("ir": relay.example.ir)
	ICP bool   `json:"icp,omitempty"` // a site served there needs a licence (China's ICP filing)

	Note    string `json:"note"` // the state of filtering in one line
	NoteFa  string `json:"noteFa"`
	Legal   string `json:"legal"` // what the owner should know; awareness, not legal advice
	LegalFa string `json:"legalFa"`
}

// LionSun is the flag of Iran in text: no emoji has the Lion and Sun, so a
// lion and a sun stand for it.
const LionSun = "\U0001F981\u2600\uFE0F"

// Flag is the country's emoji flag.
func (p *Profile) Flag() string { return Flag(p.Code) }

// Flag turns a country code into its emoji flag ("" for a bad code).
func Flag(code string) string {
	if strings.EqualFold(code, "IR") {
		return LionSun
	}
	if len(code) != 2 {
		return ""
	}
	var b strings.Builder
	for _, c := range strings.ToUpper(code) {
		if c < 'A' || c > 'Z' {
			return ""
		}
		b.WriteRune(0x1F1E6 + c - 'A')
	}
	return b.String()
}

// DomainHint is an example relay name on the country's own domain.
func (p *Profile) DomainHint() string { return "relay.example." + p.TLD }

// HasTechnique reports whether the censor was seen using t.
func (p *Profile) HasTechnique(t string) bool {
	for _, x := range p.Techniques {
		if x == t {
			return true
		}
	}
	return false
}

// Neutral is the rank of a preset the profile says nothing about.
const Neutral = 1000

// Rank is where a preset (id, of group) goes for users in the country: its
// place in Prefer, Neutral when the profile says nothing about it, and above
// Neutral when it is to be avoided. Lower comes first.
func (p *Profile) Rank(id, group string) int {
	if p == nil {
		return Neutral
	}
	for i, x := range p.Avoid {
		if x == id || (group != "" && x == "group:"+group) {
			return Neutral + 1 + i
		}
	}
	for i, x := range p.Prefer {
		if x == id || (group != "" && x == "group:"+group) {
			return i
		}
	}
	return Neutral
}

// Clean is a country code as the panel keeps it ("" when there is none).
func Clean(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// Get returns a country's profile (nil when there is none).
func Get(code string) *Profile { return byCode[Clean(code)] }

// Valid reports whether there is a profile for code.
func Valid(code string) bool { return Get(code) != nil }

// All returns every profile, in the order the panel lists them.
func All() []*Profile {
	out := make([]*Profile, len(profiles))
	for i := range profiles {
		out[i] = &profiles[i]
	}
	return out
}

// Codes are the codes of every profile.
func Codes() []string {
	out := make([]string, len(profiles))
	for i, p := range profiles {
		out[i] = p.Code
	}
	return out
}

// CleanList keeps the known codes of a list, once each, in the panel's order.
func CleanList(codes []string) []string {
	want := map[string]bool{}
	for _, c := range codes {
		if Valid(c) {
			want[Clean(c)] = true
		}
	}
	var out []string
	for _, p := range profiles {
		if want[p.Code] {
			out = append(out, p.Code)
		}
	}
	return out
}

var byCode = func() map[string]*Profile {
	m := map[string]*Profile{}
	for i := range profiles {
		m[profiles[i].Code] = &profiles[i]
	}
	return m
}()

// Probes are a country's domestic and foreign sites as https:// URLs, for
// apps that check the network themselves.
func (p *Profile) Probes() map[string][]string {
	url := func(hosts []string) []string {
		out := make([]string, 0, len(hosts))
		for _, h := range hosts {
			host, port, _ := strings.Cut(h, ":")
			if port != "" && port != "443" {
				host += ":" + port
			}
			out = append(out, "https://"+host+"/")
		}
		return out
	}
	return map[string][]string{"domestic": url(p.Domestic), "foreign": url(p.Foreign)}
}

// SortCodes sorts codes in the panel's order (unknown ones last, by code).
func SortCodes(codes []string) {
	pos := map[string]int{}
	for i, p := range profiles {
		pos[p.Code] = i
	}
	sort.SliceStable(codes, func(i, j int) bool {
		a, aok := pos[codes[i]]
		b, bok := pos[codes[j]]
		switch {
		case aok && bok:
			return a < b
		case aok != bok:
			return aok
		}
		return codes[i] < codes[j]
	})
}

// the usual foreign sites a relay tries (hosted abroad, no in-country copies
// in most of the countries below)
var foreignUsual = []string{"www.google.com:443", "www.microsoft.com:443", "www.apple.com:443", "www.cloudflare.com:443"}

// avoidVPN are the plain VPN protocols blocked by their fingerprint wherever
// VPNs are hunted (docs/COUNTRIES.md, "What works where").
var avoidVPN = []string{"wireguard", "openvpn", "openvpn-tcp"}

func with(a []string, more ...string) []string { return append(append([]string{}, a...), more...) }

// profiles: the panel lists them in this order. Sources: docs/COUNTRIES.md.
var profiles = []Profile{
	{
		Code: "IR", Name: "Iran", NameFa: "ایران", Updated: "2026-10-01",
		Techniques: []string{TechSNI, TechIPVolume, TechQUIC, TechProtoFP, TechDNS, TechWhitelist, TechMobile, TechShutdown, TechVPNSites, TechApps},
		Shutdowns:  []string{TechShutdown, TechWhitelist, TechMobile},
		Avoid:      avoidVPN, // WireGuard is blackholed after its handshake (net4people #628)
		CDN:        CDNGood,  // with ECH; without it the CDN is cut after the handshake (#676)
		Camouflage: []string{CamoSelf, CamoECH, CamoRotate, CamoPortHop, CamoRelay, CamoFragment},
		Sites:      []string{"category-ir"},
		Suffixes:   []string{"ir", "xn--mgba3a4f16a"},
		IP:         "ir",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.aparat.com:443", "www.digikala.com:443", "www.shaparak.ir:443", "www.irna.ir:443"},
		TLD:        "ir",
		Note:       "Whitelists and months-long shutdowns in 2026; Reality addresses wear out after ~50 GB; the CDN needs ECH.",
		NoteFa:     "لیست سفید و قطعی چندماهه از دی ۱۴۰۴؛ نشانی Reality بعد از حدود ۵۰ گیگ می‌سوزد؛ CDN بی ECH قطع می‌شود.",
		Legal:      "A Supreme Council of Cyberspace resolution (published Feb 2024) prohibits using unlicensed VPNs; it names no penalty, and whether it makes VPN use a crime is disputed.",
		LegalFa:    "مصوبهٔ شورای عالی فضای مجازی (منتشرشده بهمن ۱۴۰۲) استفاده از وی‌پی‌ان بی‌مجوز را ممنوع کرده؛ مجازاتی تعیین نکرده و جرم بودنش محل بحث است.",
	},
	{
		Code: "CN", Name: "China", NameFa: "چین", Updated: "2025-08-20",
		Techniques: []string{TechFET, TechSNI, TechQUIC, TechDNS, TechIPRanges, TechProtoFP, TechVPNSites, TechApps},
		Shutdowns:  []string{},
		// the GFW blocks fully encrypted traffic (Shadowsocks, VMess) passively
		// (USENIX Security 2023) and checks that an SNI resolves to the address
		// it is sent to (net4people #668): Reality stealing this server's own name
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp", "vless-reality-universal", "hysteria2", "anytls", "naive", "trojan-tls"},
		Avoid:      with(avoidVPN, "shadowsocks", "shadowsocks-2022", "vmess-ws", "vmess-kcp", "socks", "http"),
		CDN:        CDNMixed,
		Camouflage: []string{CamoSelf, CamoPortHop, CamoFragment},
		Sites:      []string{"cn"},
		Suffixes:   []string{"cn", "xn--fiqs8s", "xn--fiqz9s"},
		IP:         "cn",
		DNS:        []string{"https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query"}, // AliDNS and DNSPod by address: nothing to resolve first
		// Google is blocked; big sites with copies in China say nothing about the border
		Foreign:  []string{"github.com:443", "www.cloudflare.com:443", "www.python.org:443", "www.debian.org:443"},
		Domestic: []string{"www.baidu.com:443", "www.qq.com:443", "www.taobao.com:443", "www.gov.cn:443"},
		TLD:      "cn", ICP: true,
		Note:    "The Great Firewall blocks fully encrypted traffic, filters QUIC by name and checks SNIs against DNS; it blocked all of port 443 for 74 minutes on 20 Aug 2025.",
		NoteFa:  "دیوار آتشین ترافیک کاملاً رمزشده را می‌بندد، QUIC را با نام فیلتر می‌کند و SNI را با DNS می‌سنجد؛ ۲۹ مرداد ۱۴۰۴ کل پورت ۴۴۳ را ۷۴ دقیقه بست.",
		Legal:   "MIIT's January 2017 notice requires a licence to provide VPN services; it targets providers, but local rules (Chongqing) penalise users. A site served in mainland China needs an ICP filing, so a domain for emergency configs there needs one.",
		LegalFa: "بخشنامهٔ ژانویهٔ ۲۰۱۷ وزارت صنعت و فناوری ارائهٔ وی‌پی‌ان را مجوزدار کرده؛ هدفش ارائه‌دهنده‌هاست ولی قواعد محلی (چونگ‌چینگ) کاربر را هم جریمه می‌کند. سایتی که در چین سرو شود ثبت ICP می‌خواهد؛ دامنهٔ کانفیگ‌های اضطراری آن‌جا هم.",
	},
	{
		Code: "RU", Name: "Russia", NameFa: "روسیه", Updated: "2026-04-07",
		Techniques: []string{TechProtoFP, TechThrottle, TechIPRanges, TechECH, TechSNI, TechWhitelist, TechMobile, TechVPNSites, TechApps},
		Shutdowns:  []string{TechMobile, TechWhitelist},
		// TSPU spots WireGuard and OpenVPN; AmneziaWG and Reality are what reports
		// say still works; Cloudflare is throttled to ~16 KB a connection
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp", "vless-reality-universal", "amneziawg", "trojan-reality"},
		Avoid:      with(avoidVPN, "group:cdn"),
		CDN:        CDNPoor,
		Camouflage: []string{CamoRelay, CamoWhitelist, CamoSelf, CamoRotate},
		SNIs:       []string{"vk.com", "ya.ru", "www.gosuslugi.ru"},
		Sites:      []string{"category-ru"},
		Suffixes:   []string{"ru", "su", "xn--p1ai"},
		IP:         "ru",
		Foreign:    foreignUsual,
		Domestic:   []string{"ya.ru:443", "vk.com:443", "www.gosuslugi.ru:443", "www.sberbank.ru:443"},
		TLD:        "ru",
		Note:       "TSPU boxes block WireGuard and OpenVPN, freeze foreign-hosted connections after ~16 KB and block Cloudflare's ECH; mobile shutdowns with whitelists in at least 74 regions.",
		NoteFa:     "جعبه‌های TSPU وایرگارد و اوپن‌وی‌پی‌ان را می‌بندند، اتصال به هاستینگ خارجی را بعد از حدود ۱۶ کیلوبایت متوقف می‌کنند و ECH کلادفلر را می‌بندند؛ قطع اینترنت موبایل با لیست سفید در دست‌کم ۷۴ منطقه.",
		Legal:      "Advertising VPNs is banned since 1 Mar 2024; since 1 Sep 2025 searching for \"extremist\" material is fined and using a VPN is an aggravating circumstance in crimes. Roskomnadzor reported 469 VPN services blocked (Feb 2026).",
		LegalFa:    "تبلیغ وی‌پی‌ان از ۱۱ اسفند ۱۴۰۲ ممنوع است؛ از ۱۰ شهریور ۱۴۰۴ جست‌وجوی محتوای «افراطی» جریمه دارد و استفاده از وی‌پی‌ان در جرم‌ها عامل تشدید است. روس‌کام‌نادزور گفته ۴۶۹ سرویس وی‌پی‌ان را بسته است (بهمن ۱۴۰۴).",
	},
	{
		Code: "TM", Name: "Turkmenistan", NameFa: "ترکمنستان", Updated: "2025-08-01",
		Techniques: []string{TechDNS, TechSNI, TechIPRanges, TechVPNSites, TechProtoFP, TechApps},
		Shutdowns:  []string{TechShutdown},
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp", "vless-reality-universal"},
		Avoid:      with(avoidVPN, "group:cdn"),
		CDN:        CDNPoor, // whole ranges of big providers blocked (3 billion addresses unblocked in 2024, blocked again)
		Camouflage: []string{CamoSelf, CamoRotate, CamoRelay},
		Sites:      []string{"category-tm"},
		Suffixes:   []string{"tm"},
		IP:         "tm",
		Foreign:    []string{"www.microsoft.com:443", "www.apple.com:443", "www.bing.com:443", "www.amazon.com:443"},
		Domestic:   []string{"www.turkmenistan.gov.tm:443", "www.tmcell.tm:443", "turkmenportal.com:443", "www.saglyk.gov.tm:443"},
		TLD:        "tm",
		Note:       "Over 122,000 domains blocked (2023 study) and whole address ranges; VPNs are hunted and sold on a gray market.",
		NoteFa:     "بیش از ۱۲۲ هزار دامنه (پژوهش ۲۰۲۳) و بازه‌های کامل نشانی بسته است؛ وی‌پی‌ان را تعقیب می‌کنند و در بازار سیاه می‌فروشند.",
		Legal:      "Authorities cut off homes that often use VPNs until their users sign a promise not to, and search phones (HRW World Report 2025).",
		LegalFa:    "حکومت اینترنت خانه‌هایی را که زیاد وی‌پی‌ان به کار می‌برند قطع می‌کند تا کاربرانش تعهد بدهند دیگر به کار نبرند، و گوشی‌ها را می‌گردد (گزارش جهانی دیده‌بان حقوق بشر ۲۰۲۵).",
	},
	{
		Code: "MM", Name: "Myanmar", NameFa: "میانمار", Updated: "2025-07-30",
		Techniques: []string{TechVPNSites, TechProtoFP, TechApps, TechShutdown, TechMobile},
		Shutdowns:  []string{TechShutdown, TechMobile},
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp", "hysteria2"},
		Avoid:      avoidVPN,
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf, CamoRelay},
		Suffixes:   []string{"mm"},
		IP:         "mm",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.mpt.com.mm:443", "www.atom.com.mm:443", "www.mytel.com.mm:443", "www.kbzbank.com:443"},
		TLD:        "mm",
		Note:       "VPNs blocked since mid-2024; more than 130 regional blackouts in 2024.",
		NoteFa:     "وی‌پی‌ان از نیمهٔ ۲۰۲۴ بسته است؛ بیش از ۱۳۰ قطعی منطقه‌ای در ۲۰۲۴.",
		Legal:      "The 2025 Cybersecurity Law punishes unauthorised VPN services with up to six months in prison and fines; reports disagree on whether users are liable.",
		LegalFa:    "قانون امنیت سایبری ۲۰۲۵ ارائهٔ وی‌پی‌ان بی‌مجوز را تا شش ماه زندان و جریمه دارد؛ گزارش‌ها دربارهٔ مسئولیت کاربر یکی نیستند.",
	},
	{
		Code: "PK", Name: "Pakistan", NameFa: "پاکستان", Updated: "2025-11-13",
		Techniques: []string{TechSNI, TechProtoFP, TechVPNSites, TechApps, TechThrottle},
		Shutdowns:  []string{TechMobile},
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp", "hysteria2"},
		Avoid:      avoidVPN,
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf, CamoFragment},
		Suffixes:   []string{"pk"},
		IP:         "pk",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.pta.gov.pk:443", "www.nadra.gov.pk:443", "www.daraz.pk:443", "www.jazz.com.pk:443"},
		TLD:        "pk",
		Note:       "A national firewall blocks unregistered VPNs; X was blocked from Feb 2024 to May 2025 (TLS timeouts after the ClientHello).",
		NoteFa:     "دیوار آتش ملی وی‌پی‌ان‌های ثبت‌نشده را می‌بندد؛ ایکس از بهمن ۱۴۰۲ تا اردیبهشت ۱۴۰۴ بسته بود.",
		Legal:      "The PTA requires VPNs to be registered and licenses VPN providers (first licences Nov 2025).",
		LegalFa:    "سازمان مخابرات پاکستان ثبت وی‌پی‌ان را الزامی کرده و به ارائه‌دهنده‌ها مجوز می‌دهد (اولین مجوزها آبان ۱۴۰۴).",
	},
	{
		Code: "TR", Name: "Turkey", NameFa: "ترکیه", Updated: "2025-09-08",
		Techniques: []string{TechThrottle, TechSNI, TechDNS, TechVPNSites, TechApps},
		Shutdowns:  []string{TechThrottle},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf, CamoECH},
		Suffixes:   []string{"tr"},
		IP:         "tr",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.turkiye.gov.tr:443", "www.trendyol.com:443", "www.hepsiburada.com:443", "www.sahibinden.com:443"},
		TLD:        "com.tr",
		Note:       "Social media throttled during protests (42 hours in March 2025, again in September); 27 VPN providers restricted.",
		NoteFa:     "شبکه‌های اجتماعی در اعتراض‌ها کند می‌شوند (۴۲ ساعت در اسفند ۱۴۰۳ و باز در شهریور ۱۴۰۴)؛ ۲۷ ارائه‌دهندهٔ وی‌پی‌ان محدود شده‌اند.",
		Legal:      "Access to 27 VPN providers is restricted; the law lets authorities throttle platforms by bandwidth.",
		LegalFa:    "دسترسی به ۲۷ ارائه‌دهندهٔ وی‌پی‌ان محدود است؛ قانون اجازهٔ کند کردن پهنای باند سکوها را می‌دهد.",
	},
	{
		Code: "AE", Name: "United Arab Emirates", NameFa: "امارات", Updated: "2025-12-01",
		Techniques: []string{TechVoIP, TechSNI, TechDNS, TechVPNSites},
		Shutdowns:  []string{},
		Avoid:      avoidVPN,
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"ae", "xn--mgbaam7a8h"},
		IP:         "ae",
		Foreign:    foreignUsual,
		Domestic:   []string{"u.ae:443", "www.etisalat.ae:443", "www.du.ae:443", "www.emiratesnbd.com:443"},
		TLD:        "ae",
		Note:       "WhatsApp and other internet calls are blocked; only licensed operators and approved apps may offer VoIP.",
		NoteFa:     "تماس واتس‌اپ و دیگر تماس‌های اینترنتی بسته است؛ فقط اپراتورهای مجاز و اپ‌های تأییدشده VoIP دارند.",
		Legal:      "Using a VPN to reach blocked services may count as an offence under the cybercrime law; reported fines run to AED 500,000 or more (vendor sources, unverified).",
		LegalFa:    "استفاده از وی‌پی‌ان برای سرویس‌های بسته ممکن است طبق قانون جرایم سایبری جرم باشد؛ جریمه‌های گزارش‌شده تا ۵۰۰ هزار درهم و بیشتر است (منابع تجاری، تأییدنشده).",
	},
	{
		Code: "SA", Name: "Saudi Arabia", NameFa: "عربستان سعودی", Updated: "2017-09-20",
		Techniques: []string{TechVoIP, TechSNI, TechDNS, TechVPNSites},
		Shutdowns:  []string{},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"sa", "xn--mgberp4a5d4ar"},
		IP:         "sa",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.my.gov.sa:443", "www.stc.com.sa:443", "www.alrajhibank.com.sa:443", "www.absher.sa:443"},
		TLD:        "sa",
		Note:       "Internet calls that meet the regulator's rules were unblocked on 20 Sep 2017, and are monitored.",
		NoteFa:     "تماس‌های اینترنتیِ مطابق قواعد رگولاتور از ۲۹ شهریور ۱۳۹۶ باز شد و پایش می‌شود.",
		Legal:      "Our sources say nothing on VPN use itself; the regulator said it would monitor internet calls.",
		LegalFa:    "منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند؛ رگولاتور گفته تماس‌های اینترنتی را پایش می‌کند.",
	},
	{
		Code: "QA", Name: "Qatar", NameFa: "قطر", Updated: "2017-10-01",
		Techniques: []string{TechVoIP},
		Shutdowns:  []string{},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"qa", "xn--wgbl6a"},
		IP:         "qa",
		Foreign:    foreignUsual,
		Domestic:   []string{"hukoomi.gov.qa:443", "www.ooredoo.qa:443", "www.qnb.com:443", "www.vodafone.qa:443"},
		TLD:        "qa",
		Note:       "WhatsApp, Skype, FaceTime and other internet calls are reported blocked (reports since 2017, enforcement uneven).",
		NoteFa:     "تماس واتس‌اپ، اسکایپ، فیس‌تایم و دیگر تماس‌های اینترنتی بسته گزارش شده (گزارش‌ها از ۲۰۱۷، اجرای نامنظم).",
		Legal:      "No official statement explains the VoIP block; our sources say nothing on VPN use.",
		LegalFa:    "هیچ بیانیهٔ رسمی بستن VoIP را توضیح نداده؛ منابع ما دربارهٔ وی‌پی‌ان چیزی نمی‌گویند.",
	},
	{
		Code: "OM", Name: "Oman", NameFa: "عمان", Updated: "2024-12-01",
		Techniques: []string{TechVoIP},
		Shutdowns:  []string{},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"om", "xn--mgb9awbf"},
		IP:         "om",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.omantel.om:443", "www.oman.om:443", "www.bankmuscat.com:443", "www.ooredoo.om:443"},
		TLD:        "om",
		Note:       "WhatsApp calls reported working without a VPN since December 2024, without an official change.",
		NoteFa:     "تماس واتس‌اپ از آذر ۱۴۰۳ بی وی‌پی‌ان کار می‌کند، بی هیچ اعلام رسمی.",
		Legal:      "The regulator has not announced a change to VoIP rules; our sources say nothing on VPN use.",
		LegalFa:    "رگولاتور تغییری در قواعد VoIP اعلام نکرده؛ منابع ما دربارهٔ وی‌پی‌ان چیزی نمی‌گویند.",
	},
	{
		Code: "EG", Name: "Egypt", NameFa: "مصر", Updated: "2025-02-01",
		Techniques: []string{TechVoIP, TechSNI, TechVPNSites, TechApps},
		Shutdowns:  []string{},
		Avoid:      avoidVPN,
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"eg", "xn--wgbh1c"},
		IP:         "eg",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.we.com.eg:443", "www.ahram.org.eg:443", "www.cbe.org.eg:443", "digital.gov.eg:443"},
		TLD:        "eg",
		Note:       "Hundreds of news and VPN sites blocked; internet calls blocked on mobile networks (a plan to lift the ban was announced in late 2024 but not carried out).",
		NoteFa:     "صدها سایت خبری و وی‌پی‌ان بسته است؛ تماس اینترنتی روی شبکهٔ موبایل بسته است (برنامهٔ رفعش اواخر ۲۰۲۴ اعلام شد ولی اجرا نشد).",
		Legal:      "Rated Not Free (Freedom House 2025): users are arrested over online content; VPN sites have been blocked since 2017.",
		LegalFa:    "«نه‌آزاد» در گزارش فریدم هاوس ۲۰۲۵: کاربران برای محتوای آنلاین بازداشت می‌شوند؛ سایت‌های وی‌پی‌ان از ۲۰۱۷ بسته‌اند.",
	},
	{
		Code: "BY", Name: "Belarus", NameFa: "بلاروس", Updated: "2025-09-04",
		Techniques: []string{TechDNS, TechSNI, TechIPRanges, TechVPNSites, TechApps, TechShutdown},
		Shutdowns:  []string{TechShutdown},
		Prefer:     []string{"vless-reality-vision", "vless-reality-xhttp"},
		Avoid:      avoidVPN,
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf, CamoRotate},
		Suffixes:   []string{"by", "xn--90ais"},
		IP:         "by",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.belta.by:443", "www.onliner.by:443", "www.belarusbank.by:443", "www.president.gov.by:443"},
		TLD:        "by",
		Note:       "Over 14,000 web resources blocked; known VPN addresses and ports blocked around the January 2025 election; all traffic abroad passes the state operator's gateways.",
		NoteFa:     "بیش از ۱۴ هزار منبع وب بسته است؛ دور انتخابات بهمن ۱۴۰۳ نشانی و پورت وی‌پی‌ان‌های شناخته‌شده بسته شد؛ همهٔ ترافیک خارج از دروازه‌های اپراتور دولتی می‌گذرد.",
		Legal:      "A 4 Sep 2025 resolution sets how sites are blocked during investigations; Freedom House 2025 scores Belarus 20/100.",
		LegalFa:    "مصوبهٔ ۱۳ شهریور ۱۴۰۴ روال بستن سایت‌ها در تحقیقات را تعیین کرده؛ امتیاز بلاروس در فریدم هاوس ۲۰۲۵: ۲۰ از ۱۰۰.",
	},
	{
		Code: "VN", Name: "Vietnam", NameFa: "ویتنام", Updated: "2025-07-10",
		Techniques: []string{TechDNS, TechSNI, TechApps},
		Shutdowns:  []string{},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"vn"},
		IP:         "vn",
		Foreign:    foreignUsual,
		Domestic:   []string{"vnexpress.net:443", "www.vietcombank.com.vn:443", "zalo.me:443", "chinhphu.vn:443"},
		TLD:        "vn",
		Note:       "Telegram was blocked from May to July 2025 (unevenly: its web version stayed open on some networks).",
		NoteFa:     "تلگرام از خرداد تا تیر ۱۴۰۴ بسته بود (نامنظم: نسخهٔ وبش روی برخی شبکه‌ها باز ماند).",
		Legal:      "Telcos were ordered to block Telegram on 21 May 2025; Freedom House reports growing penalties for users and journalists.",
		LegalFa:    "۳۱ اردیبهشت ۱۴۰۴ به اپراتورها دستور بستن تلگرام داده شد؛ فریدم هاوس از مجازات‌های فزاینده برای کاربران و روزنامه‌نگاران خبر می‌دهد.",
	},
	{
		Code: "UZ", Name: "Uzbekistan", NameFa: "ازبکستان", Updated: "2025-05-31",
		Techniques: []string{TechSNI, TechApps, TechShutdown, TechMobile},
		Shutdowns:  []string{TechShutdown, TechMobile},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"uz"},
		IP:         "uz",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.gov.uz:443", "my.gov.uz:443", "kun.uz:443", "uzum.uz:443"},
		TLD:        "uz",
		Note:       "Rated Not Free (29/100, Freedom House 2025); 1,389 online items banned as extremist, the websites among them blocked; Karakalpakstan's internet was cut during the July 2022 protests.",
		NoteFa:     "«نه‌آزاد» (۲۹ از ۱۰۰، فریدم هاوس ۲۰۲۵)؛ ۱۳۸۹ مورد آنلاین «افراطی» ممنوع شده و سایت‌هایشان بسته است؛ اینترنت قره‌قالپاقستان در اعتراض‌های تیر ۱۴۰۱ قطع شد.",
		Legal:      "Freedom House documents site blocking and extensive surveillance; our sources say nothing on VPN use itself.",
		LegalFa:    "فریدم هاوس از بستن سایت‌ها و نظارت گسترده می‌گوید؛ منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند.",
	},
	{
		Code: "KZ", Name: "Kazakhstan", NameFa: "قزاقستان", Updated: "2024-06-01",
		Techniques: []string{TechMITM, TechSNI, TechVPNSites, TechShutdown},
		Shutdowns:  []string{TechShutdown},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"kz", "xn--80ao21a"},
		IP:         "kz",
		Foreign:    foreignUsual,
		Domestic:   []string{"egov.kz:443", "kaspi.kz:443", "www.gov.kz:443", "kolesa.kz:443"},
		TLD:        "kz",
		Note:       "TLS interception: a state root certificate in 2019, and interception certificates on at least 19 networks (OONI, June 2023 to June 2024); a national shutdown on 5–10 Jan 2022; at least 73 circumvention sites blocked.",
		NoteFa:     "شنود TLS: گواهی ریشهٔ دولتی در ۲۰۱۹ و گواهی‌های شنود روی دست‌کم ۱۹ شبکه (OONI، خرداد ۱۴۰۲ تا خرداد ۱۴۰۳)؛ قطع سراسری ۱۵ تا ۲۰ دی ۱۴۰۰؛ دست‌کم ۷۳ سایت دورزدن فیلتر بسته.",
		Legal:      "Never ask users to install a state root certificate (the Qaznet certificate): on a device that trusts one, configs relying on the device's certificates can be read. Reality checks its server's own key instead.",
		LegalFa:    "هرگز از کاربران نخواهید گواهی ریشهٔ دولتی (Qaznet) نصب کنند: روی دستگاهی که به آن اعتماد کند، کانفیگ‌هایی که به گواهی‌های دستگاه تکیه دارند خوانده می‌شوند. Reality به‌جایش کلید خود سرور را می‌سنجد.",
	},
	{
		Code: "VE", Name: "Venezuela", NameFa: "ونزوئلا", Updated: "2026-03-04",
		Techniques: []string{TechDNS, TechSNI, TechVPNSites, TechApps},
		Shutdowns:  []string{},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"ve"},
		IP:         "ve",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.cantv.com.ve:443", "www.bancodevenezuela.com:443", "www.patria.org.ve:443", "www.vtv.gob.ve:443"},
		TLD:        "ve",
		Note:       "X and Signal blocked since 8 Aug 2024; in January 2025, 21 VPN sites, Tor's site and 32 public DNS servers were blocked; most VPNs still work.",
		NoteFa:     "ایکس و سیگنال از ۱۸ مرداد ۱۴۰۳ بسته‌اند؛ دی ۱۴۰۳، ۲۱ سایت وی‌پی‌ان، سایت تور و ۳۲ سرور DNS عمومی بسته شد؛ بیشتر وی‌پی‌ان‌ها هنوز کار می‌کنند.",
		Legal:      "The state operator CANTV and the private ISPs apply the blocks; our sources report no prosecutions for VPN use.",
		LegalFa:    "اپراتور دولتی CANTV و اپراتورهای خصوصی فیلتر را اجرا می‌کنند؛ منابع ما از پیگرد برای وی‌پی‌ان خبری نمی‌دهند.",
	},
	{
		Code: "CU", Name: "Cuba", NameFa: "کوبا", Updated: "2025-05-30",
		Techniques: []string{TechSNI, TechShutdown, TechApps},
		Shutdowns:  []string{TechShutdown},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"cu"},
		IP:         "cu",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.etecsa.cu:443", "www.cubadebate.cu:443", "www.granma.cu:443", "www.ecured.cu:443"},
		TLD:        "cu",
		Note:       "One state operator (ETECSA) blocks independent news; disruptions follow protests; data got scarcer and dearer in May 2025.",
		NoteFa:     "یک اپراتور دولتی (ETECSA) رسانه‌های مستقل را می‌بندد؛ در اعتراض‌ها اختلال پیش می‌آید؛ از خرداد ۱۴۰۴ اینترنت کم‌حجم‌تر و گران‌تر شد.",
		Legal:      "Rated Not Free: internet users have been imprisoned over what they posted.",
		LegalFa:    "«نه‌آزاد»: کاربرانی برای نوشته‌هایشان زندانی شده‌اند.",
	},
	{
		Code: "ET", Name: "Ethiopia", NameFa: "اتیوپی", Updated: "2025-06-01",
		Techniques: []string{TechShutdown, TechMobile, TechApps},
		Shutdowns:  []string{TechShutdown, TechMobile},
		CDN:        CDNGood,
		Camouflage: []string{CamoSelf},
		Suffixes:   []string{"et"},
		IP:         "et",
		Foreign:    foreignUsual,
		Domestic:   []string{"www.ethiotelecom.et:443", "www.ena.et:443", "www.combanketh.et:443", "www.mint.gov.et:443"},
		TLD:        "et",
		Note:       "Amhara's internet was cut from Aug 2023 to Jul 2024; social media blocked in 2023; localized shutdowns in Oromia.",
		NoteFa:     "اینترنت امهره از مرداد ۱۴۰۲ تا تیر ۱۴۰۳ قطع بود؛ شبکه‌های اجتماعی در ۲۰۲۳ بسته شدند؛ قطعی‌های محلی در اورومیه.",
		Legal:      "At least 26 shutdowns since 2016 (Access Now); our sources say nothing on VPN use itself.",
		LegalFa:    "دست‌کم ۲۶ قطعی از ۲۰۱۶ (اکسس ناو)؛ منابع ما دربارهٔ خودِ استفاده از وی‌پی‌ان چیزی نمی‌گویند.",
	},
}

// Setting keys: the countries the panel serves (a comma list) and where users
// are counted when nothing else says.
const (
	ServedKey  = "regions_served"
	DefaultKey = "region_default"
	TagsKey    = "region_tags" // a country per user tag (JSON)
)

// Served is the countries the panel serves, as a setting reader gives them
// (Iran alone when nothing was chosen).
func Served(get func(key, def string) string) []string {
	list := CleanList(strings.Split(get(ServedKey, Default), ","))
	if len(list) == 0 {
		list = []string{Default}
	}
	return list
}

// DefaultOf is where users are counted when nothing else says: the chosen
// default when it is served, else the first served country.
func DefaultOf(get func(key, def string) string) string {
	served := Served(get)
	d := Clean(get(DefaultKey, Default))
	for _, c := range served {
		if c == d {
			return d
		}
	}
	return served[0]
}
