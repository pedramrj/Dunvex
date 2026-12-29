package server

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/sysinfo"
	"github.com/pedramrj/dunvex/internal/util"
)

func leafOf(t *testing.T, certFile string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A sing-box profile pins the key of a certificate no authority signed, for the
// sing-box versions that know the field; an older one would refuse the whole
// profile over it and gets the flag it knows.
func TestSingboxProfilePinsWhereTheAppCan(t *testing.T) {
	srv, users := leakServer(t)
	p := protocol.Get("tuic")
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: 4443, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(leafOf(t, srv.Env().CertFile).RawSubjectPublicKeyInfo)
	want := base64.StdEncoding.EncodeToString(sum[:])
	for ua, pins := range map[string]bool{
		"SFA/1.14.0 (Build 1; sing-box 1.14.0)":  true,
		"SFI/1.13.2 (Build 1; sing-box 1.13.2)":  true,
		"SFA/1.12.12 (Build 1; sing-box 1.12.1)": false,
		"sing-box 1.11.0":                        false,
		"curl/8.0":                               false,
	} {
		var cfg struct {
			Outbounds []struct {
				Type string `json:"type"`
				TLS  struct {
					Insecure bool     `json:"insecure"`
					Pin      []string `json:"certificate_public_key_sha256"`
				} `json:"tls"`
			} `json:"outbounds"`
		}
		json.Unmarshal(srv.singboxProfile(reqAs(ua), users["IR"], time.Now().Unix()), &cfg)
		seen := false
		for _, o := range cfg.Outbounds {
			if o.Type != "tuic" {
				continue
			}
			seen = true
			if got := strings.Join(o.TLS.Pin, ","); pins && (got != want || o.TLS.Insecure) || !pins && (got != "" || !o.TLS.Insecure) {
				t.Errorf("%s: pin %q, insecure %v", ua, got, o.TLS.Insecure)
			}
		}
		if !seen {
			t.Errorf("%s: no TUIC in the profile", ua)
		}
	}
}

// When a public certificate takes the place of the self-signed one, the lines
// that pinned the old one go on until their app's next update: a connection
// that does not ask for the new certificate's name still gets the old one, for
// a month, and the new one keeps the old one's key.
func TestTheOldCertificateStaysAMonth(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "203.0.113.10")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.dom.noKick = true
	old := srv.Env()
	if !old.SelfSigned || old.OldCertFile != "" {
		t.Fatalf("at the start: %+v", old)
	}
	srv.notePinned()

	cert, key := newTestCA(t).issue(t, filepath.Join(dir, "issued"), []string{"vpn.dunvex.invalid"}, time.Now().Add(-time.Hour), time.Now().Add(80*24*time.Hour))
	domains.Save(st, domains.List{Domains: []domains.Domain{{Name: "vpn.dunvex.invalid", Role: domains.Direct, Cert: true}}})
	for k, v := range map[string]string{"cert_mode": "acme", "cert_file": cert, "key_file": key} {
		st.SetSetting(k, v)
	}
	srv.notePinned() // nothing is pinned any more: the clock runs
	env := srv.Env()
	if env.SelfSigned || env.CertFile != cert || env.OldCertFile != old.CertFile || env.OldKeyFile != old.KeyFile {
		t.Fatalf("after the change: %+v", env)
	}

	if os.Getenv("DUNVEX_TEST_BIN") != "" {
		p := protocol.Get("trojan-tls")
		in := &store.Inbound{ID: 1, Preset: p.ID, Port: testPort(t), Enabled: true, Params: protocol.Defaults(p, nil, "vpn.dunvex.invalid")}
		env.Listen = "127.0.0.1"
		ib, err := protocol.XrayInbound(p, in, []*store.User{{ID: 1, Name: "ali", Password: "pw", Enabled: true}}, env)
		if err != nil {
			t.Fatal(err)
		}
		openWithCore(t, "xray", map[string]any{"inbounds": []any{ib}, "outbounds": []any{map[string]any{"protocol": "freedom"}}}, in.Port)
		for name, want := range map[string]string{"": old.CertFile, "vpn.dunvex.invalid": cert} {
			if got := shownBy(t, in.Port, name); !got.Equal(leafOf(t, want)) {
				t.Errorf("asked for %q, Xray showed the certificate of %q", name, got.Subject.CommonName)
			}
		}
	}

	st.SetSetting(certPinnedAt, strconv.FormatInt(time.Now().Add(-31*24*time.Hour).Unix(), 10))
	if env := srv.Env(); env.OldCertFile != "" {
		t.Error("the old certificate is still shown after a month")
	}
}

// shownBy is the certificate a TLS port on loopback shows to who asks for name.
func shownBy(t *testing.T, port int, name string) *x509.Certificate {
	t.Helper()
	c, err := tls.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), &tls.Config{ServerName: name, InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.ConnectionState().PeerCertificates[0]
}

// New links check the new certificate and pin nothing, so nobody who asks for
// it may be shown the old one. A connection to an IP address asks for no name,
// and one name can be on both: then the old one goes at once. The panel's own
// port, which carries lines too, shows the same as Xray does.
func TestTheOldCertificateNeverHidesTheNewOne(t *testing.T) {
	const ip, vpn, first = "203.0.113.10", "vpn.dunvex.invalid", "first.dunvex.invalid"
	for what, c := range map[string]struct {
		host, domain string   // what the server is set up with, and the name it gets later
		names        []string // what the public certificate is for
		stays        bool
	}{
		"a certificate for the IP address": {ip, "", []string{ip}, false},
		"the name it was set up with":      {vpn, vpn, []string{vpn}, false},
		"the first name is one of several": {first, vpn, []string{vpn, first}, false},
		"one for every name":               {first, vpn, []string{"*.dunvex.invalid"}, false},
		"set up with its IP address":       {ip, vpn, []string{vpn}, true},
		"set up with another name":         {first, vpn, []string{vpn}, true},
	} {
		t.Run(what, func(t *testing.T) {
			dir := t.TempDir()
			st, err := store.Open(pgtest.DSN(t))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			st.SetSetting("host", c.host)
			srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
			srv.dom.noKick = true
			panel := srv.PanelCert()
			show := func(name string) *x509.Certificate {
				t.Helper()
				got, err := panel.GetCertificate(&tls.ClientHelloInfo{ServerName: name})
				if err != nil {
					t.Fatal(err)
				}
				return got.Leaf
			}
			old := leafOf(t, srv.Env().CertFile)
			srv.notePinned()
			if !show("").Equal(old) {
				t.Fatal("at first the panel shows another certificate than its own")
			}

			list := domains.List{IPCert: c.domain == ""}
			if c.domain != "" {
				list.Domains = []domains.Domain{{Name: c.domain, Role: domains.Direct, Cert: true, Configs: true}}
			}
			domains.Save(st, list)
			cert, key := newTestCA(t).issue(t, filepath.Join(dir, "issued"), c.names, time.Now().Add(-time.Hour), time.Now().Add(6*24*time.Hour))
			for k, v := range map[string]string{"cert_mode": "acme", "cert_file": cert, "key_file": key} {
				st.SetSetting(k, v)
			}
			env := srv.Env()
			if env.SelfSigned || env.CertFile != cert {
				t.Fatalf("the public certificate is not in use: %+v", env)
			}
			if got := env.OldCertFile != ""; got != c.stays {
				t.Errorf("the old certificate stays: %v, want %v", got, c.stays)
			}

			// who asks for which name, and whether the new one is what they check
			asks := map[string]bool{"": !c.stays, "neither.example": !c.stays}
			for _, n := range c.names {
				if asks[strings.Replace(n, "*", "any", 1)] = true; n == ip {
					delete(asks, n) // nobody can ask for an address
				}
			}
			for name, isNew := range asks {
				want := old
				if isNew {
					want = leafOf(t, cert)
				}
				if !show(name).Equal(want) {
					t.Errorf("asked for %q, the panel's port shows the other certificate", name)
				}
			}
			if os.Getenv("DUNVEX_TEST_BIN") == "" {
				return
			}
			p := protocol.Get("trojan-tls")
			in := &store.Inbound{ID: 1, Preset: p.ID, Port: testPort(t), Enabled: true, Params: protocol.Defaults(p, nil, c.domain)}
			env.Listen = "127.0.0.1"
			ib, err := protocol.XrayInbound(p, in, []*store.User{{ID: 1, Name: "ali", Password: "pw", Enabled: true}}, env)
			if err != nil {
				t.Fatal(err)
			}
			openWithCore(t, "xray", map[string]any{"inbounds": []any{ib}, "outbounds": []any{map[string]any{"protocol": "freedom"}}}, in.Port)
			for name, isNew := range asks {
				if got := shownBy(t, in.Port, name); got.Equal(old) == isNew {
					t.Errorf("asked for %q, Xray showed the certificate of %q", name, got.Subject.CommonName)
				}
			}
		})
	}
}

// The new certificate keeps the key that sing-box profiles pin for as long as
// they may still pin it, also where the old certificate itself had to go, and
// also when a certificate for an IP address is renewed every few days.
func TestTheKeyStaysAsLongAsItIsPinned(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting("host", "203.0.113.10")
	srv := &Server{Home: dir, Version: "test", St: st, Sys: sysinfo.NewOfflineSampler()}
	srv.dom.noKick = true
	is := func(what, file string) {
		t.Helper()
		want := []byte(nil)
		if file != "" {
			want, _ = os.ReadFile(file)
		}
		if got := srv.keyToKeep(); !bytes.Equal(got, want) {
			t.Errorf("%s: another key", what)
		}
	}
	is("the first public certificate", srv.Env().KeyFile)
	srv.notePinned()
	domains.Save(st, domains.List{IPCert: true})
	cert, key := newTestCA(t).issue(t, filepath.Join(dir, "issued"), []string{"203.0.113.10"}, time.Now().Add(-time.Hour), time.Now().Add(6*24*time.Hour))
	for k, v := range map[string]string{"cert_mode": "acme", "cert_file": cert, "key_file": key} {
		st.SetSetting(k, v)
	}
	is("its renewal", key)
	st.SetSetting(certPinnedAt, strconv.FormatInt(time.Now().Add(-31*24*time.Hour).Unix(), 10))
	is("a renewal after a month", "")
}

// What a node reports of its certificate's key reaches the sing-box profile;
// a node that is not updated yet leaves the flag.
func TestANodesPinReachesTheProfile(t *testing.T) {
	srv, users := leakServer(t)
	n := &store.Node{Name: "de", Address: "203.0.113.20", Enabled: true, CertSHA256: strings.Repeat("cd", 32)}
	if err := srv.St.CreateNode(n); err != nil {
		t.Fatal(err)
	}
	p := protocol.Get("anytls")
	if err := srv.St.CreateInbound(&store.Inbound{NodeID: n.ID, Preset: p.ID, Port: 5443, Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="} {
		n.CertKeySHA256 = key
		if err := srv.St.UpdateNode(n); err != nil {
			t.Fatal(err)
		}
		var flat bytes.Buffer // the profile without its line breaks
		if err := json.Compact(&flat, srv.singboxProfile(reqAs("SFA/1.14.0 (Build 1; sing-box 1.14.0)"), users["IR"], time.Now().Unix())); err != nil {
			t.Fatal(err)
		}
		got := flat.String()
		if pinned := strings.Contains(got, `"certificate_public_key_sha256":["`+key+`"]`); pinned != (key != "") {
			t.Errorf("the node told %q: pinned %v", key, pinned)
		}
		if insecure := strings.Contains(got, `"insecure":true`); insecure != (key == "") {
			t.Errorf("the node told %q: insecure %v", key, insecure)
		}
	}
}

func TestCertKeySHA256(t *testing.T) {
	cert, _, err := util.SelfSignedCert(t.TempDir(), "x.example")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(leafOf(t, cert).RawSubjectPublicKeyInfo)
	if got := util.CertKeySHA256(cert); got != base64.StdEncoding.EncodeToString(sum[:]) {
		t.Errorf("%q", got)
	}
	if got := util.CertKeySHA256(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Errorf("no file: %q", got)
	}
}
