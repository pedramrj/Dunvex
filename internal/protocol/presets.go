// Package protocol defines every protocol preset Dunvex can serve and turns an
// inbound + its users into core configs, share links and client profiles.
package protocol

import (
	"encoding/base64"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/pedramrj/dunvex/internal/util"
)

// Field is one editable inbound parameter shown in the panel.
type Field struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	LabelFa string   `json:"labelFa"`
	Type    string   `json:"type"` // text | number | select | bool | secret
	Options []string `json:"options,omitempty"`
	// OptionLabels name the options in the panel (same order; empty: the values)
	OptionLabels   []string `json:"optionLabels,omitempty"`
	OptionLabelsFa []string `json:"optionLabelsFa,omitempty"`
	Advanced       bool     `json:"advanced,omitempty"`
	// Custom: the options of a select are suggestions, and the panel offers a
	// box for a value of the owner's own (CheckParams checks it)
	Custom      bool   `json:"custom,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Hint says what goes into the field (or its own box)
	Hint   string `json:"hint,omitempty"`
	HintFa string `json:"hintFa,omitempty"`
	// When: the field is shown only while this other (bool) field is on
	When string `json:"when,omitempty"`
	// Required: the protocol does nothing until it is filled in (the panel asks for it)
	Required bool `json:"required,omitempty"`
	// On: a new line starts with this switch on (one from before without it has it off)
	On bool `json:"on,omitempty"`
}

// Preset describes a ready-made protocol combination.
type Preset struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Engine      string  `json:"engine"` // xray | singbox | the engine of a sidecar or built-in server
	Group       string  `json:"group"`  // reality | cdn | udp | classic
	Desc        string  `json:"desc"`
	DescFa      string  `json:"descFa"`
	Network     string  `json:"network"` // tcp | udp
	DefaultPort int     `json:"defaultPort"`
	Security    string  `json:"security"` // reality | tls | none
	NeedsDomain bool    `json:"needsDomain"`
	Status      string  `json:"status"` // ready | beta
	Recommended bool    `json:"recommended"`
	Fields      []Field `json:"fields"`
	// the two marks (marks.go): who else than the server can read what passes,
	// and what somebody on the way takes it for
	Content string `json:"content,omitempty"`
	Looks   string `json:"looks"`

	// internal wiring
	proto     string // xray protocol / sing-box type
	transport string // raw | xhttp | grpc | ws | httpupgrade | kcp | hysteria
	flow      string
	alsoUDP   bool // a TCP protocol that also listens on UDP on its port (QUIC)
}

var (
	fSNI    = Field{Key: "sni", Label: "SNI", LabelFa: "SNI", Type: "text"}
	fTarget = Field{Key: "target", Label: "Reality target", LabelFa: "مقصد Reality", Type: "text"}
	fHop    = Field{Key: HopParam, Type: "text",
		Label:   "Port hopping: a UDP port range, e.g. 20000-50000 (empty: off). The apps change port every half minute, so a filter that slows down or cuts one UDP flow keeps losing it; the server sends the whole range to this port (Linux, nft or iptables)",
		LabelFa: "پرش پورت: یک بازهٔ پورت UDP، مثلاً 20000-50000 (خالی: خاموش). برنامه‌ها هر نیم دقیقه پورت را عوض می‌کنند، پس فیلتری که یک جریان UDP را کند یا قطع می‌کند مدام ردش را گم می‌کند؛ سرور همهٔ بازه را به همین پورت می‌فرستد (لینوکس، با nft یا iptables)"}
	fRecord   = Field{Key: "recordType", Label: "DNS record type of the answers (the apps must use the same; try another when a network's resolvers drop TXT)", LabelFa: "نوع رکورد DNS پاسخ‌ها (برنامه‌ها هم باید همین را بزنند؛ وقتی DNSهای یک شبکه TXT را رد می‌کنند نوع دیگری را امتحان کنید)", Type: "select", Options: VaydnsRecordTypes}
	fSelfSite = Field{Key: SelfSiteParam, Type: "bool",
		Label:   "Steal oneself: the SNI is this server's own domain (its DNS must point here and its certificate cover it), and probes see a real HTTPS site on this server. Passes checks that the name's DNS matches the server, which borrowing another site fails",
		LabelFa: "دزدیدن از خود: SNI دامنهٔ خود همین سرور است (DNS آن باید به این سرور اشاره کند و گواهی آن را پوشش دهد) و کاوشگرها یک سایت HTTPS واقعی روی همین سرور می‌بینند. از بررسی «یکی بودن DNS نام با سرور» رد می‌شود؛ قرض گرفتن سایت دیگران در این بررسی گیر می‌افتد"}
	fShortID  = Field{Key: "shortId", Label: "Short ID", LabelFa: "Short ID", Type: "text", Advanced: true}
	fPriv     = Field{Key: "privateKey", Label: "Private key", LabelFa: "کلید خصوصی", Type: "secret", Advanced: true}
	fPub      = Field{Key: "publicKey", Label: "Public key", LabelFa: "کلید عمومی", Type: "text", Advanced: true}
	fFP       = Field{Key: "fp", Label: "Fingerprint", LabelFa: "اثرانگشت", Type: "select", Options: []string{"chrome", "firefox", "safari", "edge", "ios", "android", "random", "randomized"}, Advanced: true}
	fPath     = Field{Key: "path", Label: "Path", LabelFa: "مسیر", Type: "text"}
	fHost     = Field{Key: "host", Label: "Host header", LabelFa: "هدر Host", Type: "text", Advanced: true}
	fService  = Field{Key: "serviceName", Label: "gRPC service", LabelFa: "سرویس gRPC", Type: "text"}
	fXMode    = Field{Key: "mode", Label: "XHTTP mode", LabelFa: "حالت XHTTP", Type: "select", Options: []string{"auto", "packet-up", "stream-up", "stream-one"}, Advanced: true}
	fAddress  = Field{Key: "address", Label: "Address in links (CDN / clean IP)", LabelFa: "آدرس در لینک (CDN / آی‌پی تمیز)", Type: "text", Advanced: true}
	fObfs     = Field{Key: "obfs", Label: "Obfuscation (hides that the traffic is QUIC)", LabelFa: "مبهم‌سازی (پنهان می‌کند که ترافیک QUIC است)", Type: "bool"}
	fObfsType = Field{Key: "obfsType", Label: "Obfuscation type", LabelFa: "نوع مبهم‌سازی", Type: "select", Options: []string{ObfsSalamander, ObfsGecko}, When: "obfs",
		OptionLabels:   []string{"Salamander", "Gecko (experimental): also splits the handshake"},
		OptionLabelsFa: []string{"Salamander", "Gecko (آزمایشی): دست‌دهی را هم تکه‌تکه می‌کند"},
		Hint:           "Gecko works only in recent apps: Hysteria 2.9.2, sing-box 1.14, Xray 26.6.1 and mihomo 1.19.26 or newer",
		HintFa:         "Gecko فقط در برنامه‌های تازه کار می‌کند: Hysteria از ۲٫۹٫۲، sing-box از ۱٫۱۴، Xray از ۲۶٫۶٫۱ و mihomo از ۱٫۱۹٫۲۶ به بعد"}
	fObfsPass  = Field{Key: "obfsPassword", Label: "Obfuscation password", LabelFa: "رمز مبهم‌سازی", Type: "secret", Advanced: true}
	fSSMethod  = Field{Key: "method", Label: "Cipher", LabelFa: "رمزنگاری", Type: "select", Options: []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"}}
	fSSClassic = Field{Key: "method", Label: "Cipher", LabelFa: "رمزنگاری", Type: "select", Options: []string{"chacha20-ietf-poly1305", "aes-256-gcm", "aes-128-gcm"}}
	fMTU       = Field{Key: "mtu", Label: "MTU", LabelFa: "MTU", Type: "number", Advanced: true}
	fTTHost    = Field{Key: "sni", Label: "Hostname (the site it looks like; your domain uses its real certificate)", LabelFa: "نام میزبان (سایتی که شبیهش دیده می‌شود؛ دامنهٔ خودتان با گواهی واقعی‌اش)", Type: "text"}
	fTTProto   = Field{Key: "protocol", Label: "Transport in the apps (HTTP/2 over TCP, HTTP/3 over QUIC)", LabelFa: "انتقال در برنامه‌ها (HTTP/2 روی TCP، HTTP/3 روی QUIC)", Type: "select", Options: TTProtocols}
	fTTHide    = Field{Key: "ttHide", Label: "Hide from probes: only the apps with this server's key reach it, anyone else sees the hostname's real site (TrustTunnel apps 1.3 or newer)", LabelFa: "پنهان از کاوشگرها: فقط برنامه‌هایی که کلید این سرور را دارند به آن می‌رسند و بقیه سایت واقعی همان نام را می‌بینند (برنامه‌های TrustTunnel نسخهٔ ۱٫۳ یا جدیدتر)", Type: "bool"}
	fTTAntiDPI = Field{Key: "antiDpi", Label: "Anti-DPI in the apps (splits the first packets)", LabelFa: "ضد DPI در برنامه‌ها (بسته‌های اول را تکه می‌کند)", Type: "bool", Advanced: true}
	fTTDNS     = Field{Key: "dns", Label: "DNS for the apps, asked through the tunnel (empty: tls://1.1.1.1)", LabelFa: "DNS برای برنامه‌ها که از داخل تونل پرسیده می‌شود (خالی: tls://1.1.1.1)", Type: "text", Advanced: true}
	fMQProto   = Field{Key: "protocol", Label: "HTTP version in the apps (the server takes both on its port)", LabelFa: "نسخهٔ HTTP در برنامه‌ها (سرور هر دو را روی پورتش می‌پذیرد)", Type: "select", Options: MasqueProtocols,
		OptionLabels:   []string{"HTTP/3 over QUIC (UDP)", "HTTP/2 over TCP, for networks that drop UDP"},
		OptionLabelsFa: []string{"HTTP/3 روی QUIC (UDP)", "HTTP/2 روی TCP، برای شبکه‌هایی که UDP را می‌بندند"}}
	fMQPath    = Field{Key: "path", Label: "Path (the apps ask for it; any other path gets 404)", LabelFa: "مسیر (برنامه‌ها همین را می‌خواهند؛ هر مسیر دیگری ۴۰۴ می‌گیرد)", Type: "text", Advanced: true}
	fMieruMux  = Field{Key: "multiplexing", Label: "Multiplexing in the apps (LOW suits most networks)", LabelFa: "مالتی‌پلکس در برنامه‌ها (LOW برای بیشتر شبکه‌ها مناسب است)", Type: "select", Options: MieruMux, Advanced: true}
	fCC        = Field{Key: "congestion", Label: "Congestion control", LabelFa: "کنترل ازدحام", Type: "select", Options: []string{"bbr", "cubic", "new_reno"}}
	fHandshake = Field{Key: "handshake", Label: "Handshake server", LabelFa: "سرور دست‌دهی", Type: "text"}
	fMasq      = Field{Key: "masquerade", Label: "Masquerade site", LabelFa: "سایت پوششی", Type: "text", Advanced: true}
	fXDNS      = Field{Key: "xdnsDomain", Label: "Tunnel domain (its NS record points to this server)", LabelFa: "دامنهٔ تونل (رکورد NS آن به این سرور اشاره می‌کند)", Type: "text", Required: true, Placeholder: "t.example.com"}
	fResolver  = Field{Key: "resolver", Label: "DNS resolver in links (direct = straight to this server)", LabelFa: "DNS در لینک‌ها (direct = مستقیم به همین سرور)", Type: "select", Options: []string{DefaultResolver, "1.1.1.1", "9.9.9.9", "direct"},
		Custom: true, Placeholder: "185.51.200.2",
		Hint:   "Any plain DNS server (UDP), as an IPv4 address or a name; when its port is not 53, add it after a colon",
		HintFa: "هر سرور DNS معمولی (UDP)، با آدرس IPv4 یا نامش؛ اگر پورتش ۵۳ نیست، پورت را بعد از دونقطه بنویسید"}
	fSignIn = Field{Key: "signIn", Label: "Sign-in", LabelFa: "ورود کاربران", Type: "select", Options: TunnelSignIns,
		OptionLabels:   []string{"Each user's name and password (SlipNet; usage per user)", "Open, no password (any app, e.g. DNSTT.XYZ; usage not per user)"},
		OptionLabelsFa: []string{"نام و رمز هر کاربر (SlipNet؛ مصرف هر کاربر جدا)", "باز، بدون رمز (هر برنامه‌ای، مثل DNSTT.XYZ؛ مصرف کاربران جدا نیست)"}}
	fICMPDgram = Field{Key: "icmpDgram", Label: "Apps use the system's ping sockets (phones, macOS, Linux); off: raw pings, for Windows apps", LabelFa: "برنامه‌ها از سوکت پینگ سیستم استفاده کنند (گوشی، macOS، لینوکس)؛ خاموش: پینگ خام، برای برنامه‌های ویندوز", Type: "bool"}
	fTunnelPub = Field{Key: "publicKey", Label: "Public key (the apps need it)", LabelFa: "کلید عمومی (برنامه‌ها لازمش دارند)", Type: "text"}
	fFakeTLS   = Field{Key: "sni", Label: "Fake TLS domain (the proxy looks like this site)", LabelFa: "دامنهٔ پوششی TLS (پراکسی شبیه این سایت دیده می‌شود)", Type: "text"}
	fAWGVer    = Field{Key: "version", Label: "Version (3.1: newest apps · 2.0: older apps)", LabelFa: "نسخه (۳٫۱: برنامه‌های جدید · ۲٫۰: برنامه‌های قدیمی‌تر)", Type: "select", Options: []string{"3.1", "2.0"}}
	fAWGDNS    = Field{Key: "dns", Label: "DNS for clients", LabelFa: "DNS برای کاربران", Type: "text", Advanced: true}
	fOvpnDNS   = Field{Key: "dns", Label: "DNS for clients (IP addresses, separated by commas)", LabelFa: "DNS برای کاربران (آدرس‌های IP، جدا با ویرگول)", Type: "text", Advanced: true}
	fOvpnIPv6  = Field{Key: OvpnIPv6, Label: "Keep IPv6 inside the VPN (without it, a device that has IPv6 opens IPv6 sites outside the VPN; a router or Linux device whose IPv6 is switched off cannot connect while this is on)", LabelFa: "IPv6 هم داخل VPN بماند (بدون آن، دستگاهی که IPv6 دارد سایت‌های IPv6 را بیرون از VPN باز می‌کند؛ روتر یا لینوکسی که IPv6 آن خاموش است، تا وقتی این روشن است وصل نمی‌شود)", Type: "bool", On: true}
	fAWGI1     = Field{Key: "i1", Label: "I1 signature packet (client side, optional)", LabelFa: "بستهٔ امضای I1 (سمت کاربر، اختیاری)", Type: "text", Advanced: true}
	fHeld      = Field{Key: PlainHeld, Label: "Keep it to yourself: users do not get it (nothing on it is encrypted, so everyone on the way reads the name, the password and the sites)", LabelFa: "فقط برای خودتان بماند و به کاربران داده نشود (چیزی در آن رمز نمی‌شود، پس هر کسی سر راه نام، رمز و سایت‌ها را می‌خواند)", Type: "bool", On: true}
	fSSHPub    = Field{Key: "hostKeyPub", Label: "Host key (apps pin it; it is made once, from the private key below)", LabelFa: "کلید میزبان (برنامه‌ها آن را ثابت نگه می‌دارند؛ یک بار از کلید خصوصی زیر ساخته می‌شود)", Type: "text", Advanced: true}
	fSSHKey    = Field{Key: "hostKey", Label: "Host private key (clear it to make a new one; users then update their links)", LabelFa: "کلید خصوصی میزبان (برای ساخت کلید تازه خالی‌اش کنید؛ آن‌وقت کاربران لینکشان را به‌روز کنند)", Type: "secret", Advanced: true}
)

var presets = []*Preset{
	// ------------------------------------------------------------ REALITY (no domain needed)
	{ID: "vless-reality-vision", Name: "VLESS · Reality · Vision", Engine: "xray", Group: "reality", Network: "tcp", DefaultPort: 2443,
		Security: "reality", Status: "ready", Looks: LooksWeb, proto: "vless", transport: "raw", flow: "xtls-rprx-vision",
		Desc:   "Reality on Xray (newest features). Since Xray 26.9.8 it works only with Xray-based apps and mihomo, not sing-box apps.",
		DescFa: "Reality روی Xray (جدیدترین قابلیت‌ها). از Xray 26.9.8 فقط با برنامه‌های مبتنی بر Xray و mihomo کار می‌کند، نه برنامه‌های sing-box.",
		Fields: []Field{fSelfSite, fSNI, fTarget, fFP, fShortID, fPub, fPriv}},
	{ID: "vless-reality-universal", Name: "VLESS · Reality · Vision (universal)", Engine: "singbox", Group: "reality", Network: "tcp", DefaultPort: 443,
		Security: "reality", Status: "ready", Recommended: true, Looks: LooksWeb, proto: "vless", transport: "raw", flow: "xtls-rprx-vision",
		Desc:   "Reality on the sing-box engine: works with Xray apps (v2rayNG, Happ, Streisand) and sing-box apps (Hiddify, NekoBox, Karing).",
		DescFa: "Reality روی هستهٔ sing-box: هم با برنامه‌های Xray (v2rayNG، Happ، Streisand) کار می‌کند هم با برنامه‌های sing-box (Hiddify، NekoBox، Karing).",
		Fields: []Field{fSelfSite, fSNI, fTarget, fFP, fShortID, fPub, fPriv}},
	{ID: "vless-reality-xhttp", Name: "VLESS · Reality · XHTTP", Engine: "xray", Group: "reality", Network: "tcp", DefaultPort: 8443,
		Security: "reality", Status: "ready", Recommended: true, Looks: LooksWeb, proto: "vless", transport: "xhttp",
		Desc:   "Reality over XHTTP: splits traffic into normal-looking HTTP requests.",
		DescFa: "Reality روی XHTTP: ترافیک را به درخواست‌های عادی HTTP تبدیل می‌کند.",
		Fields: []Field{fSelfSite, fSNI, fTarget, fPath, fXMode, fFP, fShortID, fPub, fPriv}},
	{ID: "vless-reality-grpc", Name: "VLESS · Reality · gRPC", Engine: "xray", Group: "reality", Network: "tcp", DefaultPort: 2083,
		Security: "reality", Status: "ready", Looks: LooksWeb, proto: "vless", transport: "grpc",
		Desc: "Reality over gRPC multiplexing.", DescFa: "Reality روی gRPC با چندگانه‌سازی.",
		Fields: []Field{fSelfSite, fSNI, fTarget, fService, fFP, fShortID, fPub, fPriv}},
	{ID: "trojan-reality", Name: "Trojan · Reality", Engine: "xray", Group: "reality", Network: "tcp", DefaultPort: 2096,
		Security: "reality", Status: "ready", Looks: LooksWeb, proto: "trojan", transport: "raw",
		Desc: "Trojan protected by Reality.", DescFa: "Trojan با پوشش Reality.",
		Fields: []Field{fSelfSite, fSNI, fTarget, fFP, fShortID, fPub, fPriv}},

	// ------------------------------------------------------------ CDN / TLS (needs a domain)
	{ID: "vless-xhttp-tls", Name: "VLESS · XHTTP · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2053,
		Security: "tls", NeedsDomain: true, Status: "ready", Recommended: true, Looks: LooksWeb, proto: "vless", transport: "xhttp", Content: ReadByCDN,
		Desc:   "Works behind Cloudflare and other CDNs. Best CDN option.",
		DescFa: "پشت Cloudflare و CDNها کار می‌کند. بهترین گزینهٔ CDN.",
		Fields: []Field{fSNI, fPath, fXMode, fHost, fAddress, fFP}},
	{ID: SealedCDN, Name: "VLESS Encryption · XHTTP · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2053,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "vless", transport: "xhttp",
		Desc:   "XHTTP behind a CDN that cannot read it: also encrypted from the app to your server (ML-KEM-768 with X25519). For v2rayNG, v2rayN, Happ and Hiddify 5.6 or newer; other apps do not get it.",
		DescFa: "XHTTP پشت CDN، طوری که خود CDN هم نمی‌تواند آن را بخواند: از برنامه تا سرور شما جداگانه رمز می‌شود (ML-KEM-768 با X25519). برای v2rayNG، v2rayN، Happ و Hiddify نسخهٔ 5.6 به بعد؛ به برنامه‌های دیگر داده نمی‌شود.",
		Fields: []Field{fSNI, fPath, fXMode, fHost, fAddress, fFP}},
	{ID: "vless-ws-tls", Name: "VLESS · WebSocket · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2087,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "vless", transport: "ws", Content: ReadByCDN,
		Desc: "Classic CDN setup supported by every client.", DescFa: "چیدمان کلاسیک CDN، سازگار با همهٔ کلاینت‌ها.",
		Fields: []Field{fSNI, fPath, fHost, fAddress, fFP}},
	{ID: "vless-httpupgrade-tls", Name: "VLESS · HTTPUpgrade · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2083,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "vless", transport: "httpupgrade", Content: ReadByCDN,
		Desc: "Lighter than WebSocket, CDN friendly.", DescFa: "سبک‌تر از WebSocket و مناسب CDN.",
		Fields: []Field{fSNI, fPath, fHost, fAddress, fFP}},
	{ID: "vless-grpc-tls", Name: "VLESS · gRPC · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2096,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "vless", transport: "grpc", Content: ReadByCDN,
		Desc: "gRPC behind a CDN.", DescFa: "gRPC پشت CDN.",
		Fields: []Field{fSNI, fService, fAddress, fFP}},
	{ID: "trojan-ws-tls", Name: "Trojan · WebSocket · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 8443,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "trojan", transport: "ws", Content: ReadByCDN,
		Desc: "Trojan behind a CDN.", DescFa: "Trojan پشت CDN.",
		Fields: []Field{fSNI, fPath, fHost, fAddress, fFP}},
	{ID: "vmess-ws-tls", Name: "VMess · WebSocket · TLS", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 2053,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "vmess", transport: "ws",
		Desc: "For older clients.", DescFa: "برای کلاینت‌های قدیمی.",
		Fields: []Field{fSNI, fPath, fHost, fAddress, fFP}},
	{ID: "vmess-ws", Name: "VMess · WebSocket", Engine: "xray", Group: "cdn", Network: "tcp", DefaultPort: 8080,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "vmess", transport: "ws",
		Desc: "CDN without TLS (Cloudflare port 80/8080).", DescFa: "CDN بدون TLS (پورت ۸۰/۸۰۸۰ کلادفلر).",
		Fields: []Field{fPath, fHost, fAddress}},

	// ------------------------------------------------------------ TLS direct
	{ID: "trojan-tls", Name: "Trojan · TLS", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 4443,
		Security: "tls", Status: "ready", Looks: LooksWeb, proto: "trojan", transport: "raw",
		Desc: "Plain Trojan over TLS.", DescFa: "Trojan ساده روی TLS.",
		Fields: []Field{fSNI, fFP}},
	{ID: "vless-enc-xhttp", Name: "VLESS Encryption · XHTTP (post-quantum)", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 8081,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "vless", transport: "xhttp",
		Desc:   "ML-KEM-768 post-quantum encryption without TLS. Also works behind CDN on HTTP ports.",
		DescFa: "رمزنگاری پساکوانتومی ML-KEM-768 بدون TLS. پشت CDN روی پورت HTTP هم کار می‌کند.",
		Fields: []Field{fPath, fHost, fAddress}},

	// ------------------------------------------------------------ UDP / QUIC
	{ID: "hysteria2", Name: "Hysteria2", Engine: "xray", Group: "udp", Network: "udp", DefaultPort: 4444,
		Security: "tls", Status: "ready", Recommended: true, Looks: LooksWeb, proto: "hysteria", transport: "hysteria",
		Desc:   "Very fast on lossy networks. QUIC with optional obfuscation: Salamander, or Gecko (experimental), which also splits the handshake.",
		DescFa: "روی شبکه‌های پرافت بسیار سریع. QUIC با مبهم‌سازی اختیاری: Salamander، یا Gecko (آزمایشی) که دست‌دهی را هم تکه‌تکه می‌کند.",
		Fields: []Field{fSNI, fObfs, fObfsType, fObfsPass, fHop}},
	{ID: "tuic", Name: "TUIC v5", Engine: "singbox", Group: "udp", Network: "udp", DefaultPort: 4445,
		Security: "tls", Status: "ready", Looks: LooksWeb, proto: "tuic",
		Desc: "QUIC proxy with 0-RTT and BBR.", DescFa: "پروکسی QUIC با BBR.",
		Fields: []Field{fSNI, fCC}},
	{ID: "hysteria2-sb", Name: "Hysteria2 · masquerade (sing-box)", Engine: "singbox", Group: "udp", Network: "udp", DefaultPort: 4446,
		Security: "tls", Status: "ready", Looks: LooksWeb, proto: "hysteria2",
		Desc:   "Hysteria2 that answers probes with a real website. With obfuscation on (Salamander, or Gecko, experimental) it hides that it is QUIC instead.",
		DescFa: "Hysteria2 که به کاوش‌ها با یک سایت واقعی پاسخ می‌دهد. با مبهم‌سازی روشن (Salamander، یا Gecko آزمایشی) به‌جایش پنهان می‌کند که QUIC است.",
		Fields: []Field{fSNI, fObfs, fObfsType, fObfsPass, fMasq, fHop}},
	{ID: "wireguard", Name: "WireGuard", Engine: "xray", Group: "udp", Network: "udp", DefaultPort: 51820,
		Security: "none", Status: "ready", Looks: LooksVPN, proto: "wireguard",
		Desc: "Full VPN tunnel, one peer per user.", DescFa: "تونل VPN کامل، یک peer برای هر کاربر.",
		Fields: []Field{fMTU, fPub, fPriv}},

	// ------------------------------------------------------------ anti-TLS-in-TLS
	{ID: "anytls", Name: "AnyTLS", Engine: "singbox", Group: "classic", Network: "tcp", DefaultPort: 4447,
		Security: "tls", Status: "ready", Looks: LooksWeb, proto: "anytls",
		Desc: "Padding scheme that defeats TLS-in-TLS detection.", DescFa: "الگوی پدینگ که تشخیص TLS-in-TLS را خنثی می‌کند.",
		Fields: []Field{fSNI}},
	{ID: "shadowtls", Name: "ShadowTLS v3 + SS2022", Engine: "singbox", Group: "classic", Network: "tcp", DefaultPort: 8444,
		Security: "none", Status: "ready", Looks: LooksWeb, proto: "shadowtls",
		Desc: "Borrows the TLS handshake of a real site.", DescFa: "دست‌دهی TLS یک سایت واقعی را قرض می‌گیرد.",
		Fields: []Field{fHandshake}},
	{ID: "naive", Name: "NaiveProxy", Engine: "singbox", Group: "classic", Network: "tcp", DefaultPort: 4448,
		Security: "tls", NeedsDomain: true, Status: "ready", Looks: LooksWeb, proto: "naive",
		Desc: "Chrome's own network stack; needs a real domain.", DescFa: "پشتهٔ شبکهٔ خود Chrome؛ دامنهٔ واقعی لازم دارد.",
		Fields: []Field{fSNI}},

	// ------------------------------------------------------------ classic
	{ID: "shadowsocks-2022", Name: "Shadowsocks 2022", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 8388,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "shadowsocks",
		Desc: "Modern Shadowsocks with per-user keys.", DescFa: "Shadowsocks مدرن با کلید جدا برای هر کاربر.",
		Fields: []Field{fSSMethod}},
	{ID: "shadowsocks", Name: "Shadowsocks (Outline)", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 8389,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "shadowsocks",
		Desc: "Compatible with Outline and old clients.", DescFa: "سازگار با Outline و کلاینت‌های قدیمی.",
		Fields: []Field{fSSClassic}},
	// ------------------------------------------------------------ shutdowns and Telegram
	{ID: "vless-xdns", Name: "VLESS · XDNS (DNS tunnel)", Engine: "xray", Group: "udp", Network: "udp", DefaultPort: 53,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "vless", transport: "xdns",
		Desc:   "For internet shutdowns: traffic hidden in ordinary DNS queries that go through public resolvers. Slow, but often the last thing that still works. Needs a domain whose NS record points to this server; Xray-based apps.",
		DescFa: "برای قطعی اینترنت: ترافیک داخل درخواست‌های DNS معمولی پنهان می‌شود و از DNSهای عمومی رد می‌شود. کند است، اما اغلب آخرین چیزی است که هنوز کار می‌کند. یک دامنه لازم دارد که رکورد NS آن به این سرور اشاره کند؛ برای برنامه‌های مبتنی بر Xray.",
		Fields: []Field{fXDNS, fResolver}},
	{ID: "vless-xicmp", Name: "VLESS · xICMP (ping tunnel)", Engine: "xray", Group: "udp", Network: "udp", DefaultPort: 0,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "vless", transport: "xicmp",
		Desc:   "For networks where only ping still works: traffic hidden in ordinary ICMP echo (ping) packets to this server. No domain and no port; slow. One per server; Xray-based apps with Xray 26.3 or newer.",
		DescFa: "برای شبکه‌هایی که فقط پینگ هنوز کار می‌کند: ترافیک داخل بسته‌های معمولی پینگ (ICMP echo) به این سرور پنهان می‌شود. دامنه و پورت لازم ندارد؛ کند است. هر سرور یکی؛ برای برنامه‌های مبتنی بر Xray با هستهٔ ۲۶٫۳ یا جدیدتر.",
		Fields: []Field{fICMPDgram}},
	{ID: "dnstt", Name: "dnstt (DNS tunnel)", Engine: "dnstt", Group: "udp", Network: "udp", DefaultPort: 53,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "dnstt",
		Desc:   "The best-known DNS tunnel, for internet shutdowns: traffic hidden in DNS queries through public resolvers, encrypted to this server's key. For SlipNet (Android) and DNSTT.XYZ (Android, desktop) and other dnstt apps. Needs its own tunnel domain whose NS record points to this server; it can share port 53 with XDNS and Slipstream.",
		DescFa: "شناخته‌شده‌ترین تونل DNS، برای قطعی اینترنت: ترافیک داخل درخواست‌های DNS پنهان می‌شود و از DNSهای عمومی رد می‌شود، با رمزنگاری روی کلید همین سرور. برای SlipNet (اندروید)، DNSTT.XYZ (اندروید و دسکتاپ) و برنامه‌های دیگر dnstt. یک دامنهٔ تونل جدا لازم دارد که رکورد NS آن به این سرور اشاره کند؛ می‌تواند پورت ۵۳ را با XDNS و Slipstream شریک شود.",
		Fields: []Field{fXDNS, fResolver, fSignIn, fTunnelPub, fPriv}},
	{ID: "slipstream", Name: "Slipstream (DNS tunnel · QUIC)", Engine: "slipstream", Group: "udp", Network: "udp", DefaultPort: 53,
		Security: "none", Status: "beta", Content: ReadByPoser, Looks: LooksOdd, proto: "slipstream",
		Desc:   "A faster DNS tunnel for shutdowns: QUIC inside DNS queries, often several times faster than dnstt. For SlipNet and DNSTT.XYZ. Needs its own tunnel domain whose NS record points to this server; it can share port 53 with XDNS and dnstt. One per server; the apps do not verify the server's certificate.",
		DescFa: "تونل DNS سریع‌تر برای قطعی: QUIC داخل درخواست‌های DNS، اغلب چند برابر سریع‌تر از dnstt. برای SlipNet و DNSTT.XYZ. یک دامنهٔ تونل جدا لازم دارد که رکورد NS آن به این سرور اشاره کند؛ می‌تواند پورت ۵۳ را با XDNS و dnstt شریک شود. هر سرور یکی؛ برنامه‌ها گواهی سرور را بررسی نمی‌کنند.",
		Fields: []Field{fXDNS, fResolver, fSignIn}},
	{ID: "vaydns", Name: "VayDNS (DNS tunnel)", Engine: "vaydns", Group: "udp", Network: "udp", DefaultPort: 53,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "vaydns",
		Desc:   "A newer dnstt: smaller queries (more data in each), answers in a record type of your choice, the same key and sign-in. For SlipNet (Android). Needs its own tunnel domain (an NS record that points to this server); one per server.",
		DescFa: "نسخهٔ تازه‌تر dnstt: درخواست‌های کوچک‌تر (دادهٔ بیشتر در هر کدام)، پاسخ با نوع رکوردی که انتخاب می‌کنید، همان کلید و ورود. برای SlipNet (اندروید). دامنهٔ تونل خودش را لازم دارد (رکورد NS که به این سرور اشاره کند)؛ یکی در هر سرور.",
		Fields: []Field{fXDNS, fResolver, fSignIn, fRecord, fTunnelPub, fPriv}},
	{ID: "mtproto", Name: "MTProto · Telegram proxy", Engine: "mtg", Group: "classic", Network: "tcp", DefaultPort: 443,
		Security: "faketls", Status: "ready", Looks: LooksWeb, proto: "mtproto",
		Desc:   "A proxy inside Telegram itself: users add it with one tap, no VPN app needed. It looks like an HTTPS visit to the site you choose, and can share port 443. One per server; one link for everyone, so usage is not counted per user.",
		DescFa: "پراکسی داخل خود تلگرام: کاربر با یک لمس اضافه‌اش می‌کند و برنامهٔ VPN لازم نیست. شبیه بازدید HTTPS از سایتی است که انتخاب می‌کنید و می‌تواند پورت ۴۴۳ را شریک شود. هر سرور یکی؛ یک لینک برای همه، پس مصرف هر کاربر جدا شمرده نمی‌شود.",
		Fields: []Field{fFakeTLS}},
	{ID: "trusttunnel", Name: "TrustTunnel", Engine: "trusttunnel", Group: "classic", Network: "tcp", DefaultPort: 8443,
		Security: "tls", Status: "ready", Looks: LooksWeb, proto: "trusttunnel", alsoUDP: true,
		Desc:   "AdGuard's open VPN protocol: HTTP/2 or HTTP/3 that looks like an ordinary HTTPS site, with the official TrustTunnel apps (iOS, Android, desktop) and Shadowrocket. Uses TCP and UDP on its port, and can share 443 with the panel and Reality (by its hostname; HTTP/3 there while no UDP protocol holds UDP 443). One per server; users change with a short restart.",
		DescFa: "پروتکل باز AdGuard: HTTP/2 یا HTTP/3 که شبیه یک سایت HTTPS معمولی است، با برنامه‌های رسمی TrustTunnel (iOS، اندروید، دسکتاپ) و Shadowrocket. روی پورتش هم TCP و هم UDP دارد و می‌تواند پورت ۴۴۳ را با پنل و Reality شریک شود (با نام میزبان خودش؛ HTTP/3 آنجا وقتی است که پروتکل UDP دیگری روی UDP 443 نباشد). هر سرور یکی؛ تغییر کاربران با یک ری‌استارت کوتاه اعمال می‌شود.",
		Fields: []Field{fTTHost, fTTProto, fTTHide, fTTAntiDPI, fTTDNS}},
	{ID: "masque", Name: "MASQUE · CONNECT-IP", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 9443,
		Security: "tls", Status: "beta", Looks: LooksWeb, proto: "masque", transport: "masque", alsoUDP: true,
		Desc:   "The IETF standard for a VPN inside HTTP (RFC 9484), served by Xray 26.9.30 or newer: an IP tunnel in HTTP/3 (QUIC) or HTTP/2 that looks like an ordinary HTTPS site. Each user signs in with their own name and password; usage per user. Experimental, and few apps have it yet: v2rayNG 2.4 (link) and v2rayN 8.0 (details typed in, or the Xray JSON subscription). TCP and UDP on its port; not in Clash or sing-box profiles. For users to connect to: the WARP exit over MASQUE (Routing) is a separate thing.",
		DescFa: "استاندارد IETF برای VPN داخل HTTP (RFC 9484) که Xray از نسخهٔ ۲۶٫۹٫۳۰ آن را دارد: تونل IP داخل HTTP/3 (QUIC) یا HTTP/2 که شبیه یک سایت HTTPS معمولی است. هر کاربر با نام و رمز خودش وارد می‌شود و مصرفش جدا شمرده می‌شود. آزمایشی است و هنوز برنامه‌های کمی آن را دارند: v2rayNG از ۲٫۴ (با لینک) و v2rayN از ۸٫۰ (با واردکردن دستی مشخصات، یا اشتراک Xray JSON). روی پورتش هم TCP و هم UDP دارد؛ در پروفایل‌های Clash و sing-box نیست. این برای اتصال کاربران است و با خروجی WARP روی MASQUE (در مسیریابی) فرق دارد.",
		Fields: []Field{fSNI, fMQProto, fMQPath, fFP}},
	{ID: "ssh", Name: "SSH", Engine: "ssh", Group: "classic", Network: "tcp", DefaultPort: 2222,
		Security: "none", Status: "ready", Looks: LooksVPN, proto: "ssh",
		Desc:   "Port forwarding over SSH, built into Dunvex. It looks like an ordinary server login and often keeps its speed where TLS-based protocols are slowed down. Each user signs in with their name and password; the links pin the server's host key. For the Hiddify app (ssh:// link or the subscription; UDP too), SlipNet (its own link), Clash.Meta and sing-box apps, and NetMod, HTTP Injector or any SSH tunnel app with the details typed in. One per server, on its own port (22 is the server's own SSH).",
		DescFa: "فوروارد پورت روی SSH، داخل خود Dunvex. شبیه ورود معمولی به یک سرور است و اغلب جایی که پروتکل‌های مبتنی بر TLS کند می‌شوند سرعتش را نگه می‌دارد. هر کاربر با نام و رمز خودش وارد می‌شود و کلید میزبان سرور در لینک‌ها ثابت است. برای برنامهٔ Hiddify (لینک ssh:// یا لینک اشتراک؛ UDP هم)، SlipNet (لینک خودش)، برنامه‌های Clash.Meta و sing-box، و NetMod، HTTP Injector یا هر برنامهٔ تونل SSH با واردکردن دستی مشخصات. هر سرور یکی، روی پورت خودش (پورت ۲۲ مال SSH خود سرور است).",
		Fields: []Field{fSSHPub, fSSHKey}},
	{ID: "mieru", Name: "Mieru", Engine: "mita", Group: "classic", Network: "tcp", DefaultPort: 0,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "mieru",
		Desc:   "TCP with no fixed pattern: no handshake to fingerprint, random padding and a key from each user's name, password and the time. For Clash.Meta (mihomo) apps, Karing and Exclave. One Mieru per server, TCP or UDP; the device limit does not apply to it.",
		DescFa: "TCP بدون الگوی ثابت: دست‌دادنی برای شناسایی ندارد، پر کردن تصادفی دارد و کلیدش از نام، رمز و زمان ساخته می‌شود. برای برنامه‌های Clash.Meta (mihomo)، Karing و Exclave. هر سرور یک Mieru (TCP یا UDP)؛ محدودیت دستگاه روی آن اعمال نمی‌شود.",
		Fields: []Field{fMieruMux}},
	{ID: "mieru-udp", Name: "Mieru · UDP", Engine: "mita", Group: "udp", Network: "udp", DefaultPort: 0,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "mieru",
		Desc:   "Mieru over UDP: often faster on lossy networks, where UDP is not blocked. Same apps as Mieru; one Mieru per server.",
		DescFa: "Mieru روی UDP: در شبکه‌های پرافت اغلب سریع‌تر است، جایی که UDP بسته نیست. همان برنامه‌های Mieru؛ هر سرور یک Mieru.",
		Fields: []Field{fMTU, fMieruMux}},
	{ID: "amneziawg", Name: "AmneziaWG", Engine: "awg", Group: "udp", Network: "udp", DefaultPort: 51821,
		Security: "none", Status: "ready", Looks: LooksOdd, proto: "amneziawg",
		Desc:   "WireGuard that DPI cannot recognise: junk packets, padded messages, random headers and (3.1) header protection. A full VPN tunnel for the AmneziaWG and AmneziaVPN apps (import the .conf or scan its QR). One per server.",
		DescFa: "وایرگاردی که DPI تشخیصش نمی‌دهد: بسته‌های بی‌معنی، پیام‌های پرشده، هدرهای تصادفی و (در ۳٫۱) محافظت از هدر. تونل کامل VPN برای برنامه‌های AmneziaWG و AmneziaVPN (فایل \u200e.conf را وارد کنید یا QR آن را اسکن کنید). هر سرور یکی.",
		Fields: []Field{fAWGVer, fMTU, fAWGDNS, fAWGI1, fPub, fPriv}},
	{ID: OvpnUDP, Name: "OpenVPN", Engine: "singbox", Group: "udp", Network: "udp", DefaultPort: 1194,
		Security: "none", Status: "beta", Looks: LooksVPN, proto: "openvpn-server",
		Desc:   "The classic VPN, for OpenVPN Connect, OpenVPN GUI, Tunnelblick and routers: each user imports the .ovpn file and signs in with their name and password. tls-crypt keeps the handshake from probes, yet filters still recognise OpenVPN by its packets, so where VPNs are filtered (Iran, China, Russia…) use it through a relay. The tunnel leaves through the same routing as the other protocols. Up to 253 devices at once; users with the family filter or a finished plan do not get it.",
		DescFa: "VPN کلاسیک، برای OpenVPN Connect، OpenVPN GUI، Tunnelblick و روترها: هر کاربر فایل \u200e.ovpn را وارد می‌کند و با نام و رمز خودش وارد می‌شود. tls-crypt دست‌دهی را از کاوشگرها پنهان می‌کند، ولی فیلترها OpenVPN را از بسته‌هایش باز هم می‌شناسند؛ پس جایی که وی‌پی‌ان‌ها فیلتر می‌شوند (ایران، چین، روسیه…) از راه یک رله به کارش ببرید. ترافیک تونل از همان مسیریابی پروتکل‌های دیگر بیرون می‌رود. حداکثر ۲۵۳ دستگاه هم‌زمان؛ کاربرانی که فیلتر خانواده دارند یا بسته‌شان تمام شده آن را نمی‌گیرند.",
		Fields: []Field{fOvpnIPv6, fOvpnDNS}},
	{ID: OvpnTCP, Name: "OpenVPN · TCP", Engine: "singbox", Group: "classic", Network: "tcp", DefaultPort: 1195,
		Security: "none", Status: "beta", Looks: LooksVPN, proto: "openvpn-server",
		Desc:   "OpenVPN over TCP, for networks that drop UDP: the same .ovpn apps and sign-in, a little slower than UDP. Up to 253 devices at once; users with the family filter or a finished plan do not get it.",
		DescFa: "OpenVPN روی TCP، برای شبکه‌هایی که UDP را می‌بندند: همان برنامه‌ها، فایل \u200e.ovpn و ورود، کمی کندتر از UDP. حداکثر ۲۵۳ دستگاه هم‌زمان؛ کاربرانی که فیلتر خانواده دارند یا بسته‌شان تمام شده آن را نمی‌گیرند.",
		Fields: []Field{fOvpnIPv6, fOvpnDNS}},
	{ID: "vmess-kcp", Name: "VMess · mKCP", Engine: "xray", Group: "udp", Network: "udp", DefaultPort: 8390,
		Security: "none", Status: "beta", Looks: LooksOdd, proto: "vmess", transport: "kcp",
		Desc: "UDP transport for unstable links.", DescFa: "ترابری UDP برای لینک‌های ناپایدار.",
		Fields: []Field{}},
	{ID: "socks", Name: "SOCKS5", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 1080,
		Security: "none", Status: "ready", Content: ReadByAll, Looks: LooksVPN, proto: "socks",
		Desc: "Plain SOCKS5 with a username per user (no encryption).", DescFa: "SOCKS5 ساده با نام کاربری برای هر کاربر (بدون رمزنگاری).",
		Fields: []Field{fHeld}},
	{ID: "http", Name: "HTTP proxy", Engine: "xray", Group: "classic", Network: "tcp", DefaultPort: 8118,
		Security: "none", Status: "ready", Content: ReadByAll, Looks: LooksVPN, proto: "http",
		Desc: "Plain HTTP proxy with auth (no encryption).", DescFa: "پروکسی HTTP ساده با احراز هویت (بدون رمزنگاری).",
		Fields: []Field{fHeld}},

	// ------------------------------------------------------------ Dunvex app
	{ID: "velox", Name: "Velox · Dunvex app", Engine: "velox", Group: "dunvex", Network: "tcp", DefaultPort: 443,
		Security: "none", Status: "beta", Looks: LooksWeb, proto: "velox", alsoUDP: true,
		Desc:   "The Dunvex app's own transport: a TLS-like TCP carrier that splices probes to a decoy site and UDP port-hopping, bonded under one session. Each user authenticates with their own key. The Dunvex app only.",
		DescFa: "ترابری خودِ اپ Dunvex: یک حامل TCP شبیه TLS که کاوشگرها را به یک سایت پوششی می‌سپارد و پرش پورت UDP، همه زیر یک نشست باند می‌شوند. هر کاربر با کلید خودش احراز می‌شود. فقط برای اپ Dunvex.",
		Fields: []Field{fSNI, fHop, fPub, fPriv}},
}

var byID = func() map[string]*Preset {
	m := map[string]*Preset{}
	for _, p := range presets {
		m[p.ID] = p
	}
	return m
}()

// All returns every preset, recommended first.
func All() []*Preset {
	out := append([]*Preset(nil), presets...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Recommended && !out[j].Recommended })
	return out
}

// Get returns a preset by id.
func Get(id string) *Preset { return byID[id] }

// DefaultReality is the default REALITY camouflage site.
const DefaultReality = "www.speedtest.net"

// DefaultFakeTLS is the default site an MTProto proxy looks like.
const DefaultFakeTLS = "storage.googleapis.com"

// MTProtoSecret is the proxy's secret: "ee" (fake TLS), 16 random bytes kept in
// the inbound, then the fake domain, all in hex. Changing the domain changes it.
func MTProtoSecret(key, domain string) string {
	return "ee" + key + hex.EncodeToString([]byte(strings.ToLower(strings.TrimSpace(domain))))
}

// Defaults fills missing parameters for a new inbound of the given preset.
// SealedCDN is the CDN protocol the CDN itself cannot read. It is a line of its
// own: the ones users have keep their links, and an app that knows no VLESS
// Encryption is not given it.
const SealedCDN = "vless-xhttp-tls-enc"

// VLESSEncrypted says whether a VLESS preset carries VLESS Encryption
// (ML-KEM-768 + X25519) keys: the one made to go without TLS, the CDN one the
// CDN cannot read, and the xDNS and xICMP tunnels, which Xray 26.11 clients
// refuse to open to a public address without TLS or encryption.
func VLESSEncrypted(id string) bool {
	switch id {
	case "vless-enc-xhttp", SealedCDN, "vless-xdns", "vless-xicmp":
		return true
	}
	return false
}

// VLESSEncKeys makes a pair of VLESS Encryption keys: what the server decrypts
// with, and what links carry.
func VLESSEncKeys() (decryption, encryption string) {
	priv, pub := util.X25519()
	return "mlkem768x25519plus.native.600s." + priv, "mlkem768x25519plus.native.0rtt." + pub
}

// vlessEncKeys gives a VLESS Encryption preset its server and client keys once.
func vlessEncKeys(params map[string]any) {
	if s, _ := params["decryption"].(string); s == "" {
		params["decryption"], params["encryption"] = VLESSEncKeys()
	}
}

func Defaults(p *Preset, params map[string]any, domain string) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	set := func(k string, v any) {
		if cur, ok := params[k]; !ok || cur == nil || cur == "" {
			params[k] = v
		}
	}
	switch p.Security {
	case "reality":
		if self, _ := params[SelfSiteParam].(bool); self && domain != "" {
			// stealing oneself: the server's own name, unless another of its names was chosen
			if cur, _ := params["sni"].(string); cur == "" || cur == DefaultReality {
				params["sni"] = domain
			}
		}
		set("sni", DefaultReality)
		set("target", "")
		if params["target"] == "" {
			params["target"] = params["sni"].(string) + ":443"
		}
		set("fp", "chrome")
		set("shortId", util.ShortID(8))
		if s, _ := params["privateKey"].(string); s == "" {
			priv, pub := util.X25519()
			params["privateKey"], params["publicKey"] = priv, pub
		} else if pub, err := util.X25519Public(s); err == nil {
			params["publicKey"] = pub
		}
	case "tls":
		set("sni", domain)
		set("fp", "chrome")
	}
	switch p.transport {
	case "ws", "httpupgrade", "xhttp", "masque":
		set("path", "/"+util.RandomLower(10))
	case "grpc":
		set("serviceName", util.RandomLower(10))
	}
	if p.transport == "xhttp" {
		set("mode", "auto")
	}
	switch p.ID {
	case "hysteria2", "hysteria2-sb":
		set("obfs", false)
		set("obfsType", ObfsSalamander)
		set("obfsPassword", util.RandomString(16))
		if p.ID == "hysteria2-sb" {
			set("masquerade", "https://www.bing.com")
		}
	case "tuic":
		set("congestion", "bbr")
	case "vless-xdns":
		set("resolver", DefaultResolver)
		vlessEncKeys(params)
	case "vless-xicmp":
		set("icmpDgram", true)
		vlessEncKeys(params)
	case "dnstt", "slipstream", "vaydns":
		set("resolver", DefaultResolver)
		set("signIn", "user")
		if p.ID != "slipstream" {
			dnsttKeys(params) // VayDNS uses dnstt's kind of key
		}
		if p.ID == "vaydns" {
			set("recordType", "txt")
		}
	case "amneziawg":
		awgDefaults(params)
	case OvpnUDP, OvpnTCP:
		ovpnDefaults(params)
	case "mieru", "mieru-udp":
		mieruDefaults(params)
	case "ssh":
		sshDefaults(params)
	case "trusttunnel":
		ttDefaults(params, domain)
	case "masque":
		set("protocol", MasqueProtocols[0])
	case "mtproto":
		set("sni", DefaultFakeTLS)
		if k, _ := params["mtKey"].(string); len(k) != 32 {
			params["mtKey"] = util.RandomHex(16)
		}
	case "shadowsocks-2022":
		set("method", "2022-blake3-aes-128-gcm")
		n := ssKeyLen(str(params["method"]))
		if k, err := base64.StdEncoding.DecodeString(str(params["serverKey"])); err != nil || len(k) != n {
			params["serverKey"] = util.SSKey(n)
		}
	case "shadowsocks":
		set("method", "chacha20-ietf-poly1305")
	case "shadowtls":
		set("handshake", DefaultReality)
		set("ssKey", util.SSKey(16))
	case "velox":
		set("sni", DefaultReality) // the decoy the vtls carrier splices probes to
		if s, _ := params["privateKey"].(string); s == "" {
			priv, pub := util.X25519()
			params["privateKey"], params["publicKey"] = priv, pub
		} else if pub, err := util.X25519Public(s); err == nil {
			params["publicKey"] = pub
		}
		if k, err := base64.StdEncoding.DecodeString(str(params["psk"])); err != nil || len(k) != 32 {
			params["psk"] = util.SSKey(32) // 32-byte pre-shared key, std base64
		}
	case "wireguard":
		set("mtu", 1420)
		if s, _ := params["privateKey"].(string); s == "" {
			priv, pub := util.WireGuardKeys()
			params["privateKey"], params["publicKey"] = priv, pub
		}
	case "vless-enc-xhttp", SealedCDN:
		vlessEncKeys(params)
	}
	return params
}

func ssKeyLen(method string) int {
	if method == "2022-blake3-aes-128-gcm" {
		return 16
	}
	return 32
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
