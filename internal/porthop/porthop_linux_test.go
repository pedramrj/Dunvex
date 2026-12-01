//go:build linux

package porthop

import (
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestRedirectLive sends UDP from another network namespace to a port in the
// range and expects the answer of the one listening port, with nft and then
// with iptables. Needs root and DUNVEX_TEST_ROOT=1.
func TestRedirectLive(t *testing.T) {
	if os.Getenv("DUNVEX_TEST_ROOT") != "1" || os.Geteuid() != 0 {
		t.Skip("needs root and DUNVEX_TEST_ROOT=1")
	}
	sh := func(cmd string) string {
		out, err := exec.Command("bash", "-c", cmd).CombinedOutput()
		if err != nil {
			t.Logf("%s: %v %s", cmd, err, out)
		}
		return string(out)
	}
	sh("ip netns del dvxhop 2>/dev/null; ip link del dvxa 2>/dev/null; ip netns add dvxhop && ip link add dvxa type veth peer name dvxb && " +
		"ip link set dvxb netns dvxhop && ip addr add 10.77.0.1/24 dev dvxa && ip link set dvxa up && " +
		"ip netns exec dvxhop ip addr add 10.77.0.2/24 dev dvxb && ip netns exec dvxhop ip link set dvxb up && ip netns exec dvxhop ip link set lo up")
	defer sh("ip netns del dvxhop; ip link del dvxa 2>/dev/null")

	echo, err := net.ListenPacket("udp", "0.0.0.0:4444")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, a, err := echo.ReadFrom(buf)
			if err != nil {
				return
			}
			echo.WriteTo(append([]byte("echo:"), buf[:n]...), a)
		}
	}()
	ask := func(port string) string {
		return strings.TrimSpace(sh(`ip netns exec dvxhop bash -c 'exec 3<>/dev/udp/10.77.0.1/` + port + `; printf hi >&3; timeout 2 head -c 7 <&3'`))
	}
	if got := ask("4444"); got != "echo:hi" {
		t.Fatalf("the port itself: %q", got)
	}
	if got := ask("20050"); got == "echo:hi" {
		t.Fatal("answered before any redirect")
	}
	rules := []Rule{{From: 20000, To: 20100, Port: 4444}}
	for _, way := range []string{"nft", "iptables"} {
		var err error
		if way == "nft" {
			if _, e := exec.LookPath("nft"); e != nil {
				continue
			}
			err = nftApply(rules)
		} else {
			err = iptApply(rules)
		}
		if err != nil {
			t.Fatalf("%s: %v", way, err)
		}
		if got := ask("20050"); got != "echo:hi" {
			t.Errorf("%s: a port in the range should reach 4444: %q (%s)", way, got, sh("nft list ruleset; iptables -t nat -S PREROUTING"))
		}
		if got := ask("20200"); got == "echo:hi" {
			t.Errorf("%s: a port outside the range was redirected", way)
		}
		clear()
		if got := ask("20051"); got == "echo:hi" {
			t.Errorf("%s: still redirected after the rules were removed", way)
		}
		if out := sh("nft list ruleset 2>/dev/null; iptables -t nat -S PREROUTING"); strings.Contains(out, "dunvex") {
			t.Errorf("%s: rules left behind: %s", way, out)
		}
	}
	// Apply picks a way itself and replaces only its own rules
	if err := Apply(rules); err != nil {
		t.Fatal(err)
	}
	if got := ask("20077"); got != "echo:hi" {
		t.Errorf("Apply: %q", got)
	}
	Close()
	if got := ask("20078"); got == "echo:hi" {
		t.Error("Close left the redirect")
	}
}
