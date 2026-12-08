package relay

// The Bridge carriers added for shutdowns and heavy filtering: the polling
// carrier (ordinary HTTPS requests from the relay to the target, directly or
// through a CDN), the reverse DNS carrier (the relay asks its own network's
// resolvers about a zone the target answers), per-address carriers for a
// target with several addresses, and the volume budget each address counts
// against. bridge.go's constructors hand the new kinds to these.

import (
	"bufio"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/bridge"
)

// CertFor gives the server's real (CA-issued) certificate for one of its
// names, nil while it has none: the emergency HTTPS config serves it, and so
// does the target's polling carrier when it is reached by that name. Set at
// start.
var CertFor func(name string) *tls.Certificate

// AgentCert is the server's own self-signed certificate, which the polling
// carrier serves when it is reached by address (the relay pins it). Set at
// start; nil on a server without one.
var AgentCert *tls.Certificate

// DefaultBudgetDays is the window of a volume budget when none is set: the
// field reports saw an address blocked after about 50 GB in about four days.
const DefaultBudgetDays = 4

func newBudgets(gb, days int) *bridge.Budgets {
	if gb <= 0 {
		return nil
	}
	if days <= 0 {
		days = DefaultBudgetDays
	}
	return bridge.NewBudgets(int64(gb)<<30, time.Duration(days)*24*time.Hour)
}

func nameOr(s BridgeCarrierSpec, kind string) string {
	if s.Name != "" {
		return s.Name
	}
	return kind
}

// udpPerAddress is the relay's UDP carrier split by the target's addresses:
// one carrier each on the same port, each with that address's budget.
func udpPerAddress(s BridgeCarrierSpec, budgets *bridge.Budgets) []bridge.CarrierOpt {
	subs := bridge.NewUDPServers(":"+strconv.Itoa(s.Port), s.Peers)
	out := make([]bridge.CarrierOpt, 0, len(subs))
	for i, u := range subs {
		key := s.Budget // the last one takes any other address
		if i < len(s.Peers) {
			key = s.Peers[i]
		}
		out = append(out, bridge.CarrierOpt{Carrier: u, Priority: s.Priority, CapMBps: s.CapMBps, Budget: budgets.For(key)})
	}
	return out
}

// moreServerCarrier builds the relay side of the carriers bridge.go does not
// know; nil, nil for a kind nobody knows.
func moreServerCarrier(cfg *BridgeServerConfig, s BridgeCarrierSpec) (bridge.Carrier, error) {
	psk := []byte(cfg.PSK)
	switch s.Kind {
	case "poll":
		if s.URL == "" {
			return nil, errors.New("no address to request")
		}
		c, err := bridge.NewPollClient(strings.TrimRight(s.URL, "/")+bridge.DerivePollPath(psk), s.Dial, s.PinSHA)
		if err != nil {
			return nil, err
		}
		return c.Lane(s.Lane).Named(nameOr(s, "poll")), nil
	case "rdns":
		if s.Zone == "" || cfg.RDNSPub == "" {
			return nil, errors.New("no zone or key")
		}
		res := s.Resolvers
		if len(res) == 0 {
			res = SystemResolvers()
		}
		if len(res) == 0 {
			return nil, errors.New("no resolver to ask")
		}
		return bridge.NewReverseDNSClient(res, s.Zone, cfg.RDNSPub), nil
	}
	return nil, nil
}

// moreClientCarrier builds the target side of the carriers bridge.go does not
// know; nil, nil for a kind nobody knows.
func moreClientCarrier(cfg BridgeClientConfig, s BridgeCarrierSpec) (bridge.Carrier, error) {
	psk := []byte(cfg.PSK)
	switch s.Kind {
	case "poll":
		cert, err := pollCert(s)
		if err != nil {
			return nil, err
		}
		return bridge.NewPollServer(":"+strconv.Itoa(s.Port), bridge.DerivePollPath(psk), cert, true).Named(nameOr(s, "poll")), nil
	case "rdns":
		if s.Zone == "" || cfg.RDNSPriv == "" {
			return nil, errors.New("no zone or key")
		}
		port := s.Port
		if port == 0 {
			port = 53
		}
		return bridge.NewReverseDNSServer(":"+strconv.Itoa(port), cfg.RDNSPriv, s.Zone), nil
	}
	return nil, nil
}

// pollLanes is the target's polling carrier with one lane per address of its
// own: the relay's client for an address polls its lane, so what goes back
// leaves by that address and counts against its budget.
func pollLanes(cfg BridgeClientConfig, s BridgeCarrierSpec, budgets *bridge.Budgets) ([]bridge.CarrierOpt, error) {
	cert, err := pollCert(s)
	if err != nil {
		return nil, err
	}
	lanes := bridge.NewPollServers(":"+strconv.Itoa(s.Port), bridge.DerivePollPath([]byte(cfg.PSK)), cert, true, len(s.Lanes))
	out := make([]bridge.CarrierOpt, 0, len(lanes))
	for i, l := range lanes {
		out = append(out, bridge.CarrierOpt{Carrier: l.Named("poll " + s.Lanes[i]), Priority: s.Priority, CapMBps: s.CapMBps, Budget: budgets.For(s.Lanes[i])})
	}
	return out, nil
}

func pollCert(s BridgeCarrierSpec) (*tls.Certificate, error) {
	if s.Plain {
		return nil, nil
	}
	if s.ServerName != "" {
		if CertFor != nil {
			if cert := CertFor(s.ServerName); cert != nil {
				return cert, nil
			}
		}
		return nil, errors.New("no certificate for " + s.ServerName + " yet")
	}
	if AgentCert == nil {
		return nil, errors.New("no certificate to serve")
	}
	return AgentCert, nil
}

// SystemResolvers is the resolvers this server is set to use ("ip:53"), from
// /etc/resolv.conf: inside the country, its provider's, which reached zones
// abroad through Iran's shutdowns when little else did.
func SystemResolvers() []string {
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			if ip := net.ParseIP(fields[1]); ip != nil {
				out = append(out, net.JoinHostPort(ip.String(), "53"))
			}
		}
	}
	return out
}
