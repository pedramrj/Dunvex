package tlsmgr

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"testing"
)

// A certificate asked for with the key of the one before keeps that key, so
// apps that pin it go on; without one, or with a key an authority would not
// take, a new one is made.
func TestCertificateKeepsTheKeyItIsGiven(t *testing.T) {
	old, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	b, _ := x509.MarshalECPrivateKey(old)
	got, err := orderKey(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b}))
	if err != nil || !got.Equal(old) {
		t.Fatalf("the key was not kept: %v", err)
	}
	p521, _ := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	b, _ = x509.MarshalECPrivateKey(p521)
	for _, given := range [][]byte{nil, []byte("not a key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b})} {
		if k, err := orderKey(given); err != nil || k == nil || k.Curve != elliptic.P256() || k.Equal(old) {
			t.Errorf("%.12q: %v %v", given, k, err)
		}
	}
}

// A certificate for one name that fails says why in the words the owner reads.
func TestWhyOneCertificateFailed(t *testing.T) {
	const d = "vpn.example.com"
	for want, err := range map[string]error{
		port80Busy: &IssueError{Msg: "no name passed validation", Failed: map[string]*NameError{d: {Code: "port80", Detail: "port 80 is busy, or use Cloudflare DNS validation"}}},
		"Let's Encrypt could not reach this server on port 80 at the domain's address (check the A record and the firewall): unauthorized: 404": &IssueError{Failed: map[string]*NameError{d: {Code: "unauthorized", Detail: "404"}}},
		"Let's Encrypt's rate limit was reached for this domain; it is tried again later: rateLimited: too many failed authorizations":          &IssueError{Msg: "too many failed authorizations", RateLimited: true},
		"the network is down": errors.New("the network is down"),
		"the order failed":    &IssueError{Msg: "the order failed"},
	} {
		if got := Explain(oneFailed(err, d)); got != want {
			t.Errorf("%q\nwant %q", got, want)
		}
	}
}
