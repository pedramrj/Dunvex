package protocol

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// DefaultResolver is the DNS server a tunnel's links go through when the
// owner chooses none.
const DefaultResolver = "8.8.8.8"

// CleanResolver checks a DNS tunnel's resolver as the owner typed it and
// returns it the way the links use it: "direct", or a plain DNS server (an IP
// address or a host name) with ":port" when its port is not 53. The links
// only reach plain DNS over UDP, so a DoH, DoT, DoQ or TCP address is
// refused. An empty value stays empty.
func CleanResolver(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if strings.EqualFold(v, "direct") {
		return "direct", nil
	}
	if i := strings.Index(v, "://"); i >= 0 {
		if scheme := strings.ToLower(v[:i]); scheme != "udp" {
			return "", fmt.Errorf("%s:// is not plain DNS: the apps reach only a plain DNS server (UDP) through these links, such as 8.8.8.8 or dns.example.ir:5353", scheme)
		}
		v = v[i+len("://"):]
	}
	v = strings.TrimRight(v, "/")
	host, port := v, 53
	if h, p, err := net.SplitHostPort(v); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("%q is not a port (1 to 65535)", p)
		}
		host, port = h, n
	} else if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		host = v[1 : len(v)-1] // an IPv6 address in brackets, without a port
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsUnspecified() {
			return "", fmt.Errorf("%s is not a DNS server's address", host)
		}
		host = ip.String()
	} else {
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if err := checkHostName(host); err != nil {
			return "", err
		}
	}
	if port == 53 {
		return host, nil
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// checkHostName checks a DNS server's host name: dotted labels of letters,
// digits and hyphens. A name of numbers only is a mistyped IP address.
func checkHostName(name string) error {
	bad := fmt.Errorf("%q is not an IP address or a host name", name)
	if len(name) > 253 || !strings.Contains(name, ".") {
		return bad
	}
	numbers := true
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return bad
		}
		for _, c := range label {
			switch {
			case c >= '0' && c <= '9':
			case c >= 'a' && c <= 'z', c == '-':
				numbers = false
			default:
				return bad
			}
		}
	}
	if numbers {
		return fmt.Errorf("%q is not a valid IP address", name)
	}
	return nil
}

// isIPv6Resolver reports whether a cleaned resolver is an IPv6 address.
func isIPv6Resolver(r string) bool {
	host := r
	if h, _, err := net.SplitHostPort(r); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.To4() == nil
}
