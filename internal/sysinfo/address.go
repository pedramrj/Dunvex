package sysinfo

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The server's public address. Links, certificates and the panel's list of
// servers carry it, and many servers cannot ask for it: the services that tell
// it are blocked there. So the last good answer is kept, and nothing ever
// waits for a new one.

// AddressFile keeps the last good answer ("": nothing is kept). It lies on the
// server's own disk and not in the database, so that a backup restored on
// another server brings no foreign address. The program sets it at its start.
var AddressFile string

// Services tell a server the address it is seen at. They are asked in turn.
var Services = []string{"https://api.ipify.org", "https://ipv4.icanhazip.com", "https://ifconfig.me/ip", "https://checkip.amazonaws.com"}

// ownAddress is the one on the network card that leads out ("": none does).
// Nothing is sent to find it.
var ownAddress = func() string {
	c, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// behindNAT are addresses that look public and are not: the ones inside a
// provider's network (RFC 6598), and the ones that a tunnel hands out (RFC 2544).
var behindNAT = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("198.18.0.0/15")}

// Public reports whether ip is an IPv4 address that everybody can reach.
func Public(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is4() && a.IsGlobalUnicast() && !a.IsPrivate() && !behindNAT[0].Contains(a) && !behindNAT[1].Contains(a)
}

// KnownIP is the public address as far as it is known without asking anybody
// ("": it is not): the last good answer, unless the server has got another
// public one of its own since, as when its provider gave it a new one.
func KnownIP() string {
	own := ownAddress()
	b, _ := os.ReadFile(AddressFile)
	if f := strings.Fields(string(b)); len(f) == 2 && Public(f[0]) && (f[1] == own || !Public(own)) {
		return f[0]
	}
	if Public(own) {
		return own
	}
	return ""
}

// AskIP asks the services for the address and keeps a good answer ("": none
// came). It takes 20 seconds where they are blocked: nothing may wait for it.
func AskIP() string {
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
		},
	}}
	for _, u := range Services {
		resp, err := client.Get(u)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if ip := strings.TrimSpace(string(b)); Public(ip) {
			keepIP(ip)
			return ip
		}
	}
	return ""
}

// keepIP keeps an answer, and with it what the network card had at that time.
func keepIP(ip string) {
	if AddressFile == "" {
		return
	}
	own := ownAddress()
	if own == "" {
		own = "-"
	}
	os.MkdirAll(filepath.Dir(AddressFile), 0o700)
	os.WriteFile(AddressFile, []byte(ip+" "+own+"\n"), 0o600)
}

// DetectPublicIP is for a command that somebody waits for: the known address,
// else an answer of the services, else what the network card has, which is no
// public one (Public tells).
func DetectPublicIP() string {
	if ip := KnownIP(); ip != "" {
		return ip
	}
	if ip := AskIP(); ip != "" {
		return ip
	}
	return ownAddress()
}
