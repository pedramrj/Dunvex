package node

import (
	"log"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/relay"
	"github.com/pedramrj/dunvex/internal/tlsmgr"
)

// applyNet gives a relay its network watch and emergency configs (nil: none).
func (a *Agent) applyNet(cfg *relay.NetConfig) {
	var em *relay.EmergencyConfig
	if cfg != nil {
		em = cfg.Emergency
	}
	if a.Relay != nil {
		a.Relay.ApplyEmergency(em)
	}
	if a.Net != nil {
		if cfg != nil && a.Relay != nil {
			a.Net.Apply(*cfg)
		} else {
			a.Net.Disable()
		}
	}
	if em != nil {
		a.emergencyCert(em.Domain, em.Email)
	} else {
		a.emergencyCert("", "")
	}
}

// netReport is a relay's network state and emergency configs for the panel
// (nil on a server that is not a relay).
func (a *Agent) netReport() *relay.NetReport {
	if a.Net == nil || !a.Net.Enabled() {
		return nil
	}
	r := a.Net.Report()
	if a.Relay != nil {
		if r.Emergency = a.Relay.EmergencyStat(); r.Emergency != nil {
			j := &a.ecert
			j.mu.Lock()
			r.Emergency.CertError, r.Emergency.CertExpiry = j.err, j.expiry
			j.mu.Unlock()
		}
	}
	return r
}

// emergencyCert is the Let's Encrypt certificate of a relay's emergency
// configs' name, apart from the node's own domain (a relay has none): got
// while the internet is up, renewed a month before it ends, so it is there
// when a shutdown comes.
type emergencyCert struct {
	mu      sync.Mutex
	domain  string
	email   string
	err     string
	expiry  int64
	tried   time.Time
	busy    bool
	running bool
	kick    chan struct{}
}

// emergencyCert sets the name to keep a certificate for ("" = none).
func (a *Agent) emergencyCert(domain, email string) {
	j := &a.ecert
	j.mu.Lock()
	if j.domain != domain {
		j.err, j.expiry, j.tried = "", 0, time.Time{}
	}
	j.domain, j.email = domain, email
	start := domain != "" && !j.running && a.CertDir != ""
	if start {
		j.running, j.kick = true, make(chan struct{}, 1)
	}
	kick := j.kick
	j.mu.Unlock()
	if start {
		go a.runEmergencyCert(kick)
	}
	if kick != nil {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
}

func (a *Agent) runEmergencyCert(kick chan struct{}) {
	for {
		a.renewEmergencyCert()
		select {
		case <-kick:
		case <-time.After(time.Hour):
		}
	}
}

// renewEmergencyCert gets or renews it; a failure is tried again after an
// hour (Let's Encrypt allows a few failed validations an hour).
func (a *Agent) renewEmergencyCert() {
	j := &a.ecert
	j.mu.Lock()
	domain, email := j.domain, j.email
	if domain == "" || j.busy || (j.err != "" && time.Since(j.tried) < retryAfter) {
		j.mu.Unlock()
		return
	}
	certPath, _ := tlsmgr.Paths(a.CertDir, domain)
	if ok, exp := tlsmgr.Valid(certPath, domain, tlsmgr.RenewBefore); ok {
		j.expiry, j.err = exp.Unix(), ""
		j.mu.Unlock()
		return
	}
	j.busy, j.tried = true, time.Now()
	j.mu.Unlock()
	obtain := a.Obtain
	if obtain == nil {
		obtain = tlsmgr.Renew
	}
	_, _, renewed, err := obtain(a.CertDir, domain, email, a.keyFor(domain))
	j.mu.Lock()
	defer j.mu.Unlock()
	j.busy = false
	if j.domain != domain {
		return // the admin changed the name meanwhile
	}
	if err != nil {
		j.err = tlsmgr.Explain(err)
		log.Printf("node: emergency certificate for %s: %v", domain, err)
		return
	}
	j.err = ""
	if _, exp := tlsmgr.Valid(certPath, domain, 0); !exp.IsZero() {
		j.expiry = exp.Unix()
	}
	if renewed {
		a.St.Log("tls", "certificate issued for %s (emergency configs)", domain)
	}
}
