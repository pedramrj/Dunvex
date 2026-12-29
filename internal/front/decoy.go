package front

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/tlsmgr"
)

// Decoy is a plain HTTPS site on loopback: this server's real certificate and
// an nginx 404 page on every path. A Reality inbound that "steals" this
// server's own name sends everyone who is not one of its users here, so a
// probe meets a real site with a valid certificate for a name whose DNS points
// at this very server. That passes the check that the name's addresses match
// the server's (nDPI's NDPI_UNRESOLVED_HOSTNAME; net4people #668), which
// borrowing someone else's site fails.
type Decoy struct {
	mu   sync.Mutex
	addr string
	cert string
	key  string
	srv  *http.Server
}

// Apply serves the decoy at addr ("" stops it). It is idempotent.
func (d *Decoy) Apply(addr, certFile, keyFile string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.srv != nil && d.addr == addr && d.cert == certFile && d.key == keyFile {
		return nil
	}
	if d.srv != nil {
		d.srv.Close()
		d.srv, d.addr = nil, ""
	}
	if addr == "" {
		return nil
	}
	if certFile == "" || keyFile == "" {
		return errors.New("no certificate for the decoy site")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("the decoy site could not listen on %s: %v", addr, err)
	}
	rl := &tlsmgr.Reloader{Cert: certFile, Key: keyFile}
	srv := &http.Server{
		Handler:           http.HandlerFunc(nginx404),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0), // probes' broken handshakes are not news
		TLSConfig:         &tls.Config{GetCertificate: rl.GetCertificate, NextProtos: []string{"h2", "http/1.1"}},
	}
	go srv.ServeTLS(ln, "", "")
	d.srv, d.addr, d.cert, d.key = srv, addr, certFile, keyFile
	return nil
}

// Close stops the decoy site.
func (d *Decoy) Close() { d.Apply("", "", "") }

// Addr is where the decoy listens now ("" when it is off).
func (d *Decoy) Addr() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.addr
}

// nginx404 is what any web server without a site for the path answers.
func nginx404(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Server", "nginx")
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusNotFound)
	io.WriteString(w, "<html>\r\n<head><title>404 Not Found</title></head>\r\n<body>\r\n<center><h1>404 Not Found</h1></center>\r\n<hr><center>nginx</center>\r\n</body>\r\n</html>\r\n")
}

// CertCovers reports whether the certificate in certFile is valid for name
// (its names, wildcards included, and its dates).
func CertCovers(certFile, name string) error {
	b, err := os.ReadFile(certFile)
	if err != nil {
		return err
	}
	var c *x509.Certificate
	for c == nil {
		var blk *pem.Block
		if blk, b = pem.Decode(b); blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			c, _ = x509.ParseCertificate(blk.Bytes)
		}
	}
	if c == nil {
		return errors.New("the certificate file holds no certificate")
	}
	if err := c.VerifyHostname(name); err != nil {
		return fmt.Errorf("the certificate is not for %s", name)
	}
	if now := time.Now(); now.After(c.NotAfter) || now.Before(c.NotBefore) {
		return errors.New("the certificate has expired")
	}
	return nil
}
