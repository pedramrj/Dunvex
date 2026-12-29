package server

import (
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
)

// An .ovpn goes to the server by address first, so nobody hears the server's
// name asked for, and keeps the name behind it for the day the server moves.
// While the name is not known to point at the server itself, only the name is
// in the file: something in between may be what makes the line work.
func TestOvpnFileGoesByAddressFirst(t *testing.T) {
	srv, _, _, u := privacyPanel(t)
	srv.St.SetSetting("host", "vpn.example.com")
	p := protocol.Get(protocol.OvpnUDP)
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: 1194, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	for points, want := range map[string]string{
		"here":      "remote 203.0.113.9 1194|remote vpn.example.com 1194",
		"elsewhere": "remote vpn.example.com 1194",
		"":          "remote vpn.example.com 1194",
	} {
		srv.editState(func(st *domState) {
			delete(st.DNS, "vpn.example.com")
			if points != "" {
				st.DNS["vpn.example.com"] = &domains.Check{Name: "vpn.example.com", Points: points, A: []domains.Addr{{IP: "203.0.113.9", Here: points == "here"}}}
			}
		})
		var got []string
		for _, c := range srv.configsFor(u) {
			for _, l := range strings.Split(c.Link, "\n") {
				if strings.HasPrefix(l, "remote ") {
					got = append(got, l)
				}
			}
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("the name points %q: %s, want %s", points, s, want)
		}
	}
}
