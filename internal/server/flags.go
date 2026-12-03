package server

import (
	"io/fs"
	"net/http"
	"strings"
)

// subFlagsSetting puts each server's flag in front of its configs' names
// ("🇩🇪 Dunvex · Reality"); "false" leaves the names as they were.
const subFlagsSetting = "sub_flags"

// flagEmoji is a country's flag as client apps draw it: the two regional
// indicator letters of its code ("" for anything but two letters).
func flagEmoji(cc string) string {
	if len(cc) != 2 {
		return ""
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(cc) {
		if r < 'A' || r > 'Z' {
			return ""
		}
		b.WriteRune(0x1F1E6 + r - 'A')
	}
	return b.String()
}

// splitFlag takes a leading flag off a config name: its country code and the
// rest ("", name when it has none).
func splitFlag(name string) (cc, rest string) {
	rs := []rune(name)
	if len(rs) < 2 || rs[0] < 0x1F1E6 || rs[0] > 0x1F1FF || rs[1] < 0x1F1E6 || rs[1] > 0x1F1FF {
		return "", name
	}
	cc = string([]rune{'A' + rs[0] - 0x1F1E6, 'A' + rs[1] - 0x1F1E6})
	return cc, strings.TrimLeft(string(rs[2:]), " ")
}

// ccOf is the country of server id (0: this one) from where its address is,
// as the maps place it; "" when that is not known.
func (s *Server) ccOf(id int64) string {
	for _, m := range s.mapServers() {
		if m.ID == id && m.Place != nil {
			return strings.ToUpper(m.Place.CC)
		}
	}
	return ""
}

// configFlags gives each server's flag and a space, to start the names of the
// configs that leave from it; nil when the owner turned flags off.
func (s *Server) configFlags() map[int64]string {
	if s.St.GetSetting(subFlagsSetting, "true") == "false" {
		return nil
	}
	out := map[int64]string{}
	for _, m := range s.mapServers() {
		if m.Place != nil {
			if f := flagEmoji(m.Place.CC); f != "" {
				out[m.ID] = f + " "
			}
		}
	}
	return out
}

// serveFlag gives the public user page a country's flag (under the
// subscription path, so the panel path stays secret).
func (s *Server) serveFlag(w http.ResponseWriter, name string) {
	cc, ok := strings.CutSuffix(name, ".svg")
	if !ok || len(cc) != 2 || strings.Trim(cc, "abcdefghijklmnopqrstuvwxyz") != "" || s.UI == nil {
		decoy(w)
		return
	}
	b, err := fs.ReadFile(s.UI, "flags/"+cc+".svg")
	if err != nil {
		decoy(w)
		return
	}
	svgHeaders(w)
	w.Write(b)
}

// svgHeaders serve an image that can never run anything, even opened on its own.
func svgHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=2592000")
}
