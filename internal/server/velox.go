package server

import (
	"github.com/pedramrj/dunvex/internal/porthop"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// veloxEndpoint is one node's Velox addresses: the vtls TCP port and the vudp
// port-hopping range (a single port when hopping is off), all at one IP. The
// Dunvex app opens one dvx session to it, bonding the carriers.
type veloxEndpoint struct {
	IP       string `json:"ip"`
	UDPLo    int    `json:"udpLo"`
	UDPHi    int    `json:"udpHi"`
	UDPPorts []int  `json:"udpPorts,omitempty"`
	TLSPort  int    `json:"tlsPort"`
}

// veloxEntry is the "velox" object of one app subscription entry: the server's
// identity (psk + static public key + decoy name), the user's own stream key,
// and the endpoints that reach this one node. userKey is std base64 of the 32
// raw bytes the app presents at the start of every stream.
type veloxEntry struct {
	PSK        string          `json:"psk"`
	ServerPub  string          `json:"serverPub"`
	ServerName string          `json:"serverName"`
	UserKey    string          `json:"userKey"`
	Endpoints  []veloxEndpoint `json:"endpoints"`
}

// veloxEntryFor builds the app entry-data for one Velox user inbound reached
// straight (relay == nil) or through one relay. It is called once per (inbound,
// relay): the endpoints are that ONE node's addresses (multi-homing to one
// node), not cross-relay bonding, so the app opens one dvx session per entry.
//
// It returns ok == false — a silent skip, as the subscription drops a linkless
// config — when the inbound is not a Velox user inbound, is disabled, the user
// may not use it, the user has no userKey yet, or no endpoint has an address.
func (s *Server) veloxEntryFor(in *store.Inbound, relay *store.Node, u *store.User) (e *veloxEntry, ok bool) {
	if !protocol.IsVelox(protocol.Get(in.Preset)) || !in.Enabled || !u.AllowsIn(in) || u.UserKey == "" {
		return nil, false
	}
	// Where the app dials. A relay stands in for the inbound's own server on the
	// same ports plus its shift; straight, it is the inbound's own address.
	host, shift := "", 0
	if relay != nil {
		host, shift = relay.Address, relay.RelayShift
	} else {
		host = protocol.LinkHost(in, s.envFor(in, s.Env(), s.nodeMap()))
	}
	if host == "" {
		return nil, false
	}
	ep := veloxEndpoint{IP: host, TLSPort: in.Port + shift}
	if lo, hi, err := porthop.Parse(in.Str(protocol.HopParam)); err == nil && lo > 0 {
		ep.UDPLo, ep.UDPHi = lo+shift, hi+shift
	} else {
		ep.UDPLo, ep.UDPHi = in.Port+shift, in.Port+shift // no hopping: the one UDP port
	}
	return &veloxEntry{
		PSK:        in.Str("psk"),
		ServerPub:  in.Str("publicKey"),
		ServerName: in.Str("sni"),
		UserKey:    u.UserKey,
		Endpoints:  []veloxEndpoint{ep},
	}, true
}
