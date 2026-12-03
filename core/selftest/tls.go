// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package selftest

import (
	"bytes"
	"fmt"
)

// A TLS-in-TLS detector (Xue et al., USENIX Security 2024) spots a proxy that
// runs real TLS inside a TLS tunnel by the sizes and timing of the first few
// application-data records after the handshake: an inner ClientHello and
// ServerHello have telltale sizes, and the first inner record is small and
// quickly answered. Velox's vtls runs no inner TLS — it carries dvx frames
// straight in application-data — so the first records must NOT look like an
// inner handshake.

// Record is one application-data record as seen on the wire.
type Record struct {
	Len        int // the record's payload length
	FromClient bool
	TimeMs     int64 // ms since the handshake finished
}

// CheckNoInnerHandshake looks at the first few application-data records and
// fails if they resemble an inner TLS handshake: a small client record (an
// inner ClientHello, typically 256–600 bytes with SNI) immediately followed by
// a large server record (an inner ServerHello + certificate, often > 1000
// bytes) within a short gap. Velox's first records carry ordinary data and
// should not fall into that shape.
func CheckNoInnerHandshake(recs []Record) Check {
	suspicious := ""
	for i := 0; i+1 < len(recs) && i < 4; i++ {
		a, b := recs[i], recs[i+1]
		if a.FromClient && !b.FromClient &&
			a.Len >= 200 && a.Len <= 700 &&
			b.Len >= 900 &&
			b.TimeMs-a.TimeMs >= 0 && b.TimeMs-a.TimeMs <= 100 {
			suspicious = fmt.Sprintf("records %d/%d look like an inner ClientHello (%dB) then ServerHello (%dB) %dms apart",
				i, i+1, a.Len, b.Len, b.TimeMs-a.TimeMs)
			break
		}
	}
	return Check{
		Name:   "no-tls-in-tls",
		Pass:   suspicious == "",
		Detail: orOK(suspicious, "first records do not resemble an inner TLS handshake"),
	}
}

// CheckProbeMatchesDecoy compares what the vtls server sends an unauthenticated
// prober with what the real decoy site sends the same prober. They must be
// byte-for-byte identical, because the server splices a stranger straight to
// the decoy: any difference is a distinguisher.
func CheckProbeMatchesDecoy(fromServer, fromDecoy []byte) Check {
	if len(fromServer) == 0 && len(fromDecoy) == 0 {
		return Check{Name: "probe-matches-decoy", Pass: false, Detail: "no bytes captured on either side"}
	}
	if bytes.Equal(fromServer, fromDecoy) {
		return Check{Name: "probe-matches-decoy", Pass: true, Detail: fmt.Sprintf("prober got identical %d bytes from the server and the decoy", len(fromServer))}
	}
	n := commonPrefix(fromServer, fromDecoy)
	return Check{
		Name:   "probe-matches-decoy",
		Pass:   false,
		Detail: fmt.Sprintf("a prober could tell the server from the decoy: %d/%d bytes matched, then they differ", n, max(len(fromServer), len(fromDecoy))),
	}
}

func commonPrefix(a, b []byte) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func orOK(detail, ok string) string {
	if detail == "" {
		return ok
	}
	return detail
}

// Run bundles the checks a caller has samples for into one Result. A nil or
// empty argument skips that check.
func Run(datagrams [][]byte, records []Record, probeServer, probeDecoy []byte) Result {
	var r Result
	if len(datagrams) > 0 {
		r.Checks = append(r.Checks, CheckDatagramLooksEncrypted(datagrams))
	}
	if len(records) > 0 {
		r.Checks = append(r.Checks, CheckNoInnerHandshake(records))
	}
	if probeServer != nil || probeDecoy != nil {
		r.Checks = append(r.Checks, CheckProbeMatchesDecoy(probeServer, probeDecoy))
	}
	return r
}
