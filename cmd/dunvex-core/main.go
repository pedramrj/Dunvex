// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command dunvex-core is the standalone Dunvex Core program: it runs the Nox
// and Velox engines without the panel, for testing a link end to end and for
// anyone who wants the tunnel on its own. The relay and the node agent embed
// the same packages (core/nox, core/velox, core/lynx) instead of this binary.
//
//	dunvex-core version
//	dunvex-core keygen
//	dunvex-core nox   server|client [flags]
//	dunvex-core velox server|client [flags]
//	dunvex-core selftest
package main

import (
	"fmt"
	"os"

	"github.com/pedramrj/dunvex/core"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "version", "-v", "--version":
		fmt.Println(core.Banner())
		for _, e := range core.Engines() {
			fmt.Printf("  %-12s %s — %s\n", e.Name, e.Meaning, e.Role)
		}
		return
	case "keygen":
		err = keygen(os.Args[2:])
	case "nox":
		err = noxCmd(os.Args[2:])
	case "velox":
		err = veloxCmd(os.Args[2:])
	case "selftest":
		err = selftestCmd(os.Args[2:])
	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "dunvex-core: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dunvex-core:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `dunvex-core — Dunvex Core, the engine family

usage:
  dunvex-core version
  dunvex-core keygen
  dunvex-core nox   server --psk <b64> --static-priv <b64> [--icmp] [--udp PORT] ... --listen-socks ADDR|--target HOST:PORT
  dunvex-core nox   client --psk <b64> --server-pub <b64> --relay HOST ...        --listen-socks ADDR|--target HOST:PORT
  dunvex-core velox server --psk <b64> --static-priv <b64> --bind IP --dest HOST:PORT [--endpoint ...]
  dunvex-core velox client --psk <b64> --server-pub <b64> --endpoint IP[:tlsport] ... --listen-socks ADDR
  dunvex-core selftest

Keys come from `+"`dunvex-core keygen`"+`. Every byte on the wire is random or a
faithful copy of a real protocol; see docs/CORE.md.
`)
}
