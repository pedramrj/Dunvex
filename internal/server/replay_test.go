package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

// TestSnapshot: an hour's picture keeps places, counts and routes, never a
// user's name or an address, and replays as a map with the same counts.
func TestSnapshot(t *testing.T) {
	live := userMap{
		Servers: []mapServer{{ID: 0, Name: "Frankfurt", Online: true, ip: "198.51.100.7"}, {ID: 4, Name: "Tehran", Role: "relay", Target: 0, Online: false}},
		Places: []mapPlace{{Place: geoip.Place{CC: "IR", City: "Tehran", Lat: 35.7, Lon: 51.4}, Devices: []mapDevice{
			{User: "shirin", UserID: 7, Via: []int64{0}, ASN: 44244, Org: "Irancell"},
			{User: "shirin", UserID: 7, Via: []int64{0}, ASN: 44244, Org: "Irancell"},
			{User: "kaveh", UserID: 9, Via: []int64{0}, Relay: 4, ASN: 197207},
		}}},
		Devices: 3, Users: 2,
	}
	snap := snapshotOf(live, 1_796_220_000)
	b, _ := json.Marshal(snap)
	for _, secret := range []string{"shirin", "kaveh", "198.51"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("the picture keeps %q: %s", secret, b)
		}
	}
	if len(snap.Places) != 1 || snap.Places[0].Users != 2 || len(snap.Places[0].Groups) != 2 || snap.Places[0].Groups[0].N != 2 {
		t.Fatalf("places: %+v", snap.Places)
	}
	m := replayMap(snap, live.Servers)
	if m.Devices != 3 || m.Users != 2 || len(m.Places[0].Devices) != 3 {
		t.Fatalf("replayed counts: %+v", m)
	}
	users := map[int64]bool{}
	for _, d := range m.Places[0].Devices {
		users[d.UserID] = true
		if d.User != "" {
			t.Errorf("a replayed device has a name: %+v", d)
		}
	}
	if len(users) != 2 {
		t.Errorf("the place should still count 2 users, got %d", len(users))
	}
	if m.Servers[1].Online {
		t.Errorf("the relay was down that hour")
	}
}

func TestSnapshotStore(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.HasSnapshot(3600) {
		t.Fatal("no picture yet")
	}
	if err := st.SaveSnapshot(3600, 2, 3, `{"t":3600}`); err != nil {
		t.Fatal(err)
	}
	st.SaveSnapshot(7200, 5, 8, `{"t":7200}`)
	if !st.HasSnapshot(3600) {
		t.Fatal("the picture was not kept")
	}
	pts, _ := st.Snapshots(0)
	if len(pts) != 2 || pts[1].Users != 5 || pts[1].Devices != 8 {
		t.Fatalf("timeline: %+v", pts)
	}
	if d, _ := st.Snapshot(7200); d != `{"t":7200}` {
		t.Fatalf("picture: %q", d)
	}
	st.PruneSnapshots(7200)
	if pts, _ := st.Snapshots(0); len(pts) != 1 {
		t.Fatalf("pruned: %+v", pts)
	}
}
