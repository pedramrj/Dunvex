package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
)

func TestNodeHost(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := nodeHost(st, func() string { return "203.0.113.9" }); got != "203.0.113.9" {
		t.Errorf("the address is %q", got)
	}
	if got := nodeHost(st, func() string { return "" }); got != "127.0.0.1" {
		t.Errorf("without one it is %q", got)
	}
	st.SetSetting("node_host", "node.example.com")
	if got := nodeHost(st, func() string { t.Error("asked for an address that was given"); return "" }); got != "node.example.com" {
		t.Errorf("the given one is %q", got)
	}
}

// The start waits for no answer: what depends on the address is put right when
// the answer comes, and a server that gets none says what is missing.
func TestFollowAddress(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	answer := "203.0.113.9"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(answer)) }))
	defer srv.Close()
	services, file := sysinfo.Services, sysinfo.AddressFile
	defer func() { sysinfo.Services, sysinfo.AddressFile = services, file }()
	sysinfo.Services, sysinfo.AddressFile = []string{srv.URL}, filepath.Join(t.TempDir(), "public-ip")
	if sysinfo.KnownIP() != "" {
		t.Skip("this machine has a public address of its own")
	}
	start := func() (applied int, said string) {
		before := st.Events(100)
		sys := sysinfo.NewSampler()
		followAddress("", sys, st, func() { applied++ })
		after := st.Events(100)
		for _, e := range after[:len(after)-len(before)] {
			said += e.Message
		}
		return
	}
	if n, said := start(); n != 1 || said != "" {
		t.Errorf("the first answer: %d times applied, %q", n, said)
	}
	answer = ""
	sysinfo.AddressFile = filepath.Join(t.TempDir(), "public-ip")
	if n, said := start(); n != 0 || !strings.Contains(said, "public address") || !strings.Contains(said, "Settings") {
		t.Errorf("no answer: %d times applied, %q", n, said)
	}
	st.SetSetting("domain", "vpn.example.com")
	if n, said := start(); n != 0 || said != "" {
		t.Errorf("links carry the domain: %d times applied, %q", n, said)
	}
}
