package tlsmgr

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

// certFor writes a certificate with this common name and these names.
func certFor(t *testing.T, cn string, names ...string) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Whoever asks for a name of the new certificate, or can ask for no name, must
// never be shown the old one: in doubt it does not stay.
func TestWhenTheOldCertificateStays(t *testing.T) {
	const vpn = "vpn.example.com"
	day := func(ago int) string {
		return strconv.FormatInt(time.Now().Add(-time.Duration(ago)*24*time.Hour).Unix(), 10)
	}
	for what, c := range map[string]struct {
		host  string // what the old one is for
		names []string
		asked string // what links ask for now
		at    string
		stays bool
	}{
		"set up with the IP address":      {"203.0.113.10", []string{vpn}, vpn, day(1), true},
		"set up with another name":        {"first.example.com", []string{vpn}, vpn, day(29), true},
		"a wildcard covers what is asked": {"203.0.113.10", []string{"*.example.com"}, vpn, day(1), true},
		"asked for in capitals":           {"203.0.113.10", []string{vpn}, "VPN.example.com", day(1), true},
		"links ask for an IP address":     {"203.0.113.10", []string{vpn}, "203.0.113.10", day(1), false},
		"links ask for nothing":           {"203.0.113.10", []string{vpn}, "", day(1), false},
		"the new one is not for the name": {"203.0.113.10", []string{"other.example.com"}, vpn, day(1), false},
		"the same name":                   {vpn, []string{vpn}, vpn, day(1), false},
		"its name is another one on it":   {"first.example.com", []string{vpn, "first.example.com"}, vpn, day(1), false},
		"a wildcard covers the old name":  {"first.example.com", []string{vpn, "*.example.com"}, vpn, day(1), false},
		"a name in capitals on the new":   {"203.0.113.10", []string{vpn, "CDN.example.com"}, vpn, day(1), false},
		"pinned longer than a month ago":  {"203.0.113.10", []string{vpn}, vpn, day(31), false},
		"never pinned":                    {"203.0.113.10", []string{vpn}, vpn, "", false},
	} {
		dir := t.TempDir()
		old, key, err := util.SelfSignedCert(dir, c.host)
		if err != nil {
			t.Fatal(err)
		}
		gotCert, gotKey := Beside(dir, c.at, certFor(t, c.names[0], c.names...), c.asked)
		if stays := gotCert == old && gotKey == key; stays != c.stays || (!stays && gotCert+gotKey != "") {
			t.Errorf("%s: stays %v (%q), want %v", what, stays, gotCert, c.stays)
		}
		if gotCert, _ := Beside(dir, c.at, old, c.asked); gotCert != "" {
			t.Errorf("%s: the old one stays beside itself", what)
		}
	}
}
