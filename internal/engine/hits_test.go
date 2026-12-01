package engine

import (
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// A relayed user's loopback alias becomes the user's own address and relay;
// each device keeps the protocols it used; the bytes of an interval are spread
// over the addresses that used that protocol.
func TestDevicesAndHits(t *testing.T) {
	m := &Manager{dev: newDevices()}
	m.dev.alias = func(ip string) (string, int64, bool) {
		if ip == "127.77.0.9" {
			return "203.0.113.5", 4, true
		}
		return "", 0, false
	}
	now := time.Now().Unix()
	m.dev.record("alice", "127.77.0.9", now, 0, 3, 0) // through relay 4, by inbound 3
	m.dev.record("alice", "198.51.100.7", now, 0, 3, 0)
	m.dev.record("alice", "198.51.100.7", now, 0, 5, 0)
	m.dev.record("bob", "127.0.0.1", now, 0, 3, 0) // loopback (the health check): no device

	list := m.dev.list("alice", now-60)
	if len(list) != 2 {
		t.Fatalf("devices %+v", list)
	}
	byIP := map[string]Device{}
	for _, d := range list {
		byIP[d.IP] = d
	}
	if d := byIP["203.0.113.5"]; d.Relay != 4 || len(d.Inbounds) != 1 || d.Inbounds[0] != 3 {
		t.Fatalf("relayed device %+v", d)
	}
	if d := byIP["198.51.100.7"]; d.Relay != 0 || len(d.Inbounds) != 2 {
		t.Fatalf("direct device %+v", d)
	}
	if len(m.dev.list("bob", now-60)) != 0 {
		t.Fatal("a loopback address became a device")
	}

	// Xray: 1000 bytes through inbound 3 (two addresses), 300 through 5 (one)
	m.addHits(now, map[userInbound]int64{{"alice", 3}: 1000, {"alice", 5}: 300}, nil)
	got := map[hitKey]int64{}
	for _, h := range m.TakeHits() {
		got[hitKey{h.User, h.IP, h.Inbound, h.Relay}] = h.Bytes
	}
	if got[hitKey{"alice", "203.0.113.5", 3, 4}] != 500 || got[hitKey{"alice", "198.51.100.7", 3, 0}] != 500 || got[hitKey{"alice", "198.51.100.7", 5, 0}] != 300 {
		t.Fatalf("hits %+v", got)
	}
	if len(m.TakeHits()) != 0 {
		t.Fatal("hits handed out twice")
	}

	// sing-box: bytes per user, over its own inbounds only
	m.dev.singboxLine("[11 0ms] inbound/vless[in-8]: inbound connection from 192.0.2.44:5555")
	m.dev.singboxLine("[11 0ms] inbound/vless[in-8]: [alice] inbound connection to example.com:443")
	m.addHits(now, nil, map[string]int64{"alice": 900})
	hits := m.TakeHits()
	if len(hits) != 1 || hits[0].IP != "192.0.2.44" || hits[0].Inbound != 8 || hits[0].Bytes != 900 {
		t.Fatalf("sing-box hits %+v", hits)
	}
}

func TestXrayEmail(t *testing.T) {
	if e := protocol.XrayEmail("alice", 3); e != "alice@3" {
		t.Fatal(e)
	}
	for in, want := range map[string][2]any{"alice@3": {"alice", int64(3)}, "alice": {"alice", int64(0)}, "a.b-c@12": {"a.b-c", int64(12)}, "x@y": {"x@y", int64(0)}} {
		n, id := protocol.SplitEmail(in)
		if n != want[0] || id != want[1] {
			t.Fatalf("%s → %s %d", in, n, id)
		}
	}
}
