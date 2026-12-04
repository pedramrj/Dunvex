package main

import (
	"crypto/tls"

	"github.com/pedramrj/dunvex/internal/bridge"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
)

// shutdownWiring connects a node's pieces for internet shutdowns: the
// certificates the Bridge's polling carrier and a relay's emergency HTTPS
// serve, the reverse DNS carrier's zone on the engine's shared port 53, and
// the network watch that wakes a relay's dormant carriers and emergency
// configs (it stays idle until the panel sends a relay its config).
func shutdownWiring(mgr *engine.Manager, rl *relay.Relay, agentCert tls.Certificate, certDir string) *relay.NetWatch {
	relay.CertFor = tlsmgr.RealFor(func(name string) (string, string) { return tlsmgr.Paths(certDir, name) })
	relay.AgentCert = &agentCert
	bridgeZoneHook(mgr)
	return relay.NewNetWatch(rl.SetNetState)
}

// panelShutdownWiring is the same for the panel's own server, which can be a
// Bridge relay's target too: the polling carrier serves the panel's
// certificate (CA-issued when it has one, else the self-signed one the relay
// pins), and the reverse DNS zone shares port 53.
func panelShutdownWiring(mgr *engine.Manager, certPaths func() (cert, key string)) {
	relay.CertFor = tlsmgr.RealFor(func(string) (string, string) { return certPaths() })
	if c, k := certPaths(); c != "" && k != "" {
		if pair, err := tls.LoadX509KeyPair(c, k); err == nil {
			relay.AgentCert = &pair
		}
	}
	bridgeZoneHook(mgr)
}

// bridgeZoneHook lets a Bridge carrier answer its DNS zone on the port 53 the
// engine already shares between this server's DNS tunnels.
func bridgeZoneHook(mgr *engine.Manager) {
	bridge.DNSZoneHook = func(zone, addr string) func() {
		if engine.SetBridgeZone(zone, addr) {
			go mgr.Apply()
		}
		return func() {
			if engine.SetBridgeZone(zone, "") {
				go mgr.Apply()
			}
		}
	}
}
