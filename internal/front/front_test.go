package front

import (
	"crypto/tls"
	"testing"

	"github.com/pedramrj/dunvex/internal/util"
)

// A line behind a shared port goes on for the links that pin the server's old
// certificate: who asks for no name, or for one the new certificate is not for,
// is shown the old one. The port stays open while that comes and goes.
func TestASharedPortShowsTheOldCertificateToo(t *testing.T) {
	const ip, vpn = "203.0.113.10", "vpn.example.com"
	oldCert, oldKey, err := util.SelfSignedCert(t.TempDir(), ip)
	if err != nil {
		t.Fatal(err)
	}
	cert, key, err := util.SelfSignedCert(t.TempDir(), vpn)
	if err != nil {
		t.Fatal(err)
	}
	var s Server
	l, err := tls.Listen("tcp", "127.0.0.1:0", s.tlsConfig(cert, key))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	shown := func(name string) string {
		t.Helper()
		c, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{ServerName: name, InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.ConnectionState().PeerCertificates[0].Subject.CommonName
	}
	for _, step := range []struct {
		old, key string
		want     map[string]string
	}{
		{"", "", map[string]string{"": vpn, vpn: vpn, "other.example": vpn}},
		{oldCert, oldKey, map[string]string{"": ip, vpn: vpn, "VPN.Example.com": vpn, "other.example": ip}},
		{"", "", map[string]string{"": vpn, vpn: vpn, "other.example": vpn}},
	} {
		s.SetOld(step.old, step.key)
		for name, want := range step.want {
			if got := shown(name); got != want {
				t.Errorf("old one %v, asked for %q: shown the one of %s, want %s", step.old != "", name, got, want)
			}
		}
	}
}
