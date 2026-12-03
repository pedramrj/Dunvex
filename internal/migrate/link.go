package migrate

import (
	"net/url"
	"strings"
)

// MatchPath reads a request path against one route of panel: the key of the
// user it names (as the backup keeps keys) and the format it asks for.
func MatchPath(panel string, rt Route, path string) (key, format string, ok bool) {
	if !strings.HasPrefix(path, rt.Path) {
		return "", "", false
	}
	key, suffix, _ := strings.Cut(strings.TrimPrefix(path, rt.Path), "/")
	if key == "" {
		return "", "", false
	}
	suffix = strings.Trim(suffix, "/")
	switch panel {
	case XUI:
		if suffix != "" {
			return "", "", false
		}
		return key, rt.Format, true
	case Marzban:
		f, ok := marzbanFormat(suffix)
		return key, f, ok
	case Hiddify:
		f, ok := hiddifyFormat(suffix)
		return strings.ToLower(key), f, ok
	}
	return "", "", false
}

// marzbanFormat maps what follows a Marzban token to Dunvex's formats.
func marzbanFormat(s string) (string, bool) {
	switch strings.ToLower(s) {
	case "":
		return FormatAuto, true
	case "info", "usage":
		return FormatInfo, true
	case "sing-box":
		return FormatSingbox, true
	case "clash-meta", "clash":
		return FormatClash, true
	case "v2ray", "outline":
		return FormatLinks, true
	case "v2ray-json":
		return FormatXray, true
	}
	return "", false
}

// hiddifyFormat maps what follows a Hiddify user's UUID to Dunvex's formats.
func hiddifyFormat(s string) (string, bool) {
	s = strings.ToLower(s)
	switch {
	case s == "" || s == "auto" || s == "new" || s == "ua" || s == "wireguard" || s == "openvpn":
		return FormatAuto, true
	case s == "sub" || s == "sub64" || s == "all.txt":
		return FormatLinks, true
	case s == "xray":
		return FormatXray, true
	case strings.HasPrefix(s, "singbox") || s == "full-singbox.json":
		return FormatSingbox, true
	case strings.HasPrefix(s, "clash"):
		return FormatClash, true
	}
	return "", false
}

// Alias turns a key read from a link into the key the backup keeps (and
// Dunvex stores): Marzban's token becomes the user name it was made for,
// with the time it was made (unix ms); ok is false for a link that names
// no one.
func Alias(panel, key, secret string) (alias string, issued int64, ok bool) {
	switch panel {
	case Marzban:
		name, at, ok := MarzbanUser(key, secret)
		return strings.ToLower(name), at, ok
	case Hiddify:
		return strings.ToLower(key), 0, isUUID(key)
	}
	return key, 0, key != ""
}

// Example is what one pasted old link told.
type Example struct {
	Link  string `json:"link"`
	User  string `json:"user,omitempty"`  // the user it opens
	Error string `json:"error,omitempty"` // why it opens no one
}

// ApplyLink reads one of the old panel's subscription links: the user it
// opens, and where links were served — a guessed route takes its address,
// and a path the backup did not know becomes a route of its own.
func (b *Backup) ApplyLink(raw string) Example {
	raw = strings.TrimSpace(raw)
	ex := Example{Link: raw}
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i] // the app's name for the profile
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		ex.Error = "notLink"
		return ex
	}
	keys := map[string]*User{}
	for i := range b.Users {
		if k := b.Users[i].Key; k != "" {
			keys[k] = &b.Users[i]
		}
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	at, revoked := -1, false
	var who *User
	for i, seg := range segs {
		alias, issued, ok := Alias(b.Panel, seg, b.Secret)
		if !ok {
			continue
		}
		if usr := keys[alias]; usr != nil {
			at, who = i, usr
			revoked = issued > 0 && usr.Since > issued
			break
		}
	}
	if who == nil {
		ex.Error = "noUser"
		if b.Panel == Marzban && b.Secret == "" {
			ex.Error = "noSecret"
		}
		return ex
	}
	ex.User = who.Name
	if revoked {
		ex.Error = "revoked"
	}
	prefix := normPath(strings.Join(segs[:at], "/"))
	port := portOf(u)
	merged := false
	for i := range b.Routes {
		rt := &b.Routes[i]
		if rt.Path != prefix {
			continue
		}
		if rt.Guess || (rt.Port == port && rt.Scheme == u.Scheme) {
			rt.Scheme, rt.Port, rt.Guess = u.Scheme, port, false
			rt.Hosts = cleanHosts(append(rt.Hosts, u.Hostname()))
			merged = true
		}
	}
	if !merged {
		b.Routes = append(b.Routes, Route{Scheme: u.Scheme, Hosts: []string{u.Hostname()}, Port: port, Path: prefix})
	}
	// a guess the link did not confirm is dropped when the link found another place
	var keep []Route
	for _, rt := range b.Routes {
		if rt.Guess && rt.Path != prefix && b.Panel == Marzban {
			continue
		}
		keep = append(keep, rt)
	}
	b.Routes = keep
	b.finish()
	return ex
}
