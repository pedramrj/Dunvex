package server

// Reporting a problem with Dunvex itself. The Overview and Users pages carry a
// card that sends the panel's own problems to the people who make Dunvex (the
// project's issues on GitHub), not to whoever runs this server, and "Copy
// diagnostics" fills the report from here. A report is public, so this holds
// what helps find a bug and nothing that could find the server or its users:
// versions, the system, which cores and protocols run and in what state, how
// many servers. Never an address, domain, port, name, token, path, count of
// users or the text of an error (errors carry addresses and ports).

import (
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
)

type diagnostics struct {
	Version   string   `json:"version"`
	Latest    string   `json:"latest,omitempty"` // the newest release, once the panel has looked
	Behind    bool     `json:"behind,omitempty"`
	OS        string   `json:"os,omitempty"`
	Arch      string   `json:"arch,omitempty"`
	Go        string   `json:"go,omitempty"`
	Database  string   `json:"database,omitempty"`
	Cores     []string `json:"cores,omitempty"`     // "xray 25.10.15 (running)"
	Protocols []string `json:"protocols,omitempty"` // "hysteria2 ×2 (1 off)"
	Servers   int      `json:"servers"`             // other servers this panel runs
	Relays    int      `json:"relays"`
	Problems  int      `json:"problems"`
	Full      bool     `json:"full"` // false: only the version (resellers and team roles)
}

func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	v := diagnostics{Version: s.Version}
	// a build from source ("dev") is no release: neither behind nor up to date
	if latest, _, _ := s.latestRelease(false); latest != "" && strings.HasPrefix(s.Version, "v") {
		v.Latest = latest
		v.Behind = compareVersions(s.Version, latest) < 0
	}
	// the rest is the server's own business: its admins only
	if a := adminOf(r); a.Scoped() || !a.Can(store.RoleAdmin) {
		writeJSON(w, 200, v)
		return
	}
	v.Full = true
	v.Arch = runtime.GOOS + "/" + runtime.GOARCH
	v.Go = runtime.Version()
	if s.Sys != nil {
		v.OS = strings.TrimSpace(s.Sys.Get().OS)
	}
	v.Database = s.St.ServerVersion()
	if v.Database != "" {
		v.Database = "PostgreSQL " + v.Database
	}

	ierr, cerr := s.Mgr.Errors()
	v.Problems = len(ierr) + len(cerr)
	for _, c := range s.Mgr.CoreStatuses() {
		if !c.Installed && !c.Running && c.Error == "" {
			continue
		}
		state := "stopped"
		switch {
		case c.Running:
			state = "running"
		case c.Idle:
			state = "not in use"
		case !c.Installed:
			state = "not installed"
		}
		if c.Error != "" || cerr[c.Name] != "" {
			state += ", error"
		}
		line := c.Name
		if c.Version != "" {
			line += " " + c.Version
		}
		v.Cores = append(v.Cores, line+" ("+state+")")
	}

	// each protocol by its catalog id: how many, how many off, how many failing
	type tally struct{ n, off, bad int }
	by := map[string]*tally{}
	inbounds, _ := s.St.Inbounds()
	for _, in := range inbounds {
		t := by[in.Preset]
		if t == nil {
			t = &tally{}
			by[in.Preset] = t
		}
		t.n++
		if !in.Enabled {
			t.off++
		}
		if ierr[in.ID] != "" {
			t.bad++
		}
	}
	for id, t := range by {
		line := id
		if t.n > 1 {
			line += fmt.Sprintf(" ×%d", t.n)
		}
		var notes []string
		if t.off > 0 {
			notes = append(notes, fmt.Sprintf("%d off", t.off))
		}
		if t.bad > 0 {
			notes = append(notes, fmt.Sprintf("%d with an error", t.bad))
		}
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, ", ") + ")"
		}
		v.Protocols = append(v.Protocols, line)
	}
	sort.Strings(v.Protocols)

	nodes, _ := s.St.Nodes()
	for _, n := range nodes {
		if n.IsRelay() {
			v.Relays++
		} else {
			v.Servers++
		}
	}
	writeJSON(w, 200, v)
}
