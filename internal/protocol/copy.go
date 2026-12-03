package protocol

// CopyParams are an inbound's choices for the same protocol on another server.
// What the owner chose comes along: the site Reality borrows, the fingerprint,
// the cipher, the switches and numbers. What belongs to a server does not: its
// keys and passwords, paths, its own name and domains, a CDN or clean address,
// the names its configs go through. Defaults makes those for the copy's server.
func CopyParams(p *Preset, src map[string]any) map[string]any {
	out := map[string]any{}
	if p == nil {
		return out
	}
	self, _ := src[SelfSiteParam].(bool)
	for _, f := range p.Fields {
		v, ok := src[f.Key]
		if !ok || v == nil {
			continue
		}
		switch f.Type {
		case "select", "bool", "number":
			out[f.Key] = v
		case "text":
			if sharedText(p, f.Key, self) {
				out[f.Key] = v
			}
		}
	}
	return out
}

// FollowParams brings a copy's parameters to its original's choices: the
// shared ones are set, and a name the original takes from its own server
// (Reality on its own name) is cleared, so that Defaults gives the copy its
// server's.
func FollowParams(p *Preset, src, dst map[string]any) map[string]any {
	out := make(map[string]any, len(dst))
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range CopyParams(p, src) {
		out[k] = v
	}
	if self, _ := src[SelfSiteParam].(bool); self && p != nil && p.Security == "reality" {
		delete(out, "sni")
		delete(out, "target")
	}
	return out
}

// sharedText reports whether a text choice names nothing of the server's own.
func sharedText(p *Preset, key string, self bool) bool {
	switch key {
	case "sni", "target":
		// the site Reality borrows or a Telegram proxy looks like; with TLS,
		// TrustTunnel or Reality on its own name it is the server's own name
		return p.Security == "reality" && !self || p.Engine == "mtg"
	case "handshake", "masquerade", "dns", "i1", HopParam:
		return true
	}
	return false
}
