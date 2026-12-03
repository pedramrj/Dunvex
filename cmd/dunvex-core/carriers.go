// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/core/nox"
	"github.com/pedramrj/dunvex/internal/bridge"
)

// carrierFlags collects the repeatable carrier flags for the nox commands.
// Each --udp/--icmp/--faketcp/--dns adds one carrier, the same on both ends.
type carrierFlags struct {
	udp     ports
	faketcp ports
	icmp    bool
	dns     string // "port:zone"
	dnsPriv string // server: dnstt private key (hex)
	dnsPub  string // client: dnstt public key (hex)
}

type ports []int

func (p *ports) String() string { return fmt.Sprint(*p) }
func (p *ports) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	*p = append(*p, v)
	return nil
}

// serverCarriers builds the relay-side (responder) carriers.
func (f carrierFlags) serverCarriers(psk []byte, targetIP string) ([]nox.Carrier, error) {
	id := bridge.DeriveICMPID(psk)
	var cs []nox.Carrier
	for _, p := range f.udp {
		cs = append(cs, nox.Carrier{Carrier: bridge.NewUDPServer(":" + strconv.Itoa(p)), Spec: nox.Spec{Kind: "udp", Port: p}})
	}
	for _, p := range f.faketcp {
		cs = append(cs, nox.Carrier{Carrier: bridge.NewFakeTCPServer(p), Spec: nox.Spec{Kind: "faketcp", Port: p}})
	}
	if f.icmp {
		// On the relay the server abroad sends the requests, so the relay
		// answers: serverRequests is false here.
		cs = append(cs, nox.Carrier{Carrier: bridge.NewICMPServer(false, id, targetIP), Spec: nox.Spec{Kind: "icmp"}})
	}
	if f.dns != "" {
		port, zone, err := splitDNS(f.dns)
		if err != nil {
			return nil, err
		}
		cs = append(cs, nox.Carrier{Carrier: bridge.NewDNSServer(":"+strconv.Itoa(port), f.dnsPriv, zone), Spec: nox.Spec{Kind: "dns", Port: port, Zone: zone}})
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("no carriers: add at least one --udp PORT")
	}
	return cs, nil
}

// clientCarriers builds the abroad-side (initiator) carriers aimed at relay.
func (f carrierFlags) clientCarriers(psk []byte, relay string) ([]nox.Carrier, error) {
	id := bridge.DeriveICMPID(psk)
	ip := resolve4(relay)
	var cs []nox.Carrier
	for _, p := range f.udp {
		c, err := bridge.NewUDPClient(net.JoinHostPort(relay, strconv.Itoa(p)))
		if err != nil {
			return nil, err
		}
		cs = append(cs, nox.Carrier{Carrier: c, Spec: nox.Spec{Kind: "udp", Port: p}})
	}
	for _, p := range f.faketcp {
		if ip == "" {
			continue
		}
		c, err := bridge.NewFakeTCPClient(ip, p)
		if err != nil {
			return nil, err
		}
		cs = append(cs, nox.Carrier{Carrier: c, Spec: nox.Spec{Kind: "faketcp", Port: p}})
	}
	if f.icmp && ip != "" {
		// The server abroad sends the echo requests and the relay replies, so
		// serverRequests is false on both ends (it names the relay, not abroad).
		c, err := bridge.NewICMPClient(ip, false, id)
		if err != nil {
			return nil, err
		}
		cs = append(cs, nox.Carrier{Carrier: c, Spec: nox.Spec{Kind: "icmp"}})
	}
	if f.dns != "" {
		port, zone, err := splitDNS(f.dns)
		if err != nil {
			return nil, err
		}
		cs = append(cs, nox.Carrier{Carrier: bridge.NewDNSClient(net.JoinHostPort(relay, strconv.Itoa(port)), zone, f.dnsPub), Spec: nox.Spec{Kind: "dns", Port: port, Zone: zone}})
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("no carriers: add at least one --udp PORT")
	}
	return cs, nil
}

func splitDNS(s string) (port int, zone string, err error) {
	a, b, ok := strings.Cut(s, ":")
	if !ok {
		return 0, "", fmt.Errorf("--dns wants PORT:ZONE, got %q", s)
	}
	port, err = strconv.Atoi(a)
	return port, b, err
}

func resolve4(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	addrs, err := net.LookupIP(host)
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if v4 := a.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}
