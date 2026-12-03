package server

import (
	"net/http"
	"strings"
	"time"
	"unicode"
)

// serverNameSetting holds the name the owner gave this server on the Servers
// page; empty leaves the machine's own host name.
const serverNameSetting = "server_name"

// serverName is the name the owner gave this server, or "" when none was given.
func (s *Server) serverName() string {
	return strings.TrimSpace(s.St.GetSetting(serverNameSetting, ""))
}

// mainName is what to call this server wherever a name must be shown: the
// owner's name for it, else the machine's host name.
func (s *Server) mainName() string {
	if n := s.serverName(); n != "" {
		return n
	}
	if s.Sys != nil {
		if h := s.Sys.Get().Hostname; h != "" {
			return h
		}
	}
	return "Dunvex"
}

// renameServer names this server, as PUT /nodes/{id} names a node. An empty
// name gives the machine's host name back.
func (s *Server) renameServer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) > 32 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		fail(w, 400, "give the server a name of up to 32 characters")
		return
	}
	if err := s.St.SetSetting(serverNameSetting, name); err != nil {
		fail(w, 500, "the name could not be saved: "+err.Error())
		return
	}
	s.srvMu.Lock()
	s.srvAt = time.Time{} // the maps show the new name at once
	s.srvMu.Unlock()
	if name == "" {
		s.St.Log("node", "this server goes by its host name again")
	} else {
		s.St.Log("node", "this server is now called %s", name)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "name": s.serverName()})
}
