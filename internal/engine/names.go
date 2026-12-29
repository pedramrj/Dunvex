package engine

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/pedramrj/dunvex/internal/resolver"
	"github.com/pedramrj/dunvex/internal/routing"
)

// The names of the sites users open pass through this server's cores. They are
// looked up by the loopback resolver (internal/resolver) and kept out of the
// logs, which every admin of the panel can read.

// Lookups is who looks names up for the cores (resolver.Names).
type Lookups interface {
	// Port is the loopback port they ask when the owner chose this, none of the
	// taken ones; 0: they ask the system's resolver.
	Port(choice string, taken map[int]bool) int
	State(choice string) resolver.State
}

// NamesState is how this server looks names up with the owner's choice; nil
// when it has no resolver of its own.
func (m *Manager) NamesState() *resolver.State {
	if m.Names == nil {
		return nil
	}
	s := m.Names.State(routing.Load(m.Store).Names)
	return &s
}

// singboxNames is where sing-box looks names up.
func singboxNames(port int) obj {
	if port == 0 {
		return obj{"type": "local", "tag": "local"}
	}
	return obj{"type": "tcp", "tag": "local", "server": "127.0.0.1", "server_port": port}
}

// xrayNames makes Xray look names up through the loopback resolver. Its direct
// way out asks the system unless it is told to use Xray's own lookups, and with
// UseIP also for every name they find no address for; ForceIP leaves it at
// their answer. Then it has to race a site's addresses itself, IPv6 first, as
// the system did.
func xrayNames(port int, cfg obj, outbounds []obj) {
	if port == 0 {
		return
	}
	// +local: straight there, not through the routing, which refuses loopback
	cfg["dns"] = obj{"servers": []string{"tcp+local://127.0.0.1:" + strconv.Itoa(port)}, "queryStrategy": "UseSystem"}
	for _, o := range outbounds {
		if o["tag"] == "direct" {
			o["streamSettings"] = obj{"sockopt": obj{"domainStrategy": "ForceIP", "happyEyeballs": obj{"tryDelayMs": 250, "prioritizeIPv6": true}}}
		}
	}
}

var (
	// a line that says no more than which name was looked up
	lookedUpRe = regexp.MustCompile(`\bdns: (?:lookup succeed for|exchanged|cached|optimistic|refreshed|rejected) `)
	// a line about a user's connection or lookup
	carriesRe = regexp.MustCompile(` (?:dns|connection|router): |\b(?:app/dns|app/dispatcher|transport/internet|proxy/[a-z]+): |\blookup `)
	wordRe    = regexp.MustCompile(`[\p{L}\p{N}_.-]+`)
)

// quiet takes the names of visited sites out of a core's log line; "" when the
// line says nothing else. Errors stay, with the address that failed.
func quiet(line string) string {
	if lookedUpRe.MatchString(line) {
		return ""
	}
	if !carriesRe.MatchString(line) {
		return line
	}
	return wordRe.ReplaceAllStringFunc(line, func(w string) string {
		if siteName(strings.TrimSuffix(w, ".")) {
			return "(hidden)"
		}
		return w
	})
}

// siteName reports whether a word of a log line is a site's name rather than a
// number, an address or a file.
func siteName(w string) bool {
	i := strings.LastIndexByte(w, '.')
	if i <= 0 || i > len(w)-3 {
		return false
	}
	end := strings.ToLower(w[i+1:])
	switch end {
	case "json", "dat", "srs", "db", "pem", "crt", "key", "conf", "log", "sock", "exe", "go", "txt", "toml":
		return false
	}
	return strings.HasPrefix(end, "xn--") || strings.IndexFunc(end, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
}
