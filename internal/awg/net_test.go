package awg

import (
	"regexp"
	"strings"
	"testing"
)

// nft refuses a whole table when a chain has the name of one of its words.
func TestNFTChainNames(t *testing.T) {
	words := " accept add chain continue counter ct delete drop dup element ether fib flow flush fwd goto hash hook icmp insert ip iif iifname jump limit log mark masquerade meta meter mh notrack numgen oif oifname osf policy priority queue quota redirect reject reset return rt rule set snat dnat socket synproxy table tcp tproxy type udp vlan "
	chains := regexp.MustCompile(`chain (\S+) `).FindAllStringSubmatch(nftTable("dvxawg0", "10.67.0.0/16"), -1)
	if len(chains) != 2 {
		t.Fatalf("chains: %v", chains)
	}
	for _, c := range chains {
		if strings.Contains(words, " "+c[1]+" ") {
			t.Errorf("%q is a word of nft's own language", c[1])
		}
	}
}
