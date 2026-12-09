package protocol

import "github.com/pedramrj/dunvex/internal/store"

// ProbeSpec is how a user's app starts a connection for an inbound: where it
// dials and the TLS name (SNI) its first packet carries. It holds no keys or
// accounts, so another server can try the start of a config without being
// able to use it ("seen from" a relay's country, docs/COUNTRIES.md).
type ProbeSpec struct {
	Network string // tcp, udp or tcp+udp
	Host    string
	Port    int
	SNI     string // "" = the app sends no TLS handshake first
}

// ProbeFor is the start of an inbound's config as env's links give it. It
// reports false for configs that dial no address and port (the DNS and ping
// tunnels go through resolvers or ICMP).
func ProbeFor(p *Preset, in *store.Inbound, env Env) (ProbeSpec, bool) {
	switch p.ID {
	case "vless-xdns", "dnstt", "slipstream", "vaydns", "vless-xicmp":
		return ProbeSpec{}, false
	}
	sp := ProbeSpec{Network: Networks(p), Host: LinkHost(in, env), Port: in.Port}
	switch p.Security {
	case "reality", "faketls": // the borrowed name (Telegram's FakeTLS sends it too)
		sp.SNI = in.Str("sni")
	case "tls":
		sp.SNI = sni(in, env)
	}
	switch p.ID {
	case "naive":
		sp.Host = sni(in, env) // dialled by its domain
	case "shadowtls":
		sp.SNI = or(in.Str("handshake"), DefaultReality)
	}
	return sp, sp.Host != "" && sp.Port > 0
}
