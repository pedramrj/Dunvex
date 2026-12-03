// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"crypto/rand"
	"fmt"

	"github.com/pedramrj/dunvex/core/dvx"
	"github.com/pedramrj/dunvex/core/selftest"
	"github.com/pedramrj/dunvex/core/velox"
)

// selftestCmd runs the detection self-checks against freshly generated sample
// output: padded datagram frames and a batch of real Velox ClientHellos (to
// show the sealed session id looks random). It is a quick, offline sanity
// check; the panel wires the same checks to live captures when asked.
func selftestCmd(_ []string) error {
	// Sample datagram frames: padded ciphertext, as a carrier sends.
	var frames [][]byte
	for i := 0; i < 64; i++ {
		f := make([]byte, 300+i*8)
		rand.Read(f)
		frames = append(frames, f)
	}
	res := selftest.Run(frames, nil, nil, nil)

	// A batch of real vtls ClientHellos, to check their session ids look like
	// the random ids a browser sends (no structure a filter could lock onto).
	kp, _ := dvx.GenerateKey()
	psk := dvx.NewPSK()
	res.Checks = append(res.Checks, helloCheck(kp.Pub, psk))

	fmt.Print(res.String())
	if !res.Passed() {
		return fmt.Errorf("one or more self-tests failed")
	}
	fmt.Println("all self-tests passed")
	return nil
}

// helloCheck builds real vtls ClientHellos and runs the entropy and FEP rules
// over the sealed part of their session ids, which must look fully random. A
// single id is too short to measure entropy on, so the sealed bytes of many
// ids are pooled into one buffer.
func helloCheck(serverPub [32]byte, psk []byte) selftest.Check {
	var pooled []byte
	for i := 0; i < 400; i++ {
		sid, ok := velox.SampleSessionID(serverPub, psk)
		if !ok {
			return selftest.Check{Name: "vtls-session-id", Pass: false, Detail: "could not build a sample hello"}
		}
		pooled = append(pooled, sid[8:]...) // the sealed bytes (skip the time)
	}
	c := selftest.CheckDatagramLooksEncrypted([][]byte{pooled})
	c.Name = "vtls-session-id"
	return c
}
