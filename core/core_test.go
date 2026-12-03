// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"strings"
	"testing"
)

func TestBannerAndMeta(t *testing.T) {
	b := Banner()
	for _, want := range []string{Name, Copyright, License} {
		if !strings.Contains(b, want) {
			t.Fatalf("banner %q missing %q", b, want)
		}
	}
}

func TestEnginesComplete(t *testing.T) {
	ids := map[string]bool{}
	for _, e := range Engines() {
		if e.Name == "" || e.Meaning == "" || e.Role == "" {
			t.Fatalf("engine %+v has an empty field", e)
		}
		ids[e.ID] = true
	}
	for _, want := range []string{"nox", "velox", "lynx"} {
		if !ids[want] {
			t.Fatalf("engine %q missing from Engines()", want)
		}
	}
}

func TestLogRingBounded(t *testing.T) {
	for i := 0; i < logMax+50; i++ {
		Logf("line %d", i)
	}
	if got := len(Logs()); got > logMax {
		t.Fatalf("log ring holds %d lines, over the %d cap", got, logMax)
	}
}

func TestRegistryLifecycle(t *testing.T) {
	before := len(Running())
	unreg := Register("nox", "listen", "test", func() string { return "up" })
	got := Running()
	if len(got) != before+1 {
		t.Fatalf("registry has %d instances, want %d", len(got), before+1)
	}
	last := got[len(got)-1]
	if last.Engine != "nox" || last.State != "up" {
		t.Fatalf("registered instance wrong: %+v", last)
	}
	unreg()
	if len(Running()) != before {
		t.Fatalf("unregister did not remove the instance")
	}
	unreg() // idempotent
	if len(Running()) != before {
		t.Fatal("second unregister changed the count")
	}
}
