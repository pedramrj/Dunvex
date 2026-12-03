// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package selftest runs the published traffic-detection rules against Dunvex
// Core's own output, so a change that makes the engines look like a proxy is
// caught here rather than by a censor. It checks the things the research says
// a filter looks at: the "fully encrypted traffic" heuristics (entropy,
// popcount, printable prefixes and length), the early-record sizes a TLS-in-TLS
// detector keys on, and whether the vtls fallback answers a prober exactly as
// the real site does.
//
// Nothing here talks to the network by itself; the caller feeds it sample
// frames and (for the probe check) the two byte streams to compare. The CLI's
// `selftest` wires it to live captures when asked.
package selftest

import (
	"fmt"
	"math"
	"math/bits"
)

// Check is one rule's verdict.
type Check struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

// Result is the whole self-test.
type Result struct {
	Checks []Check `json:"checks"`
}

// Passed reports whether every check passed.
func (r Result) Passed() bool {
	for _, c := range r.Checks {
		if !c.Pass {
			return false
		}
	}
	return true
}

func (r Result) String() string {
	s := ""
	for _, c := range r.Checks {
		mark := "PASS"
		if !c.Pass {
			mark = "FAIL"
		}
		s += fmt.Sprintf("[%s] %s — %s\n", mark, c.Name, c.Detail)
	}
	return s
}

// ---------------------------------------------------------------- the FEP rules

// The GFW's "fully encrypted traffic" classifier (Wu et al., USENIX Security
// 2023) lets a packet through as "not fully encrypted" — and so exempt from the
// block it applies to proxies — when ANY of five rules match. A datagram
// carrier's frames must match at least one, or they look like a random-bytes
// proxy. The rules, on the first packet's payload:
//
//	Ex1  popcount/len is <= 3.4 or >= 4.6 (too few or too many set bits)
//	Ex2  the first six bytes are all printable ASCII (0x20–0x7e)
//	Ex3  more than half the bytes are printable ASCII
//	Ex4  more than 20 contiguous printable-ASCII bytes anywhere
//	Ex5  the packet is <= 6 bytes
//
// Dunvex's datagram frames are padded ciphertext, so they deliberately do NOT
// match (they are meant to look fully encrypted where that is allowed). This
// check reports which rules a sample triggers, so we know exactly how a FEP
// filter would classify it — the useful signal for deciding where a datagram
// carrier is safe to use.
type FEP struct {
	Ex1, Ex2, Ex3, Ex4, Ex5 bool
}

// ExemptCount is how many of the five rules match (0 means the filter treats
// the packet as fully encrypted, i.e. a proxy).
func (f FEP) ExemptCount() int {
	n := 0
	for _, b := range []bool{f.Ex1, f.Ex2, f.Ex3, f.Ex4, f.Ex5} {
		if b {
			n++
		}
	}
	return n
}

// AnalyzeFEP runs the five rules over one packet payload.
func AnalyzeFEP(p []byte) FEP {
	var f FEP
	if len(p) == 0 {
		return f
	}
	set := 0
	for _, b := range p {
		set += bits.OnesCount8(b)
	}
	ratio := float64(set) / float64(len(p))
	f.Ex1 = ratio <= 3.4 || ratio >= 4.6
	f.Ex5 = len(p) <= 6

	printable := func(b byte) bool { return b >= 0x20 && b <= 0x7e }
	first6 := true
	for i := 0; i < 6 && i < len(p); i++ {
		if !printable(p[i]) {
			first6 = false
			break
		}
	}
	f.Ex2 = first6 && len(p) >= 6

	printCount, run, maxRun := 0, 0, 0
	for _, b := range p {
		if printable(b) {
			printCount++
			run++
			if run > maxRun {
				maxRun = run
			}
		} else {
			run = 0
		}
	}
	f.Ex3 = printCount*2 > len(p)
	f.Ex4 = maxRun > 20
	return f
}

// CheckDatagramLooksEncrypted verifies a set of datagram frames look fully
// encrypted: high, even entropy and no FEP exemption, as a padded-ciphertext
// carrier should. (Where random UDP is blocked, Lynx moves away from it; this
// only confirms the bytes carry no structure of their own.)
func CheckDatagramLooksEncrypted(frames [][]byte) Check {
	if len(frames) == 0 {
		return Check{Name: "datagram-entropy", Pass: false, Detail: "no frames given"}
	}
	exempt := 0
	for _, f := range frames {
		if AnalyzeFEP(f).ExemptCount() > 0 {
			exempt++
		}
	}
	mean := meanEntropy(frames)
	// The precise signal is that no frame triggers a FEP exemption rule; the
	// entropy floor is only a sanity check against obviously-structured bytes.
	// Short frames cannot reach 8 bits/byte (too few samples for 256 values),
	// so the floor is deliberately low — 6 bits/byte catches structure without
	// flagging a few hundred bytes of genuine ciphertext.
	pass := mean >= 6.0 && exempt == 0
	return Check{
		Name:   "datagram-entropy",
		Pass:   pass,
		Detail: fmt.Sprintf("mean entropy %.2f bits/byte over %d frames; %d would be FEP-exempt (want high entropy, 0 exempt)", mean, len(frames), exempt),
	}
}

func shannon(p []byte) float64 {
	if len(p) == 0 {
		return 0
	}
	var count [256]int
	for _, b := range p {
		count[b]++
	}
	e := 0.0
	n := float64(len(p))
	for _, c := range count {
		if c == 0 {
			continue
		}
		pr := float64(c) / n
		e -= pr * math.Log2(pr)
	}
	return e
}

func meanEntropy(frames [][]byte) float64 {
	if len(frames) == 0 {
		return 0
	}
	sum := 0.0
	for _, f := range frames {
		sum += shannon(f)
	}
	return sum / float64(len(frames))
}
