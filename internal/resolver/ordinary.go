package resolver

import (
	"net/netip"
	"path/filepath"
	"strings"
)

// Which DNS a server has without anybody having picked it for its answers: the
// one its network hands out, one inside the hosting company's network (at a
// private address, reached the same way as the internet), an open
// one that leaves nothing out, or one that a hosting company writes into its
// images. Every other address may have been chosen on purpose, for example
// because it opens sites that are closed to the owner's country, and stays.
//
// This is the one place for these addresses, each with where it is published.

var ordinaryDNS = addrs(
	// Google: developers.google.com/speed/public-dns/docs/using
	"8.8.8.8 8.8.4.4 2001:4860:4860::8888 2001:4860:4860::8844",
	// Cloudflare: developers.cloudflare.com/1.1.1.1/ip-addresses (1.1.1.2 and 1.1.1.3 leave sites out)
	"1.1.1.1 1.0.0.1 2606:4700:4700::1111 2606:4700:4700::1001",
	// Quad9 without its block list: quad9.net/service/service-addresses-and-features (9.9.9.9 leaves sites out)
	"9.9.9.10 149.112.112.10 2620:fe::10 2620:fe::fe:10",
	// Yandex, the basic one: dns.yandex.com (its other two leave sites out)
	"77.88.8.8 77.88.8.1 2a02:6b8::feed:0ff 2a02:6b8:0:1::feed:0ff",

	// Hetzner: docs.hetzner.com, recursive name servers
	"185.12.64.1 185.12.64.2 2a01:4ff:ff00::add:1 2a01:4ff:ff00::add:2",
	// OVHcloud: github.com/ovh/docs, network bridging
	"213.186.33.99 2001:41d0:3:163::1",
	// DigitalOcean: docs.digitalocean.com, local DNS resolvers
	"67.207.67.2 67.207.67.3",
	// Vultr: cloud-init, cloudinit/sources/helpers/vultr.py
	"108.61.10.10 2001:19f0:300:1704::6",
	// netcup: netcup.com help center, name servers
	"46.38.225.230 46.38.252.230 2a03:4000:0:1::e1e6 2a03:4000:8000::fce6",
	// IONOS: docs.ionos.com, networks FAQ
	"212.227.123.16 212.227.123.17",
	// Scaleway: github.com/scaleway/docs-content, network information
	"51.159.69.162 51.159.69.156 51.159.47.28 51.159.47.26 51.159.44.148 51.159.44.151",
	"2001:bc8:408:1::12 2001:bc8:408:1::c 2001:bc8:1008:1::16 2001:bc8:1008:1::14 2001:bc8:808:1::11",
	// UpCloud: cloud-init, cloudinit/sources/helpers/upcloud.py
	"94.237.127.9 94.237.40.9",
	// Azure: learn.microsoft.com, what is IP address 168.63.129.16
	"168.63.129.16",
	// Alibaba Cloud: github.com/aliyun/alibabacloud-ecs-troubleshoot-skills
	"100.100.2.136 100.100.2.138",
	// Tencent Cloud: tencentcloud.com/document/product/213/5225
	"183.60.83.19 183.60.82.98",
	// Contabo: github.com/szepeviktor/debian-server-tools (the company itself does not publish them)
	"213.136.95.10 213.136.95.11 2a02:c207::1:53 2a02:c207::2:53",
)

// chosenDNS are at private addresses and were chosen all the same.
var chosenDNS = addrs(
	// DNS that opens closed sites from inside Iran: 403.online, Radar Game,
	// DynX, Host Iran, Abr Barani (github.com/ALIILAPRO/dns-changer,
	// github.com/Linuxmaster14/dns-switcher, github.com/hmovaghari/DNSChanger)
	"10.202.10.202 10.202.10.102 10.202.10.10 10.202.10.11 10.70.95.150 10.70.95.162",
	"172.29.0.100 172.29.2.100 172.16.1.100 172.16.2.100",
	// Tailscale, which knows the names of the owner's own machines
	// (github.com/tailscale/tailscale, net/tsaddr); its 100.100.100.100 is not private
	"fd7a:115c:a1e0::53",
)

func addrs(lists ...string) map[netip.Addr]bool {
	m := map[netip.Addr]bool{}
	for _, l := range lists {
		for _, a := range strings.Fields(l) {
			m[netip.MustParseAddr(a)] = true
		}
	}
	return m
}

// ordinary reports whether nobody has to have chosen this DNS.
func (n *Names) ordinary(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if ip.IsLoopback() || chosenDNS[ip] || n.here(ip) {
		return false // somebody runs one on this server, to block ads for example, or picked it
	}
	return n.leased[ip] || ip.IsPrivate() && !n.aside(ip) || ip.IsLinkLocalUnicast() || ordinaryDNS[ip]
}

// aside reports whether an address is not reached the way the internet is: it is
// in a container on this server, at the other end of a tunnel, or in a network
// of the owner's own.
func (n *Names) aside(ip netip.Addr) bool {
	internet := netip.AddrFrom4([4]byte{1, 1, 1, 1})
	if ip.Is6() {
		internet = netip.MustParseAddr("2606:4700:4700::1111")
	}
	there, out := n.from(ip), n.from(internet)
	return there.IsValid() && out.IsValid() && there != out
}

// here reports whether an address is this server's own.
func (n *Names) here(ip netip.Addr) bool {
	mine, _ := n.addrs()
	for _, a := range mine {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap() == ip {
			return true
		}
	}
	return false
}

// leases are the files in which DHCP clients keep what the network handed out:
// systemd-networkd, dhclient, and dhclient under NetworkManager.
var leases = []string{"/run/systemd/netif/leases/*", "/var/lib/dhcp/*.leases", "/var/lib/dhclient/*.lease*", "/var/lib/NetworkManager/*.lease"}

// readLeases adds the DNS that the network handed out. One seen once stays
// known: the files are written again at every renewal.
func (n *Names) readLeases() {
	for _, l := range leases {
		files, _ := filepath.Glob(filepath.Join(n.root, l))
		for _, f := range files {
			for line := range strings.Lines(read(f)) {
				line = strings.TrimSpace(line)
				ips, ok := strings.CutPrefix(line, "DNS=") // systemd-networkd: DNS=192.0.2.1 192.0.2.2
				if !ok {                                   // dhclient: option domain-name-servers 192.0.2.1,192.0.2.2;
					ips, ok = strings.CutPrefix(line, "option domain-name-servers ")
				}
				if !ok {
					continue
				}
				for _, s := range strings.FieldsFunc(ips, func(r rune) bool { return r == ' ' || r == ',' || r == ';' }) {
					if ip, err := netip.ParseAddr(s); err == nil {
						n.leased[ip.Unmap()] = true
					}
				}
			}
		}
	}
}

// resolvedConf is where systemd-resolved is told which DNS to ask.
var resolvedConf = []string{"/etc/systemd/resolved.conf", "/etc/systemd/resolved.conf.d/*.conf", "/run/systemd/resolved.conf.d/*.conf", "/usr/lib/systemd/resolved.conf.d/*.conf"}

// chosen lists the server's DNS that may have been picked for its answers;
// empty when the DNS is an ordinary one.
func (n *Names) chosen() []string {
	n.readLeases()
	asks := nameservers(read(n.root + "/etc/resolv.conf"))
	if len(asks) == 0 {
		if n.known {
			return n.last // the file is being written again
		}
		asks = []string{"127.0.0.1"} // resolv.conf(5): without a line, the one on this server is asked
	}
	var stay []string
	add := func(s string, ip netip.Addr) {
		if !n.ordinary(ip) {
			stay = append(stay, s)
		}
	}
	for _, s := range asks {
		if s != "127.0.0.53" && s != "127.0.0.54" {
			add(s, parse(s))
			continue
		}
		// systemd-resolved passes everything on; the addresses it asks are in this file
		behind := nameservers(read(n.root + "/run/systemd/resolve/resolv.conf"))
		if len(behind) == 0 {
			if n.known {
				return n.last // it is being started again
			}
			return []string{s} // it does not say whom it asks
		}
		for _, b := range behind {
			add(b, parse(b))
		}
		// except the ones at another port than 53
		for _, c := range resolvedConf {
			files, _ := filepath.Glob(filepath.Join(n.root, c))
			for _, f := range files {
				for line := range strings.Lines(read(f)) {
					line, ok := strings.CutPrefix(strings.TrimSpace(line), "DNS=")
					if !ok {
						continue
					}
					for _, b := range strings.Fields(line) {
						b, _, _ = strings.Cut(b, "#") // the name its certificate has
						if a, err := netip.ParseAddrPort(b); err == nil && a.Port() != 53 {
							add(b, a.Addr())
						}
					}
				}
			}
		}
	}
	n.last, n.known = stay, true
	return stay
}

// nameservers are the addresses a resolv.conf names.
func nameservers(conf string) (list []string) {
	for line := range strings.Lines(conf) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "nameserver" {
			list = append(list, f[1])
		}
	}
	return list
}

// parse reads an address; what is none counts as chosen.
func parse(s string) netip.Addr {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.IPv6Loopback()
	}
	return ip
}
