package tlsmgr

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RenewBefore is how long before expiry a certificate is renewed.
const RenewBefore = 30 * 24 * time.Hour

// Valid reports whether the certificate in certPath is for domain and stays
// valid for at least d more, and returns its expiry.
func Valid(certPath, domain string, d time.Duration) (bool, time.Time) {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return false, time.Time{}
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false, time.Time{}
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false, time.Time{}
	}
	if c.VerifyHostname(domain) != nil {
		return false, c.NotAfter
	}
	return time.Now().Add(d).Before(c.NotAfter), c.NotAfter
}

// Renew keeps the certificate of domain fresh: it does nothing while the one
// on disk stays valid for RenewBefore, and otherwise obtains a new one
// (Let's Encrypt, port 80). renewed reports whether a new one was written.
// given is the key (PEM) it is made for (see KeyToKeep), nil for a new one.
func Renew(certDir, domain, email string, given []byte) (cert, key string, renewed bool, err error) {
	cert, key = Paths(certDir, domain)
	if ok, _ := Valid(cert, domain, RenewBefore); ok {
		if _, err := os.Stat(key); err == nil {
			return cert, key, false, nil
		}
	}
	cache := filepath.Join(certDir, ".acme")
	if len(given) > 0 {
		// autocert always makes a key of its own; the account stays the one it opened
		if err := resolves(domain); err != nil {
			return "", "", false, err
		}
		is := &Issuer{Email: email, KeyFile: filepath.Join(cache, "acme_account+key"), HTTP01: &HTTP01{}}
		err := is.one(domain, cert, key, given)
		return cert, key, err == nil, err
	}
	// autocert keeps a still-valid certificate in its cache and would hand it
	// back: drop it so a new one is issued (the account key stays)
	for _, name := range []string{domain, domain + "+rsa"} {
		os.Remove(filepath.Join(cache, name))
	}
	cert, key, err = Obtain(certDir, domain, email)
	return cert, key, err == nil, err
}

// Reloader serves a certificate from files and reads them again when they
// change, so a renewed certificate is used without a restart.
type Reloader struct {
	Cert, Key string
	// Paths, when set, says where the files are now (the Domains page may
	// move the certificate); Cert and Key are then ignored.
	Paths func() (cert, key string)
	// Old, when set, says where the certificate is that links pinned until
	// lately ("": none stays beside certFile, see Beside). Who asks for no name,
	// or for one this certificate is not for, is shown that one.
	Old func(certFile string) (cert, key string)

	mu       sync.Mutex
	now, old loaded
}

// GetCertificate is for tls.Config.
func (r *Reloader) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	certPath, keyPath := r.Cert, r.Key
	if r.Paths != nil {
		if c, k := r.Paths(); c != "" && k != "" {
			certPath, keyPath = c, k
		}
	}
	c, err := r.now.read(certPath, keyPath)
	if err != nil || r.Old == nil || covers(c.Leaf, hello.ServerName) {
		return c, err
	}
	if oldCert, oldKey := r.Old(certPath); oldCert != "" {
		if old, err := r.old.read(oldCert, oldKey); err == nil {
			return old, nil
		}
	}
	return c, nil
}

// loaded is a certificate as it was read last.
type loaded struct {
	from string
	mod  time.Time
	have *tls.Certificate
}

// read reads the certificate when its file changed.
func (l *loaded) read(certPath, keyPath string) (*tls.Certificate, error) {
	fi, err := os.Stat(certPath)
	if err != nil {
		if l.have != nil {
			return l.have, nil
		}
		return nil, err
	}
	if l.have == nil || !fi.ModTime().Equal(l.mod) || l.from != certPath {
		c, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			if l.have != nil {
				return l.have, nil // a half-written renewal: keep serving the old one
			}
			return nil, err
		}
		l.have, l.mod, l.from = &c, fi.ModTime(), certPath
	}
	return l.have, nil
}

// one gets domain's certificate for the key given and writes both files.
func (is *Issuer) one(domain, cert, key string, given []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	got, err := is.Issue(ctx, Order{Names: []string{domain}, Key: given})
	if err != nil {
		return oneFailed(err, domain)
	}
	return WriteFiles(cert, key, got.CertPEM, got.KeyPEM)
}

// oneFailed is a failed order for one name as Explain reads it.
func oneFailed(err error, domain string) error {
	var ie *IssueError
	if !errors.As(err, &ie) {
		return err
	}
	f := ie.Failed[domain]
	switch {
	case f != nil && f.Code == "port80":
		return errors.New(port80Busy)
	case f != nil:
		return fmt.Errorf("%s: %s", f.Code, f.Detail)
	case ie.RateLimited:
		return fmt.Errorf("rateLimited: %s", ie.Msg)
	}
	return err
}

// Explain turns an issuance error into a hint for the owner.
func Explain(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "port 80"):
		return s
	case strings.Contains(s, "does not resolve"):
		return s
	case strings.Contains(s, "rateLimited"), strings.Contains(s, "too many certificates"):
		return "Let's Encrypt's rate limit was reached for this domain; it is tried again later: " + s
	case strings.Contains(s, "unauthorized"), strings.Contains(s, "Invalid response"), strings.Contains(s, "Timeout during connect"):
		return "Let's Encrypt could not reach this server on port 80 at the domain's address (check the A record and the firewall): " + s
	}
	return s
}
