package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/guard"
	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/warp"
)

// warpServer is one server's WARP: its own choice or the shared one, and its device.
type warpServer struct {
	ID       int64           `json:"id"` // 0: this server
	Name     string          `json:"name"`
	CC       string          `json:"cc,omitempty"`
	Own      *routing.Choice `json:"own"`             // nil: it follows the shared choice
	Device   *routing.Device `json:"device"`          // its WARP device, as it last told (nil: none yet)
	Error    string          `json:"error,omitempty"` // why it has none
	Reported bool            `json:"reported"`        // it tells its device (nodes from before v1.44.2 do not)
	Online   bool            `json:"online"`
	Names    *resolver.State `json:"names"` // how it looks up the names of the sites users open (nil: it does not tell)
}

type routingView struct {
	Settings     routing.Settings `json:"settings"`
	BlockTorrent bool             `json:"blockTorrent"`
	Warp         *routing.Device  `json:"warp"` // this server's device
	Servers      []warpServer     `json:"servers"`
	Groups       []string         `json:"groups"`
	Geo          bool             `json:"geo"`        // the site and country lists are on the server
	Nodes        int              `json:"nodes"`      // other servers (each registers its own WARP device)
	Filters      []string         `json:"filters"`    // the site lists that can be blocked
	GuardLists   []string         `json:"guardLists"` // the threat lists of the security warning
	Guard        *guard.Status    `json:"guard"`      // their age and size on this server
	Kids         int              `json:"kids"`       // users with the children's tag
}

func (s *Server) warpClient() *warp.Client { return &warp.Client{Base: s.WarpAPI} }

// warpServers are this server and the nodes that serve protocols (a relay
// only forwards), each with its WARP.
func (s *Server) warpServers() []warpServer {
	choices := routing.Choices(s.St)
	own := func(id int64) *routing.Choice {
		if c, ok := choices[id]; ok {
			return &c
		}
		return nil
	}
	here := warpServer{ID: 0, Name: s.mainName(), CC: s.ccOf(0), Own: own(0), Device: routing.DeviceOf(routing.Account(s.St)), Reported: true, Online: true}
	if s.Mgr != nil {
		here.Error, here.Names = s.Mgr.WarpError(), s.Mgr.NamesState()
	}
	out := []warpServer{here}
	nodes, _ := s.St.Nodes()
	for _, n := range nodes {
		if n.IsRelay() {
			continue
		}
		l := s.hub().snapshot(n.ID)
		v := warpServer{ID: n.ID, Name: n.Name, CC: s.ccOf(n.ID), Own: own(n.ID), Online: liveOnline(n, l)}
		if l.Status != nil && l.Status.Warp != nil {
			v.Reported, v.Device, v.Error = true, l.Status.Warp.Device, l.Status.Warp.Error
		}
		if l.Status != nil {
			v.Names = l.Status.Names
		}
		out = append(out, v)
	}
	return out
}

// routingFor is the routing node id is sent: the shared settings, with its
// own WARP choice when it has one.
func (s *Server) routingFor(id int64) string {
	c, own := routing.Choices(s.St)[id]
	if !own {
		return s.St.GetSetting(routing.Key, "")
	}
	b, _ := json.Marshal(routing.Load(s.St).With(c))
	return string(b)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func (s *Server) routingState() routingView {
	v := routingView{Settings: routing.Load(s.St), BlockTorrent: s.St.GetSetting("block_torrent", "true") == "true"}
	for _, g := range routing.Groups {
		v.Groups = append(v.Groups, g.ID)
	}
	v.Warp = routing.DeviceOf(routing.Account(s.St))
	v.Servers = s.warpServers()
	if s.Mgr != nil {
		v.Geo = fileExists(filepath.Join(s.Mgr.Xray.BinDir, "geosite.dat")) && fileExists(filepath.Join(s.Mgr.Xray.BinDir, "geoip.dat"))
	}
	if nodes, err := s.St.Nodes(); err == nil {
		v.Nodes = len(nodes)
	}
	for _, f := range routing.Filters {
		v.Filters = append(v.Filters, f.ID)
	}
	v.GuardLists = routing.GuardLists
	if s.Mgr != nil {
		st := s.Mgr.GuardStatus()
		v.Guard = &st
	}
	if tag := strings.ToLower(strings.TrimSpace(v.Settings.Kids.Tag)); tag != "" {
		if users, err := s.St.Users(); err == nil {
			for _, u := range users {
				for _, t := range u.Tags {
					if strings.EqualFold(t, tag) {
						v.Kids++
						break
					}
				}
			}
		}
	}
	return v
}

// updateGuard downloads the threat lists now.
func (s *Server) updateGuard(w http.ResponseWriter, r *http.Request) {
	s.Mgr.GuardUpdate()
	writeJSON(w, 200, s.routingState())
}

func (s *Server) getRouting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.routingState())
}

func (s *Server) putRouting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Settings     routing.Settings `json:"settings"`
		BlockTorrent *bool            `json:"blockTorrent"`
		// each server's own WARP choice (null: it follows the shared one);
		// left out, the choices stay as they are
		Servers map[int64]*routing.Choice `json:"servers"`
	}
	in.Settings.Names = routing.Load(s.St).Names // whoever does not know this choice leaves it as it is
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := in.Settings.Clean(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	choices := routing.Choices(s.St)
	if in.Servers != nil {
		names := map[int64]string{}
		for _, v := range s.warpServers() {
			names[v.ID] = v.Name
		}
		choices = map[int64]routing.Choice{}
		for id, c := range in.Servers {
			name, ok := names[id]
			if !ok || c == nil {
				continue // a server that is gone, a relay, or one on the shared choice
			}
			if err := c.Clean(); err != nil {
				fail(w, 400, name+": "+err.Error())
				return
			}
			choices[id] = *c
		}
	}
	here := in.Settings
	if c, ok := choices[0]; ok {
		here = here.With(c)
	}
	if here.UsesWarp() && routing.Account(s.St) == nil {
		fail(w, 400, "turn WARP on first: this server has no WARP connection yet")
		return
	}
	if _, err := routing.Save(s.St, in.Settings); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if in.Servers != nil {
		if _, err := routing.SaveChoices(s.St, choices); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	if in.BlockTorrent != nil {
		s.St.SetSetting("block_torrent", strconv.FormatBool(*in.BlockTorrent))
	}
	s.St.Log("settings", "%s changed the routing", adminOf(r).Username)
	s.Mgr.RequestApply()
	s.KickNodes()      // the nodes' WARP choices
	s.Mgr.GuardCheck() // the threat lists, when the warning was just turned on
	writeJSON(w, 200, s.routingState())
}

// registerWarp creates the server's WARP device (once), on MASQUE, and
// installs usque, which carries it. A device from v1.14 (WireGuard) is moved
// to MASQUE.
func (s *Server) registerWarp(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	a := routing.Account(s.St)
	switch {
	case a == nil:
		var err error
		if a, err = s.warpClient().Register(ctx); err != nil {
			fail(w, 502, err.Error())
			return
		}
		s.St.Log("settings", "%s turned WARP on (%s)", adminOf(r).Username, a.AddressV4)
	case !a.Masque():
		if err := s.warpClient().EnrollMasque(ctx, a); err != nil {
			fail(w, 502, err.Error())
			return
		}
		s.St.Log("settings", "%s moved WARP to MASQUE", adminOf(r).Username)
	}
	if err := routing.SaveAccount(s.St, a); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if s.Mgr.InstallUsque != nil && !s.Mgr.Usque.Installed() {
		if err := s.Mgr.InstallUsque(); err != nil {
			fail(w, 502, "WARP is registered, but usque could not be installed: "+err.Error())
			return
		}
	}
	s.Mgr.RequestApply()
	writeJSON(w, 200, s.routingState())
}

// removeWarp stops using WARP on this server and removes its device from
// Cloudflare. Other servers on the shared choice keep theirs.
func (s *Server) removeWarp(w http.ResponseWriter, r *http.Request) {
	set, choices := routing.Load(s.St), routing.Choices(s.St)
	followers := 0 // other servers on the shared choice
	for _, v := range s.warpServers() {
		if _, own := choices[v.ID]; v.ID != 0 && !own {
			followers++
		}
	}
	var err error
	if c, own := choices[0]; own || (set.UsesWarp() && followers > 0) {
		c.Warp = routing.WarpOff // its lists stay for another time
		choices[0] = c
		_, err = routing.SaveChoices(s.St, choices)
	} else if set.UsesWarp() {
		set.Warp = routing.WarpOff
		if set.Domestic == routing.DomesticWarp {
			set.Domestic = routing.DomesticDirect
		}
		_, err = routing.Save(s.St, set)
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if a := routing.Account(s.St); a != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		s.warpClient().Delete(ctx, a) // best effort: the device is forgotten either way
		cancel()
	}
	routing.SaveAccount(s.St, nil)
	s.St.Log("settings", "%s turned WARP off on this server", adminOf(r).Username)
	s.Mgr.RequestApply()
	s.KickNodes()
	writeJSON(w, 200, s.routingState())
}

// warpLicense binds a WARP+ key from the 1.1.1.1 app.
func (s *Server) warpLicense(w http.ResponseWriter, r *http.Request) {
	var in struct{ License string }
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.License) == "" {
		fail(w, 400, "paste the WARP+ key from the 1.1.1.1 app")
		return
	}
	a := routing.Account(s.St)
	if a == nil {
		fail(w, 400, "turn WARP on first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.warpClient().SetLicense(ctx, a, in.License); err != nil {
		fail(w, 502, err.Error())
		return
	}
	routing.SaveAccount(s.St, a)
	s.St.Log("settings", "%s added a WARP+ key (%s)", adminOf(r).Username, a.Type)
	writeJSON(w, 200, s.routingState())
}

// checkWarp fetches Cloudflare's trace page through the WARP outbound and
// reports the address the internet sees.
func (s *Server) checkWarp(w http.ResponseWriter, r *http.Request) {
	if routing.Account(s.St) == nil {
		fail(w, 400, "turn WARP on first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	via, err := warp.Trace(ctx, "127.0.0.1:"+strconv.Itoa(s.Mgr.WarpTestPort))
	if err != nil {
		fail(w, 502, "WARP did not answer: "+err.Error())
		return
	}
	direct, _ := warp.Trace(ctx, "")
	writeJSON(w, 200, map[string]any{"warp": via, "direct": direct})
}
