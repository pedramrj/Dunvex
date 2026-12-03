// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"fmt"

	"github.com/pedramrj/dunvex/core/dvx"
)

// keygen prints a fresh static key pair and a pre-shared key. The server keeps
// the private key; both ends share the PSK and the server's public key.
func keygen(_ []string) error {
	kp, err := dvx.GenerateKey()
	if err != nil {
		return err
	}
	fmt.Println("# Dunvex Core keys — keep the private key secret")
	fmt.Printf("psk          %s\n", dvx.EncodeKey(toArr(dvx.NewPSK())))
	fmt.Printf("static-priv  %s\n", dvx.EncodeKey(kp.Priv))
	fmt.Printf("static-pub   %s\n", dvx.EncodeKey(kp.Pub))
	return nil
}

func toArr(b []byte) [32]byte {
	var a [32]byte
	copy(a[:], b)
	return a
}
