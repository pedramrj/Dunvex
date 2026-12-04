package bridge

// Encrypted Client Hello on the CDN carrier. The target abroad dials the CDN
// in front of the relay; with ECH the server name in its ClientHello (the
// relay's CDN domain) travels encrypted to the CDN, and a filter sees only the
// config's public name (Cloudflare's is cloudflare-ech.com). ECH hides that
// one name and nothing else: the address dialled, the port, the timing and
// the volume all still show, and the route can still be blocked.
//
// The config belongs to the CDN, which holds the keys and changes them now and
// then. So the carrier keeps an ECHState across its dials:
//
//   - it dials with the config the panel gave (the owner's, or the CDN's own
//     from DNS, looked up again by the panel), and counts ECH as taken only
//     when the handshake says so (tls.ConnectionState.ECHAccepted), not when
//     the extension was merely sent;
//   - when the CDN refuses it and hands back a newer config (its keys
//     rotated), the carrier checks the CDN's certificate for the public name,
//     dials again at once with the newer one and keeps using it;
//   - when the CDN refuses it with nothing newer (the config expired, or ECH
//     is off for the name), the carrier stays down. It never falls back to
//     sending the name in the clear: the other carriers carry the link.

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
)

// Where the config a dial uses came from.
const (
	ECHFromSet = "set" // the config the owner gave in the panel
	ECHFromDNS = "dns" // the CDN's own, from the DNS of the CDN domain (it rotates)
	ECHFromCDN = "cdn" // the newer one the CDN handed back when it refused the old
)

// What the last handshake made of ECH.
const (
	ECHNew      = "new"      // a config to dial with, not tried yet
	ECHWaiting  = "waiting"  // no config to dial with yet
	ECHAccepted = "accepted" // the CDN took it
	ECHRotated  = "rotated"  // the CDN took only the newer config it handed back: the panel's is out of date
	ECHRejected = "rejected" // the CDN refused it and offered nothing newer: expired, or ECH is off for the name
	ECHFailed   = "failed"   // the config cannot be used, or the handshake failed before ECH was settled
)

// maxECHList caps an ECH config list: a real one is a few hundred bytes.
const maxECHList = 4096

// ECHStatus is how a CDN carrier's ECH is doing, for the panel.
type ECHStatus struct {
	State      string `json:"state"`
	PublicName string `json:"publicName,omitempty"` // the only server name a filter sees in the ClientHello
	Source     string `json:"source,omitempty"`     // where the config in use came from: set, dns or cdn
	Error      string `json:"error,omitempty"`
	At         int64  `json:"at,omitempty"` // when a handshake last settled it (unix seconds)
}

// ECHState is one CDN carrier's ECH across its dials: the config the next dial
// uses and how the last handshake went. It outlives a single dial (and a
// whole failed Bridge dial), so a newer config the CDN handed back is used
// again, and the panel sees the outcome even when no session came up.
type ECHState struct {
	mu       sync.Mutex
	base     string // the panel's config (base64)
	baseFrom string // set or dns
	cur      []byte // what the next dial uses: the panel's, or the CDN's newer one
	curFrom  string
	name     string // cur's public name
	st       ECHStatus
	started  bool
}

// NewECHState starts a carrier's ECH from the panel's config (base64; "" when
// the panel has none yet) and where it came from (ECHFromSet or ECHFromDNS).
func NewECHState(config, from string) *ECHState {
	s := &ECHState{}
	s.SetBase(config, from)
	return s
}

// SetBase takes the panel's config. A different one (the CDN's from DNS,
// looked up again) is what the next dial uses, even over a newer config the
// CDN handed back meanwhile; the same one again changes nothing.
func (s *ECHState) SetBase(config, from string) {
	config = strings.TrimSpace(config)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started && config == s.base && from == s.baseFrom {
		return
	}
	s.started = true
	s.base, s.baseFrom = config, from
	s.cur, s.curFrom, s.name = nil, from, ""
	if config == "" {
		s.st = ECHStatus{State: ECHWaiting, Source: from}
		return
	}
	raw, err := base64.StdEncoding.DecodeString(config)
	if err == nil {
		var name string
		if name, err = echPublicName(raw); err == nil {
			s.cur, s.name = raw, name
			s.st = ECHStatus{State: ECHNew, PublicName: name, Source: from}
			return
		}
	} else {
		err = errors.New("the ECH config is not base64")
	}
	s.st = ECHStatus{State: ECHFailed, Source: from, Error: err.Error(), At: time.Now().Unix()}
}

// Status is the carrier's ECH as the panel shows it.
func (s *ECHState) Status() ECHStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Fail records that the carrier could not be set up for ECH at all.
func (s *ECHState) Fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = ECHStatus{State: ECHFailed, PublicName: s.name, Source: s.curFrom, Error: err.Error(), At: time.Now().Unix()}
}

// echAttempt is the config one dial used.
type echAttempt struct {
	list []byte
	from string
	name string
}

// next is the config the next dial uses (list nil: none to dial with).
func (s *ECHState) next() echAttempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return echAttempt{list: s.cur, from: s.curFrom, name: s.name}
}

// rotate takes the newer config the CDN handed back when it refused att's.
// Go has already checked the CDN's certificate for the public name before it
// returns one, so it comes from whoever holds that name.
func (s *ECHState) rotate(att echAttempt, retry []byte) (echAttempt, error) {
	name, err := echPublicName(retry)
	if err != nil {
		return att, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := echAttempt{list: append([]byte(nil), retry...), from: ECHFromCDN, name: name}
	if string(s.cur) == string(att.list) { // no newer config from the panel meanwhile
		s.cur, s.curFrom, s.name = next.list, next.from, next.name
	}
	return next, nil
}

// errDialFailed marks a dial that never reached the CDN: it says nothing
// about ECH.
type errDialFailed struct{ error }

func (e errDialFailed) Unwrap() error { return e.error }

// settle records what a handshake made of att's ECH.
func (s *ECHState) settle(att echAttempt, err error) {
	if errors.As(err, new(errDialFailed)) {
		return
	}
	st := ECHStatus{PublicName: att.name, Source: att.from, At: time.Now().Unix()}
	var rej *tls.ECHRejectionError
	switch {
	case err == nil && att.from == ECHFromCDN:
		st.State = ECHRotated
	case err == nil:
		st.State = ECHAccepted
	case errors.As(err, &rej) && att.from == ECHFromCDN:
		st.State, st.Error = ECHRejected, "the CDN refused the newer ECH config it had just handed back"
	case errors.As(err, &rej):
		st.State, st.Error = ECHRejected, "the CDN refused ECH and offered no newer config: the config has expired, or ECH is off for this name"
	default:
		st.State, st.Error = ECHFailed, err.Error()
	}
	s.mu.Lock()
	s.st = st
	s.mu.Unlock()
}

// CheckECHConfig checks an ECH config list (base64) the way a dial will use
// it and returns its public name, the server name a filter sees in its place.
// It fails when the list cannot be read or holds no config this build can use.
func CheckECHConfig(config string) (string, error) {
	config = strings.TrimSpace(config)
	if config == "" {
		return "", errors.New("no ECH config given")
	}
	raw, err := base64.StdEncoding.DecodeString(config)
	if err != nil {
		return "", errors.New("the ECH config is not base64")
	}
	return echPublicName(raw)
}

var errHelloSeen = errors.New("bridge: ClientHello seen")

// echPublicName is the name the ClientHello of a dial with list shows: Go's
// own TLS client builds the hello over an in-memory pipe, and a server with
// no ECH keys reads its outer server name. So the answer is the config Go
// really picks (it skips ones it cannot use), and an error is the one a real
// dial would get.
func echPublicName(list []byte) (string, error) {
	if len(list) == 0 {
		return "", errors.New("no ECH config given")
	}
	if len(list) > maxECHList {
		return "", errors.New("the ECH config is too long")
	}
	cc, sc := net.Pipe()
	seen := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer sc.Close()
		srv := tls.Server(sc, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			seen <- h.ServerName
			return nil, errHelloSeen
		}})
		srv.Handshake()
	}()
	cc.SetDeadline(time.Now().Add(5 * time.Second))
	cl := tls.Client(cc, &tls.Config{ServerName: "dunvex.invalid", MinVersion: tls.VersionTLS13, EncryptedClientHelloConfigList: list})
	err := cl.Handshake()
	cc.Close()
	<-done
	select {
	case name := <-seen:
		if name == "" {
			return "", errors.New("the ECH config has no public name")
		}
		return name, nil
	default:
	}
	if err == nil {
		err = errors.New("the ECH config was not used")
	}
	return "", errors.New(strings.TrimPrefix(err.Error(), "tls: "))
}
