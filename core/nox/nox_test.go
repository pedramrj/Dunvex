// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package nox

import (
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
)

type rig struct {
	srv  *Server
	cli  *Client
	rel  []*dvx.MemCarrier // relay ends
	abr  []*dvx.MemCarrier // abroad ends
	spec []Spec
}

func newRig(t *testing.T, specs []Spec, opts []dvx.MemOpts, handle func(net.Conn)) *rig {
	t.Helper()
	kp, err := dvx.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	psk := dvx.NewPSK()
	r := &rig{spec: specs}
	var relC, abrC []Carrier
	for i, s := range specs {
		o := dvx.MemOpts{Delay: 10 * time.Millisecond}
		if i < len(opts) {
			o = opts[i]
		}
		// a is abroad (it dials), b is the relay.
		a, b := dvx.MemPair(s.Kind, o, o)
		r.abr, r.rel = append(r.abr, a), append(r.rel, b)
		relC = append(relC, Carrier{Carrier: b, Spec: s})
		abrC = append(abrC, Carrier{Carrier: a, Spec: s})
	}
	r.srv, err = Listen(Config{PSK: psk, Static: kp, Carriers: relC, Label: "test relay"})
	if err != nil {
		t.Fatal(err)
	}
	r.cli, err = Dial(Config{PSK: psk, ServerPub: kp.Pub, Carriers: abrC, Label: "test abroad"}, handle)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.cli.Close(); r.srv.Close() })
	deadline := time.Now().Add(10 * time.Second)
	for r.srv.Links() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the server abroad never reached the relay")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return r
}

func echoHandler(c net.Conn) {
	defer c.Close()
	io.Copy(c, c)
}

// roundTrip sends n bytes over a new stream and checks they come back.
func roundTrip(t *testing.T, r *rig, n int, timeout time.Duration) time.Duration {
	t.Helper()
	st, err := r.srv.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	msg := make([]byte, n)
	rand.Read(msg)
	start := time.Now()
	st.SetDeadline(start.Add(timeout))
	go st.Write(msg)
	got := make([]byte, n)
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatalf("echo of %d bytes: %v", n, err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatal("echo differs")
	}
	return time.Since(start)
}

func TestShapeDefaultsAndOverrides(t *testing.T) {
	bps, pps := Shape(Spec{Kind: "icmp"})
	if bps != 27_000_000 || pps != 45_000 {
		t.Fatalf("icmp default %d B/s %d pps", bps, pps)
	}
	bps, pps = Shape(Spec{Kind: "icmp", CapMBps: 10, CapPPS: 20_000})
	if bps != 10_000_000 || pps != 20_000 {
		t.Fatalf("icmp override %d B/s %d pps", bps, pps)
	}
	if bps, pps = Shape(Spec{Kind: "udp"}); bps != 0 || pps != 0 {
		t.Fatalf("udp has caps %d %d", bps, pps)
	}
	if _, pps = Shape(Spec{Kind: "dns"}); pps == 0 {
		t.Fatal("dns has no packet cap")
	}
}

// The relay opens streams, the server abroad answers them: the Bridge's
// direction, over three bonded carriers.
func TestRelayOpensStreamsAbroadAnswers(t *testing.T) {
	r := newRig(t, []Spec{{Kind: "icmp"}, {Kind: "udp"}, {Kind: "dns"}}, nil, echoHandler)
	d := roundTrip(t, r, 2<<20, 20*time.Second)
	t.Logf("2 MiB echo over three carriers in %v", d)
	var running bool
	for _, in := range core.Running() {
		if in.Engine == "nox" && in.Role == "listen" {
			running = true
		}
	}
	if !running {
		t.Fatal("the Nox listener is not registered")
	}
	h := r.srv.Health()
	if !h.Up || h.CarriersUp != 3 {
		t.Fatalf("health %+v", h)
	}
}

// A carrier with a cap is held under it while another takes the rest.
func TestICMPCapIsKept(t *testing.T) {
	fast := dvx.MemOpts{Delay: 10 * time.Millisecond}
	r := newRig(t, []Spec{{Kind: "icmp", CapMBps: 1}, {Kind: "udp"}}, []dvx.MemOpts{fast, fast}, echoHandler)
	start := time.Now()
	roundTrip(t, r, 4<<20, 30*time.Second)
	secs := time.Since(start).Seconds()
	st := r.srv.Stats()
	icmp := st.Carriers[0].SentB
	rate := float64(icmp) / secs
	t.Logf("icmp carried %d bytes in %.1f s (%.2f MB/s under a 1 MB/s cap); udp %d", icmp, secs, rate/1e6, st.Carriers[1].SentB)
	if rate > 1.15e6 {
		t.Fatalf("icmp went %.2f MB/s over its 1 MB/s cap", rate/1e6)
	}
}

// Every stream keeps working while carriers come and go, as long as one is up.
func TestStreamSurvivesCarrierLoss(t *testing.T) {
	r := newRig(t, []Spec{{Kind: "icmp"}, {Kind: "dns"}}, nil, echoHandler)
	st, err := r.srv.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	buf := make([]byte, 64<<10)
	for round := 0; round < 4; round++ {
		blocked := round % 2
		r.abr[blocked].Block(true)
		r.abr[1-blocked].Block(false)
		rand.Read(buf)
		st.SetDeadline(time.Now().Add(20 * time.Second))
		go st.Write(buf)
		got := make([]byte, len(buf))
		if _, err := io.ReadFull(st, got); err != nil {
			t.Fatalf("round %d (carrier %d blocked): %v", round, blocked, err)
		}
		if !bytes.Equal(got, buf) {
			t.Fatalf("round %d: echo differs", round)
		}
	}
}

// In standby the link costs almost nothing and wakes at once.
func TestStandbyAndWake(t *testing.T) {
	r := newRig(t, []Spec{{Kind: "icmp"}}, nil, echoHandler)
	r.srv.SetStandby(true)
	r.cli.SetStandby(true)
	time.Sleep(400 * time.Millisecond)
	s0, _, _ := r.abr[0].Counters()
	time.Sleep(3 * time.Second)
	s1, _, _ := r.abr[0].Counters()
	if s1-s0 > 2 {
		t.Fatalf("%d frames in 3 s of standby", s1-s0)
	}
	r.srv.SetStandby(false)
	r.cli.SetStandby(false)
	if d := roundTrip(t, r, 64<<10, 10*time.Second); d > 3*time.Second {
		t.Fatalf("waking took %v", d)
	}
}
