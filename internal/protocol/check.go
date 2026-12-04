package protocol

import (
	"fmt"
	"strings"
)

// CheckParams checks the values an owner typed into a protocol's form, once
// the defaults are filled in, and stores them the way the links use them. It
// says which field cannot be used, and why.
func CheckParams(p *Preset, params map[string]any) error {
	for _, f := range p.Fields {
		v, ok := params[f.Key]
		if !ok || v == nil {
			continue
		}
		switch f.Key {
		case "resolver":
			raw, isText := v.(string)
			if !isText {
				raw = fmt.Sprint(v)
			}
			r, err := CleanResolver(raw)
			if err == nil && IsDNSTunnel(p) && isIPv6Resolver(r) {
				// SlipNet splits each resolver of its links on ":"
				err = fmt.Errorf("SlipNet links cannot carry an IPv6 resolver: use an IPv4 address or a host name")
			}
			if err != nil {
				return fmt.Errorf("DNS resolver: %w", err)
			}
			if r == "" {
				r = DefaultResolver
			}
			params[f.Key] = r
		case "obfsType":
			k := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if k == "" {
				k = ObfsSalamander
			}
			if k != ObfsSalamander && k != ObfsGecko {
				return fmt.Errorf("obfuscation type: %q is neither salamander nor gecko", k)
			}
			params[f.Key] = k
		case "protocol":
			if !IsMasque(p) {
				continue // TrustTunnel's is one of its select's options
			}
			k := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if k == "" {
				k = MasqueProtocols[0]
			}
			if k != "h3" && k != "h2" {
				return fmt.Errorf("HTTP version: %q is neither h3 nor h2", k)
			}
			params[f.Key] = k
		case "path":
			if !IsMasque(p) {
				continue
			}
			path, err := checkMasquePath(fmt.Sprint(v))
			if err != nil {
				return fmt.Errorf("path: %w", err)
			}
			params[f.Key] = path
		case "dns":
			if !IsOpenVPN(p) {
				continue // AmneziaWG and TrustTunnel take theirs as written
			}
			list, err := checkOvpnDNS(fmt.Sprint(v))
			if err != nil {
				return fmt.Errorf("DNS for clients: %w", err)
			}
			params[f.Key] = strings.Join(list, ", ")
		}
	}
	// a field the protocol cannot work without (a DNS tunnel's domain)
	for _, f := range p.Fields {
		if !f.Required {
			continue
		}
		if v := params[f.Key]; v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			name := f.Label
			if i := strings.Index(name, " ("); i > 0 {
				name = name[:i]
			}
			return fmt.Errorf("%s is needed: %s does nothing without it", name, p.Name)
		}
	}
	return nil
}
