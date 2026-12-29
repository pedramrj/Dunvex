package tlsmgr

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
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
