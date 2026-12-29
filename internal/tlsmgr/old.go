package tlsmgr

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/pedramrj/dunvex/internal/util"
)

// Beside is the self-signed certificate in dir while it stays beside certFile,
// the public one that took its place, for the links that still pin it ("": it
// does not stay). at is when links pinned it the last time (Unix seconds), name
// what links ask for now.
//
// A connection that asks for no name is shown the old one, and one that asks
// for a name on both as well: Xray takes the first that fits. Links made now
// check the new one and pin nothing, so neither may ever happen to them. The
// old one therefore stays only when links ask for a name (nobody can ask for an
// IP address), the new one is for that name and no name is on both. In every
// other case only the new one is shown, and the links that pin the old one work
// again after their app's next update.
func Beside(dir, at, certFile, name string) (cert, key string) {
	cert, key = util.PinnedLately(dir, at)
	if cert == "" || net.ParseIP(name) != nil {
		return "", ""
	}
	old, now := leaf(cert), leaf(certFile)
	if old == nil || now == nil || !covers(now, name) || covers(old, name) {
		return "", ""
	}
	for _, n := range append([]string{old.Subject.CommonName}, old.DNSNames...) {
		if covers(now, n) {
			return "", ""
		}
	}
	for _, n := range now.DNSNames {
		if n != strings.ToLower(n) {
			return "", "" // Xray does not find a name written with capitals, and would show the old one
		}
	}
	return cert, key
}

// KeyToKeep is the key (PEM) that the certificate after certFile is made for:
// that of the self-signed certificate in dir for as long as it is in use, since
// sing-box profiles pin it and some are not fetched again for months. nil when
// certFile never had it: then a new one is made.
func KeyToKeep(dir, certFile, keyFile string) []byte {
	pinned := util.CertKeySHA256(filepath.Join(dir, "self.crt"))
	if pinned == "" || util.CertKeySHA256(certFile) != pinned {
		return nil
	}
	key, _ := os.ReadFile(keyFile)
	return key
}

// covers reports whether c is taken for a connection that asks for name, as
// Xray decides it: by its common name and its names, a wildcard for one label.
func covers(c *x509.Certificate, name string) bool {
	name = strings.ToLower(name)
	if name == "" {
		return false
	}
	wild := "*"
	if i := strings.IndexByte(name, '.'); i >= 0 {
		wild += name[i:]
	}
	for _, n := range append([]string{c.Subject.CommonName}, c.DNSNames...) {
		if n == name || n == wild {
			return true
		}
	}
	return false
}

// leaf reads the first certificate of a PEM file; nil when there is none.
func leaf(path string) *x509.Certificate {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return c
}
