package awg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNATLive puts a client behind an interface of ours and a website, another
// client and a private network elsewhere, each in a network namespace of its
// own: with iptables and with nft alone, the client reaches the website under
// this server's address, and nothing else. Needs root and DUNVEX_TEST_ROOT=1.
func TestNATLive(t *testing.T) {
	if os.Getenv("DUNVEX_TEST_ROOT") != "1" || os.Geteuid() != 0 {
		t.Skip("needs root and DUNVEX_TEST_ROOT=1")
	}
	sh := func(cmd string) (string, error) {
		out, err := exec.Command("bash", "-c", cmd).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	must := func(cmd string) {
		t.Helper()
		if out, err := sh("set -e; " + cmd); err != nil {
			t.Fatalf("%s: %v %s", cmd, err, out)
		}
	}
	gone := "ip netns del dvxone; ip netns del dvxweb; ip link del dvxt0; ip link del dvxt1"
	sh(gone)
	t.Cleanup(func() { sh(gone) })
	// dvxt0 stands for the tunnel, dvxt1 for the way out
	must(`for n in "dvxone dvxt0 10.98.0.1/16 10.98.0.2/16 10.98.0.1" "dvxweb dvxt1 203.0.113.1/24 203.0.113.9/24 -"; do
	set -- $n
	ip netns add $1; ip link add $2 type veth peer name in0 netns $1
	ip addr add $3 dev $2; ip link set $2 up
	ip -n $1 addr add $4 dev in0; ip -n $1 link set in0 up; ip -n $1 link set lo up
	[ $5 = - ] || ip -n $1 route add default via $5
done
ip -n dvxweb addr add 10.55.0.9/24 dev in0; ip addr add 10.55.0.1/24 dev dvxt1
echo 1 > /proc/sys/net/ipv4/ip_forward`)
	reaches := func(ip string) bool {
		_, err := sh("ip netns exec dvxone ping -c 1 -W 1 " + ip)
		return err == nil
	}
	if reaches("203.0.113.9") {
		t.Fatal("the website answers before there is any NAT")
	}
	for _, way := range []struct {
		name string
		add  func(iface, subnet string) (natRules, error)
	}{{"iptables", iptablesNAT}, {"nft", nftNAT}} {
		if _, err := exec.LookPath(way.name); err != nil {
			t.Logf("%s is not here", way.name)
			continue
		}
		r, err := way.add("dvxt0", "10.98.0.0/16")
		if err != nil {
			t.Errorf("%s: %v", way.name, err)
			continue
		}
		if !reaches("203.0.113.9") {
			t.Errorf("%s: the client does not reach the website", way.name)
		}
		if reaches("10.55.0.9") {
			t.Errorf("%s: the client reaches a private network of this server", way.name)
		}
		r.remove()
		if reaches("203.0.113.9") {
			t.Errorf("%s: something is left behind", way.name)
		}
	}
}

// An iptables that is there and can do nothing does not keep AmneziaWG down where nft works.
func TestNATWithoutTheKernelsPart(t *testing.T) {
	bin := t.TempDir()
	tool := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	if _, err := addNAT("dvxt0", "10.98.0.0/16"); err == nil {
		t.Error("nothing is there, and it says it is done")
	}
	tool("iptables", "echo 'Warning: Extension MASQUERADE revision 0 not supported, missing kernel module?' >&2; exit 4")
	if _, err := addNAT("dvxt0", "10.98.0.0/16"); err == nil || !strings.Contains(err.Error(), "MASQUERADE") {
		t.Errorf("iptables alone: %v", err)
	}
	tool("nft", "exit 0")
	if r, err := addNAT("dvxt0", "10.98.0.0/16"); err != nil || !r.nft || len(r.ipt) != 0 {
		t.Errorf("with nft beside it: %+v, %v", r, err)
	}
	tool("nft", "echo 'Error: Could not process rule: Operation not supported' >&2; exit 1")
	if _, err := addNAT("dvxt0", "10.98.0.0/16"); err == nil || !strings.Contains(err.Error(), "MASQUERADE") || !strings.Contains(err.Error(), "Operation not supported") {
		t.Errorf("neither works: %v", err)
	}
	tool("iptables", "[ \"$1 $3\" = '-t -C' ] && exit 1; exit 0")
	if r, err := addNAT("dvxt0", "10.98.0.0/16"); err != nil || r.nft || len(r.ipt) == 0 {
		t.Errorf("an iptables that works: %+v, %v", r, err)
	}
}
