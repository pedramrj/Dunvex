// Package porthop sends a range of UDP ports to one port, for Hysteria2's
// port hopping: the apps change their destination port every few seconds,
// so a filter that throttles or cuts one UDP flow (or port) after a while
// keeps losing track, and the server still has one listening socket.
//
// The redirect touches only new flows arriving from outside (nat PREROUTING):
// replies to this server's own connections, and loopback traffic, are left
// alone. Rules carry the "dunvex-hop" mark so only Dunvex's own are replaced.
package porthop

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Rule sends the UDP ports From..To to Port.
type Rule struct {
	From, To, Port int
}

func (r Rule) String() string { return fmt.Sprintf("%d-%d→%d", r.From, r.To, r.Port) }

// Parse reads a range such as "20000-50000" (or a single port).
func Parse(s string) (from, to int, err error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ":", "-"))
	if s == "" {
		return 0, 0, nil
	}
	a, b, isRange := strings.Cut(s, "-")
	if from, err = strconv.Atoi(strings.TrimSpace(a)); err != nil {
		return 0, 0, fmt.Errorf("port hopping: %q is not a port range such as 20000-50000", s)
	}
	to = from
	if isRange {
		if to, err = strconv.Atoi(strings.TrimSpace(b)); err != nil {
			return 0, 0, fmt.Errorf("port hopping: %q is not a port range such as 20000-50000", s)
		}
	}
	switch {
	case from < 1024 || to > 65535 || to < from:
		return 0, 0, fmt.Errorf("port hopping: %q must be a range within 1024-65535", s)
	case to-from+1 < 10:
		return 0, 0, errors.New("port hopping needs a range of at least 10 ports")
	}
	return from, to, nil
}

// Overlaps reports whether the range holds port.
func (r Rule) Overlaps(port int) bool { return port >= r.From && port <= r.To }

var (
	mu      sync.Mutex
	current []Rule
)

// Apply makes the redirects exactly rules (none: everything Dunvex set is
// removed). It does nothing when they are already in place.
func Apply(rules []Rule) error {
	sort.Slice(rules, func(i, j int) bool { return rules[i].From < rules[j].From })
	mu.Lock()
	defer mu.Unlock()
	if same(rules, current) {
		return nil
	}
	if runtime.GOOS != "linux" {
		current = nil
		if len(rules) > 0 {
			return errors.New("port hopping needs a Linux server")
		}
		return nil
	}
	clear()
	current = nil
	if len(rules) == 0 {
		return nil
	}
	if _, err := exec.LookPath("nft"); err == nil {
		if err := nftApply(rules); err == nil {
			current = rules
			return nil
		} else if _, e := exec.LookPath("iptables"); e != nil {
			return err
		}
	}
	if _, err := exec.LookPath("iptables"); err != nil {
		return errors.New("port hopping needs nft or iptables on the server")
	}
	if err := iptApply(rules); err != nil {
		iptClear()
		return err
	}
	current = rules
	return nil
}

// Close removes every redirect Dunvex set.
func Close() { Apply(nil) }

func same(a, b []Rule) bool {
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

// clear removes Dunvex's rules whichever way they were set (also after a
// restart, when current is empty but the rules are still in the kernel).
func clear() {
	if _, err := exec.LookPath("nft"); err == nil {
		exec.Command("nft", "delete", "table", "inet", "dunvex_hop").Run()
	}
	iptClear()
}

func nftApply(rules []Rule) error {
	var b strings.Builder
	b.WriteString("table inet dunvex_hop {\n  chain prerouting {\n    type nat hook prerouting priority dstnat; policy accept;\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "    fib daddr type local udp dport %d-%d counter redirect to :%d comment \"dunvex-hop\"\n", r.From, r.To, r.Port)
	}
	b.WriteString("  }\n}\n")
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// iptRule is one redirect, as "-t nat -A PREROUTING …" takes it: only to this
// server's own addresses (traffic it forwards, e.g. AmneziaWG's, is left alone).
func iptRule(r Rule) []string {
	return []string{"-p", "udp", "-m", "addrtype", "--dst-type", "LOCAL",
		"--dport", fmt.Sprintf("%d:%d", r.From, r.To), "-j", "REDIRECT", "--to-ports", strconv.Itoa(r.Port),
		"-m", "comment", "--comment", "dunvex-hop"}
}

func iptApply(rules []Rule) error {
	for _, bin := range []string{"iptables", "ip6tables"} {
		if _, err := exec.LookPath(bin); err != nil {
			continue
		}
		for _, r := range rules {
			args := append([]string{"-t", "nat", "-A", "PREROUTING"}, iptRule(r)...)
			if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
				if bin == "ip6tables" {
					break // no IPv6 NAT on this server: IPv4 still hops
				}
				return fmt.Errorf("%s: %v %s", bin, err, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

// iptClear deletes every rule marked dunvex-hop from the nat PREROUTING chain.
func iptClear() {
	for _, bin := range []string{"iptables", "ip6tables"} {
		if _, err := exec.LookPath(bin); err != nil {
			continue
		}
		out, err := exec.Command(bin, "-t", "nat", "-S", "PREROUTING").Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			if !strings.Contains(line, "dunvex-hop") || !strings.HasPrefix(line, "-A ") {
				continue
			}
			args := append([]string{"-t", "nat", "-D"}, splitRule(strings.TrimPrefix(line, "-A "))...)
			exec.Command(bin, args...).Run()
		}
	}
}

// splitRule splits an iptables -S line into arguments (quoted comments kept whole).
func splitRule(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == ' ' && !quoted:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
