package main

// A new version proves itself on this server before it is kept: what worked
// here before the update works again (internal/server and internal/node), and
// this program answers on its own port.

import (
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/pglocal"
	"github.com/pedramrj/dunvex/internal/selfupdate"
)

// local is an address this program listens on, as this server reaches it itself.
func local(addr string) string {
	host, port, _ := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// itself does not look at the certificate: which one a server has, and whether
// it is still good, is no matter of the version it runs.
var itself = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- see above; nothing is sent

// panelAnswers asks the panel's own port, as a browser would: any answer counts.
func panelAnswers(addr string, sealed bool) func() error {
	url := "http://" + local(addr) + "/"
	if sealed {
		url = "https://" + local(addr) + "/"
	}
	c := &http.Client{Timeout: 10 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: itself, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func() error {
		resp, err := c.Get(url)
		if err != nil {
			return err
		}
		return resp.Body.Close()
	}
}

// agentAnswers asks the port of a server's agent. It talks to its panel alone,
// so its certificate is the answer.
func agentAnswers(addr string) func() error {
	return func() error {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", local(addr), itself)
		if err != nil {
			return err
		}
		return c.Close()
	}
}

// setsUp says that this start may take as long as it needs before the service
// is up: it makes the first database, or puts one back.
func setsUp(home string) bool {
	return dbTarget(home) == "" || pglocal.ReadPending(home) != nil || backup.Staged(home)
}

// toStop is how the service puts everything away (nil: there is nothing yet).
var toStop atomic.Pointer[func()]

// heed waits until somebody asks this program to stop while its version is on
// trial: that start does not count against the version.
func heed(asked <-chan os.Signal, leave func(code int)) {
	<-asked
	selfupdate.Stopped()
	if stop := toStop.Load(); stop != nil {
		(*stop)()
	} else {
		leave(0)
	}
}
