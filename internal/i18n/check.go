package i18n

// Checks a translation against its English sentence: the same values and
// markup inside, the right letters, and no English left by mistake. The
// tests of every surface (panel, users' pages, emergency pack, bot,
// presets) use them, so a missing or broken translation fails the build.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// markRe finds what a sentence carries that a translation must keep: printf
// verbs (%s, %[1]d, %.1f), placeholders ({n}, {plan}), tags (<b>, </a>,
// <a href="…">) and HTML entities.
var markRe = regexp.MustCompile(`%(?:\[\d+\])?\d*(?:\.\d+)?[sdvqxf]|%%|\{[A-Za-z0-9_]+\}|</?[a-zA-Z][a-zA-Z0-9]*(?:\s[^<>]*)?/?>|&[a-z]+;`)

// Marks are the values and markup in s, sorted.
func Marks(s string) []string {
	m := markRe.FindAllString(s, -1)
	sort.Strings(m)
	return m
}

// SameMarks reports whether tr carries exactly the values and markup of src.
func SameMarks(src, tr string) bool {
	a, b := Marks(src), Marks(tr)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Untranslatable are the names every language keeps as they are: the
// product, protocols, apps, networks and technical abbreviations
// (docs/LANGUAGES.md). letters takes the longer names out first, so a name
// inside another ("Cloudflare" in "Cloudflare Tunnel") goes with it.
var Untranslatable = []string{
	"Dunvex", "Velox", "VLESS", "VMess", "Trojan", "Shadowsocks", "ShadowTLS", "Reality", "Hysteria2", "Hysteria", "TUIC",
	"WireGuard", "AmneziaWG", "Amnezia", "OpenVPN Connect", "OpenVPN", "Xray-core", "Xray", "sing-box", "Psiphon", "Tor Browser", "Tor",
	"Hiddify", "v2rayNG", "v2rayN", "V2Box", "Happ", "Streisand", "NekoBox", "Karing", "Clash Meta", "Clash", "Mihomo", "FlClash",
	"Shadowrocket", "Stash", "Loon", "Surge", "Quantumult X", "Exclave", "Mierus", "Mieru", "NaiveProxy", "Naive", "Juicity",
	"Telegram", "MTProto", "TrustTunnel", "SlipNet", "DNSTT", "dnstt", "xDNS", "MASQUE", "ICMP", "WARP", "Cloudflare", "Fastly", "Gcore",
	"AnyTLS", "mKCP", "KCP", "SOCKS5", "SOCKS", "XDNS", "Gecko", "NetMod", "HTTP Injector", "Oblivion", "Orbot", "TestFlight", "DNSTT.XYZ",
	"Clash Verge Rev", "Clash Party", "mihomo", "AmneziaVPN", "OpenVPN GUI", "Tunnelblick", "JSON", "WebP", "JPG", "TRC20", "Tron", "Tether",
	"Snowflake", "obfs4", "meek", "Lantern", "Outline", "Google Play", "App Store", "GitHub", "Apple", "Google", "Bale", "Rubika", "Eitaa",
	"iPhone", "iPad", "iOS", "Android", "Windows", "macOS", "Linux", "Mac", "Chrome", "Firefox", "Safari",
	"ZarinPal", "USDT", "TRON", "TRC-20", "TronGrid", "TON", "Toncoin", "toncenter", "Tonkeeper", "TronLink", "Trust Wallet", "Binance",
	"PostgreSQL", "SQLite", "Hiddify Manager", "3x-ui", "Marzban", "Let's Encrypt", "ACME", "Pebble",
	"gRPC", "HTTPUpgrade", "SplitHTTP", "XHTTP", "WebSocket", "QUIC", "HTTP/3", "HTTP/2", "HTTPS", "HTTP", "TLS", "uTLS",
	"SNI", "ALPN", "CDN", "DNS", "DoH", "DoT", "UDP", "TCP", "IPv4", "IPv6", "IP", "ASN", "AS", "VPN", "VPS", "SSH",
	"URL", "QR", "API", "CSV", "JSON", "PNG", "HTML", "UUID", "ID", "TOTP", "OTP", "2FA", "MB", "GB", "TB", "KB",
	"Mbps", "Gbps", "ms", "UTC", "GMT", "Wi-Fi", "Wi‑Fi", "Bridge", "BBR", "MTU", "ECH", "XTLS", "Vision", "uuid",
	"Ping", "Slipstream", "VayDNS", "Geph", "Onion Browser", "WebTunnel", "Meek", "Riseup", "Gmail", "Conduit", "Salamander",
	"MySQL", "MariaDB", "3X-UI", "x-ui.db", "db.sqlite3", "Cloudflare Tunnel", "Cloudflare Worker", "Worker", "cloudflared", "workers.dev",
	"@BotFather", "BotFather", "Encrypted Client Hello", "Encrypted ClientHello", "ClientHello", "Client Hello", "Mux",
	"TCP Brutal", "tcp-brutal", "Brutal", "pgBackRest", "finalmask", "net4people", "Edge Certificates", "SSL/TLS", "stream-one",
	"Clash.Meta", "Clash Verge", "ClashMi", "DB-IP", "HttpOnly", "SameSite=Strict", "Estedad", "Vazirmatn", "Geist",
	"YouTube", "Netflix", "Disney+", "Spotify", "TikTok", "Instagram", "Facebook", "WhatsApp", "Twitter", "Grok",
	"ChatGPT", "Gemini", "Copilot", "HaGeZi", "CIDR", "Pedram", "AGPL", "Prometheus", "Grafana", "Slack", "Discord",
	"Webhooks", "Webhook", "HMAC-SHA256", "X-Dunvex-Signature", "Bearer", "geosite", "geoip", "systemctl",
	"ping", "Fake-TCP", "fake-TCP", "RTT", "base64",
	// Cloudflare dashboard names and token permissions, written as its dashboard shows them
	"Zone · DNS · Edit", "Zone · Zone Settings · Edit", "My Profile", "API Tokens", "Create Token", "Edit zone DNS",
	"Zone Resources", "Natural Earth",
	// the research the country profiles cite, and its licence
	"OONI Probe", "OONI", "Censored Planet", "GFW Report", "CC BY-NC-SA 4.0", "CC BY-NC-SA", "ICP", "ArvanCloud",
}

// byLength is Untranslatable with the longest names first.
var byLength = func() []string {
	s := append([]string(nil), Untranslatable...)
	sort.SliceStable(s, func(i, j int) bool { return len(s[i]) > len(s[j]) })
	return s
}()

// Same are the words a language writes as English does ("Port" in
// Turkish): a translation that equals one of them is not still in English.
var Same = map[string][]string{
	"tr": {"Port", "Panel", "Bot", "Disk", "Normal", "Beta"},
}

func (l Lang) same(s string) bool {
	for _, w := range Same[l.Code] {
		if s == w {
			return true
		}
	}
	return false
}

var dropRe = regexp.MustCompile(`https?://\S+|[\w.+-]+@[\w.-]+|\S+\.(?:com|org|net|io|ir|app)\S*`)

// letters are the letters of s once values, markup, links and the names
// every language keeps are taken out.
func letters(s string) []rune {
	// a soft hyphen only marks where a narrow label may break ("Cloud­flare")
	s = strings.ReplaceAll(s, "­", "")
	s = markRe.ReplaceAllString(s, " ")
	s = dropRe.ReplaceAllString(s, " ")
	for _, n := range byLength {
		s = strings.ReplaceAll(s, n, " ")
	}
	var out []rune
	for _, r := range s {
		if unicode.IsLetter(r) {
			out = append(out, r)
		}
	}
	return out
}

// KeptAsIs reports whether s may read the same in every language: it is
// only names, values, markup and at most a two-letter remainder.
func KeptAsIs(s string) bool { return len(letters(s)) <= 2 }

var scripts = map[string]*unicode.RangeTable{
	"Arab": unicode.Arabic, "Cyrl": unicode.Cyrillic, "Hans": unicode.Han, "Mymr": unicode.Myanmar, "Latn": unicode.Latin,
}

// ScriptShare is the share of the letters in s (see letters) written in
// l's script; -1 when s has none.
func (l Lang) ScriptShare(s string) float64 {
	rs := letters(s)
	if len(rs) == 0 {
		return -1
	}
	table := scripts[l.Script]
	var n, total float64
	for _, r := range rs {
		w := 1.0
		if unicode.Is(unicode.Han, r) {
			w = 2 // a character is a whole syllable, worth two or three Latin letters
		}
		total += w
		if table != nil && unicode.Is(table, r) {
			n += w
		}
	}
	return n / total
}

// PluralForms are the plural categories l's whole numbers fall into
// (Plural's answers): a sentence with a count needs one form for each.
func (l Lang) PluralForms() []string {
	switch l.Code {
	case "zh", "my":
		return []string{"other"}
	case "ru":
		return []string{"one", "few", "many"}
	case "ar":
		return []string{"zero", "one", "two", "few", "many", "other"}
	}
	return []string{"one", "other"}
}

// Exact reports whether l's plural form covers a single number (Arabic
// zero, one and two), whose sentence may say the number in words instead of
// carrying {n} ("خطان", two lines).
func (l Lang) Exact(form string) bool {
	return l.Code == "ar" && (form == "zero" || form == "one" || form == "two")
}

// CheckText checks one translation of an English sentence into l and says
// what is wrong with it, or "" when nothing is.
func (l Lang) CheckText(en, tr string) string {
	switch {
	case strings.TrimSpace(tr) == "" && strings.TrimSpace(en) != "":
		return "empty"
	case !SameMarks(en, tr):
		return fmt.Sprintf("values or markup differ: %v in English, %v here", Marks(en), Marks(tr))
	case tr == en && !KeptAsIs(en) && !l.same(en):
		return "still in English"
	}
	if l.Script != "Latn" {
		if share := l.ScriptShare(tr); share >= 0 && share < 0.5 && len(letters(tr)) > 3 {
			return fmt.Sprintf("only %.0f%% of its letters are in the %s script", share*100, l.Script)
		}
	}
	return ""
}

// the longest names first, so a name inside another ("Clash" in "Clash
// Verge Rev") is taken out with it
func init() {
	sort.SliceStable(Untranslatable, func(i, j int) bool { return len(Untranslatable[i]) > len(Untranslatable[j]) })
}
