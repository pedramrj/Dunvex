// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"flag"
	"fmt"
	"net"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/nox"
)

// noxCmd runs `dunvex-core nox server|client`.
func noxCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("nox: say `server` or `client`")
	}
	role, rest := args[0], args[1:]
	fs := flag.NewFlagSet("nox "+role, flag.ContinueOnError)
	psk := fs.String("psk", "", "pre-shared key (base64)")
	staticPriv := fs.String("static-priv", "", "relay: static private key (base64)")
	serverPub := fs.String("server-pub", "", "abroad: relay's public key (base64)")
	relay := fs.String("relay", "", "abroad: relay host or IP")
	targetIP := fs.String("target-ip", "", "relay: abroad's IP (ICMP, when the config cannot learn it)")
	listenSocks := fs.String("listen-socks", "", "run a local SOCKS5 server here (host:port)")
	forward := fs.String("target", "", "carry every connection to this host:port instead of SOCKS")
	var cf carrierFlags
	fs.Var(&cf.udp, "udp", "add a UDP carrier on PORT (repeatable)")
	fs.Var(&cf.faketcp, "faketcp", "add a fake-TCP carrier on PORT (repeatable)")
	fs.BoolVar(&cf.icmp, "icmp", false, "add an ICMP carrier")
	fs.StringVar(&cf.dns, "dns", "", "add a DNS carrier, PORT:ZONE")
	fs.StringVar(&cf.dnsPriv, "dns-priv", "", "relay: dnstt private key (hex)")
	fs.StringVar(&cf.dnsPub, "dns-pub", "", "abroad: dnstt public key (hex)")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	pskB, err := dvx.ParseKey(*psk)
	if err != nil {
		return fmt.Errorf("--psk: %w", err)
	}

	switch role {
	case "server": // the relay inside Iran: listens, opens streams to abroad
		priv, err := dvx.ParseKey(*staticPriv)
		if err != nil {
			return fmt.Errorf("--static-priv: %w", err)
		}
		pub, err := dvx.PubFromPriv(priv)
		if err != nil {
			return err
		}
		cs, err := cf.serverCarriers(pskB[:], *targetIP)
		if err != nil {
			return err
		}
		srv, err := nox.Listen(nox.Config{PSK: pskB[:], Static: dvx.KeyPair{Priv: priv, Pub: pub}, Carriers: cs, Label: "cli relay"})
		if err != nil {
			return err
		}
		defer srv.Close()
		return runClientSide(srv.Open, *listenSocks, *forward)

	case "client": // the server abroad: dials the relay, serves targets
		pub, err := dvx.ParseKey(*serverPub)
		if err != nil {
			return fmt.Errorf("--server-pub: %w", err)
		}
		if *relay == "" {
			return fmt.Errorf("--relay is required")
		}
		cs, err := cf.clientCarriers(pskB[:], *relay)
		if err != nil {
			return err
		}
		cl, err := nox.Dial(nox.Config{PSK: pskB[:], ServerPub: pub, Carriers: cs, Label: "cli abroad"}, serveTarget)
		if err != nil {
			return err
		}
		defer cl.Close()
		fmt.Println("nox: dialling the relay; serving targets for its streams")
		select {} // serve until killed

	default:
		return fmt.Errorf("nox: unknown role %q", role)
	}
}

// runClientSide runs the stream-opening side: a SOCKS5 server, a fixed forward,
// or (with neither) it just holds the session open.
func runClientSide(open opener, socks, forward string) error {
	switch {
	case socks != "":
		return serveSOCKS(socks, func() (net.Conn, error) { return open() })
	case forward != "":
		a, b, ok := cut(forward, "=")
		if !ok {
			return fmt.Errorf("--target wants LISTEN=TARGET, e.g. :8080=example.com:80")
		}
		return serveForward(a, b, func() (net.Conn, error) { return open() })
	default:
		fmt.Println("session up; no --listen-socks or --target given, holding open")
		select {}
	}
}

func cut(s, sep string) (a, b string, ok bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}
