// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/velox"
)

// endpoints is a repeatable --endpoint IP[:tlsport] flag.
type endpoints []velox.Endpoint

func (e *endpoints) String() string { return fmt.Sprint(*e) }
func (e *endpoints) Set(s string) error {
	ip, port, ok := strings.Cut(s, ":")
	ep := velox.Endpoint{IP: ip}
	if ok {
		p, err := strconv.Atoi(port)
		if err != nil {
			return err
		}
		ep.TLSPort = p
	}
	*e = append(*e, ep)
	return nil
}

// veloxCmd runs `dunvex-core velox server|client`.
func veloxCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("velox: say `server` or `client`")
	}
	role, rest := args[0], args[1:]
	fs := flag.NewFlagSet("velox "+role, flag.ContinueOnError)
	psk := fs.String("psk", "", "pre-shared key (base64)")
	staticPriv := fs.String("static-priv", "", "server abroad: static private key (base64)")
	serverPub := fs.String("server-pub", "", "relay: server's public key (base64)")
	serverName := fs.String("server-name", "www.example.com", "vtls SNI")
	dest := fs.String("dest", "", "server abroad: real site to splice strangers to (host:port)")
	bind := fs.String("bind", "", "server abroad: IP to listen on (empty = all)")
	listenSocks := fs.String("listen-socks", "", "relay: run a local SOCKS5 server here (host:port)")
	forward := fs.String("target", "", "relay: carry every connection to LISTEN=TARGET instead of SOCKS")
	var eps endpoints
	fs.Var(&eps, "endpoint", "add a foreign endpoint IP[:tlsport] (repeatable)")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	pskB, err := dvx.ParseKey(*psk)
	if err != nil {
		return fmt.Errorf("--psk: %w", err)
	}
	if len(eps) == 0 {
		return fmt.Errorf("--endpoint is required (at least one)")
	}

	switch role {
	case "server": // the server abroad: listens, serves targets
		priv, err := dvx.ParseKey(*staticPriv)
		if err != nil {
			return fmt.Errorf("--static-priv: %w", err)
		}
		pub, err := dvx.PubFromPriv(priv)
		if err != nil {
			return err
		}
		srv, err := velox.Listen(velox.Config{
			PSK: pskB[:], Static: dvx.KeyPair{Priv: priv, Pub: pub}, Endpoints: eps,
			ServerName: *serverName, Dest: *dest, Label: "cli server",
		}, *bind, serveTarget)
		if err != nil {
			return err
		}
		defer srv.Close()
		fmt.Println("velox: listening abroad; serving targets for the relay's streams")
		select {}

	case "client": // the relay inside Iran: dials, opens streams
		pub, err := dvx.ParseKey(*serverPub)
		if err != nil {
			return fmt.Errorf("--server-pub: %w", err)
		}
		cl, err := velox.Dial(velox.Config{
			PSK: pskB[:], ServerPub: pub, Endpoints: eps, ServerName: *serverName, Label: "cli relay",
		})
		if err != nil {
			return err
		}
		defer cl.Close()
		return runClientSide(cl.Open, *listenSocks, *forward)

	default:
		return fmt.Errorf("velox: unknown role %q", role)
	}
}
