package server

// The live scene's replay: once an hour the panel keeps a picture of the
// network (which servers were up, where users connected from and which
// servers they reached), and the scene can step back through them. A picture
// holds places with counts only: no user's name, no address. It is kept for
// store.KeyReplayDays days (30 by default; 0 stops taking pictures).

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/pedramrj/dunvex/internal/geoip"
	"github.com/pedramrj/dunvex/internal/store"
)

// netSnap is one hour's picture of the network.
type netSnap struct {
	T        int64        `json:"t"`
	Users    int          `json:"users"`
	Devices  int          `json:"devices"`
	Relayed  int          `json:"relayed"`
	Unplaced int          `json:"unplaced"`
	Servers  []snapServer `json:"servers"`
	Places   []snapPlace  `json:"places"`
}

type snapServer struct {
	ID     int64 `json:"id"`
	Online bool  `json:"online"`
}

// snapPlace is a place with its devices counted by the way they went.
type snapPlace struct {
	geoip.Place
	Precise bool        `json:"precise"`
	Users   int         `json:"users"`
	Groups  []snapGroup `json:"g"`
}

type snapGroup struct {
	Via   []int64 `json:"via"`
	Relay int64   `json:"relay,omitempty"`
	ASN   uint32  `json:"asn,omitempty"`
	Org   string  `json:"org,omitempty"`
	N     int     `json:"n"`
}

func (s *Server) replayDays() int {
	d, err := strconv.Atoi(s.St.GetSetting(store.KeyReplayDays, "30"))
	if err != nil || d < 0 {
		return 30
	}
	return min(d, 365)
}

// snapshotTick keeps the current hour's picture once (called every minute).
func (s *Server) snapshotTick(now time.Time) {
	days := s.replayDays()
	if days == 0 || s.Mgr == nil {
		return
	}
	hour := now.Truncate(time.Hour).Unix()
	if s.St.HasSnapshot(hour) {
		return
	}
	users, err := s.St.Users()
	if err != nil {
		return
	}
	snap := snapshotOf(s.buildUserMap(users), hour)
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	s.St.SaveSnapshot(hour, snap.Users, snap.Devices, string(b))
	s.St.PruneSnapshots(hour - int64(days)*86400)
}

// snapshotOf turns the live map into a picture without names or addresses.
func snapshotOf(m userMap, hour int64) netSnap {
	out := netSnap{T: hour, Users: m.Users, Devices: m.Devices, Relayed: m.Relayed, Unplaced: m.Unplaced, Servers: []snapServer{}, Places: []snapPlace{}}
	for _, sv := range m.Servers {
		out.Servers = append(out.Servers, snapServer{ID: sv.ID, Online: sv.Online})
	}
	for _, p := range m.Places {
		sp := snapPlace{Place: p.Place, Precise: p.Precise}
		who := map[int64]bool{}
		groups := map[string]*snapGroup{}
		for _, d := range p.Devices {
			who[d.UserID] = true
			via := append([]int64{}, d.Via...)
			sort.Slice(via, func(i, j int) bool { return via[i] < via[j] })
			k, _ := json.Marshal([]any{via, d.Relay, d.ASN})
			g := groups[string(k)]
			if g == nil {
				g = &snapGroup{Via: via, Relay: d.Relay, ASN: d.ASN, Org: d.Org}
				groups[string(k)] = g
			}
			g.N++
		}
		sp.Users = len(who)
		for _, g := range groups {
			sp.Groups = append(sp.Groups, *g)
		}
		sort.Slice(sp.Groups, func(i, j int) bool { return sp.Groups[i].N > sp.Groups[j].N })
		out.Places = append(out.Places, sp)
	}
	return out
}

// replayList is the replay's timeline: every kept hour with its users and devices.
func (s *Server) replayList(w http.ResponseWriter, r *http.Request) {
	days := s.replayDays()
	pts, err := s.St.Snapshots(time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix())
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"days": days, "points": pts})
}

// replayAt is one hour's picture as the live map's shape, so every view draws
// it as it draws the live one: the servers as they are now with that hour's
// lights, and each place's devices as unnamed ones (users counted apart).
func (s *Server) replayAt(w http.ResponseWriter, r *http.Request) {
	t, err := strconv.ParseInt(r.PathValue("t"), 10, 64)
	if err != nil {
		fail(w, 400, "bad hour")
		return
	}
	raw, err := s.St.Snapshot(t)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if raw == "" {
		fail(w, 404, "no picture of that hour")
		return
	}
	var snap netSnap
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, replayMap(snap, s.mapServers()))
}

func replayMap(snap netSnap, servers []mapServer) userMap {
	up := map[int64]bool{}
	for _, sv := range snap.Servers {
		up[sv.ID] = sv.Online
	}
	out := userMap{Places: []mapPlace{}, Devices: snap.Devices, Users: snap.Users, Relayed: snap.Relayed, Unplaced: snap.Unplaced, City: true, Window: 3600}
	for _, sv := range servers {
		on, ok := up[sv.ID]
		if !ok {
			continue // added since: it was not there then
		}
		sv.Online = on
		out.Servers = append(out.Servers, sv)
	}
	if out.Servers == nil {
		out.Servers = []mapServer{}
	}
	for i, p := range snap.Places {
		mp := mapPlace{Place: p.Place, Precise: p.Precise, Devices: []mapDevice{}}
		users := max(1, p.Users)
		k := 0
		for _, g := range p.Groups {
			for range g.N {
				// unnamed: an id per place and user slot, so the place still counts its users
				uid := -int64(i*10000 + k%users + 1)
				mp.Devices = append(mp.Devices, mapDevice{UserID: uid, Via: g.Via, Relay: g.Relay, ASN: g.ASN, Org: g.Org, Last: snap.T})
				k++
			}
		}
		out.Places = append(out.Places, mp)
	}
	return out
}
