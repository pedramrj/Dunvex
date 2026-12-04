package tlsmgr

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"sync"
	"time"
)

// RealFor gives a server's CA-issued certificate for one of its names, nil
// while there is none (or it expired, is self-signed, or is not for that
// name): a relay's emergency HTTPS config needs a real one. paths says where
// the certificate for a name is kept. Files are read again when they change,
// so a renewal needs no restart.
func RealFor(paths func(name string) (cert, key string)) func(name string) *tls.Certificate {
	type entry struct {
		path string
		mod  time.Time
		cert *tls.Certificate
	}
	var mu sync.Mutex
	cache := map[string]entry{}
	return func(name string) *tls.Certificate {
		if name == "" {
			return nil
		}
		certPath, keyPath := paths(name)
		if certPath == "" || keyPath == "" {
			return nil
		}
		fi, err := os.Stat(certPath)
		if err != nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		e, ok := cache[name]
		if !ok || e.path != certPath || !fi.ModTime().Equal(e.mod) {
			old := e.cert
			e = entry{path: certPath, mod: fi.ModTime()}
			if c, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil && realFor(&c, name) {
				e.cert = &c
			} else if ok && err != nil {
				e.cert = old // a half-written renewal: keep the one before
			}
			cache[name] = e
		}
		if e.cert == nil || time.Now().After(e.cert.Leaf.NotAfter) {
			return nil
		}
		return e.cert
	}
}

// realFor reports whether c is a CA-issued certificate for name, and keeps
// its parsed leaf.
func realFor(c *tls.Certificate, name string) bool {
	if len(c.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil || leaf.VerifyHostname(name) != nil || leaf.Issuer.String() == leaf.Subject.String() {
		return false
	}
	c.Leaf = leaf
	return true
}
