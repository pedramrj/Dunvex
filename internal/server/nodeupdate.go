package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/node"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/release"
	"github.com/pedramrj/dunvex/internal/selfupdate"
	"github.com/pedramrj/dunvex/internal/store"
)

// ---------------------------------------------------------------- domains

// cleanNodeDomain checks a node's domain ("" = none). A relay runs no
// protocols and has no use for one.
func cleanNodeDomain(d string, relay bool) (string, string) {
	d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
	switch {
	case d == "":
		return "", ""
	case relay:
		return "", "a relay runs no protocols, so it needs no domain"
	case !cdn.IsHostname(d):
		return "", fmt.Sprintf("%q is not a domain name", d)
	}
	return d, ""
}

// moveNodeDomain points the TLS protocols of a node that used its old domain
// (as their server name) at the new one.
func (s *Server) moveNodeDomain(n *store.Node, old string) {
	if n.Domain == "" {
		return
	}
	for _, in := range s.inboundsOn(n.ID) {
		p := protocol.Get(in.Preset)
		if p == nil || p.Security != "tls" {
			continue
		}
		if sni := in.Str("sni"); sni == "" || strings.EqualFold(sni, old) {
			in.Params["sni"] = n.Domain
			s.St.UpdateInbound(in)
		}
	}
	s.KickNodes()
}

// ---------------------------------------------------------------- updates

// nodeUpdate says how a node can be brought to the panel's version.
type nodeUpdate struct {
	Panel string `json:"panel"` // the panel's version
	// panel: the panel sends its own binary (same system); github: the node
	// downloads the panel's release; "": it cannot (see Reason)
	Via    string `json:"via"`
	Newer  bool   `json:"newer"` // the node is newer than the panel
	Reason string `json:"reason,omitempty"`
}

// updateFor is the update a node needs, or nil when it runs the panel's version.
func (s *Server) updateFor(st *node.Status) *nodeUpdate {
	if st.Version == "" || st.Version == s.Version {
		return nil
	}
	u := &nodeUpdate{Panel: s.Version}
	switch {
	case compareVersions(st.Version, s.Version) > 0:
		u.Newer = true
	case st.Arch == "":
		u.Reason = "old" // before v1.18 nodes take no updates from the panel
	case st.Arch == runtime.GOARCH && st.OS == runtime.GOOS:
		u.Via = "panel"
	case strings.HasPrefix(s.Version, "v"):
		u.Via = "github"
	default:
		u.Reason = "dev"
	}
	return u
}

// updateReasons explain why a node cannot be updated from the panel.
var updateReasons = map[string]string{
	"old": "this server runs a version that cannot be updated from the panel yet; update it once on the server itself: dunvex update, then systemctl restart dunvex",
	"dev": node.ErrNoRelease.Error(),
}

// compareVersions compares "v1.17.0"-style versions (-1, 0, 1); anything
// else (a development build) counts as older than a release.
func compareVersions(a, b string) int { return release.Compare(a, b) }

// selfBinary is the panel's own executable and its SHA-256.
func (s *Server) selfBinary() ([]byte, string, error) {
	var b []byte
	var err error
	if s.SelfBinary != nil {
		b, err = s.SelfBinary()
	} else {
		var p string
		if p, err = selfupdate.Exe(); err == nil {
			b, err = os.ReadFile(p)
		}
	}
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}

// signedList is the signed list of the version this panel runs, kept since its
// own update or fetched now. A development build has none.
func (s *Server) signedList() (*release.List, error) {
	if !release.IsRelease(s.Version) {
		return nil, nil
	}
	r, err := coremgr.Tagged(s.Version)
	if err != nil {
		return nil, fmt.Errorf("the signed list of %s could not be fetched: %w", s.Version, plain(err))
	}
	return r.List, nil
}

// binaryFor is the program of the version this panel runs for another system,
// with its SHA-256 and the signed list that vouches for it.
func (s *Server) binaryFor(goos, goarch string) ([]byte, string, *release.List, error) {
	r, err := coremgr.Tagged(s.Version)
	if err != nil {
		return nil, "", nil, err
	}
	b, err := r.Program(goos, goarch)
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), r.List, err
}

type nodeUpdateResult struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	From    string `json:"from"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`

	lost bool      // it had the program, and its answer got lost: it may run the new version
	bad  bool      // the new version was there, or may have been, and did not prove itself
	back *wentBack // and the one before it is back
	kept bool      // nobody tried it there, because it failed on another server
	left bool      // there was no time left for it
	open bool      // it has the new version, and this panel stopped before it was proved
}

// never: the version did not get there. That says nothing about the version.
func (r *nodeUpdateResult) never() bool {
	return r.Error != "" && !r.bad && !r.kept && !r.left && !r.open
}

// oneLasts is the most that one server takes: a slow upload, its cores, and the
// time to prove itself on both sides.
const oneLasts = 90 * time.Minute

// updateOne brings one node to the panel's version; it restarts by itself.
func (s *Server) updateOne(ctx context.Context, n *store.Node) nodeUpdateResult {
	v := s.viewNode(n, nil)
	res := nodeUpdateResult{ID: n.ID, Name: n.Name}
	if v.Status != nil {
		res.From = v.Status.Version
	}
	switch {
	case !v.Online:
		res.Error = n.Name + " is not reachable now"
		return res
	case v.Update == nil:
		res.Error = n.Name + " already runs " + s.Version
		return res
	case v.Update.Newer:
		res.Error = n.Name + " runs a newer version (" + res.From + ") than this panel; update the panel first"
		return res
	case v.Update.Via == "":
		res.Error = updateReasons[v.Update.Reason]
		return res
	}
	c, err := s.hub().client(n)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	send := func(bin []byte, sum string, list *release.List) {
		var err error
		res.Version, err = c.Update(ctx, bin, sum, s.Version, list)
		res.Error, res.lost = "", errors.Is(err, node.ErrLost)
		res.left = errors.Is(err, node.ErrLate) || errors.Is(err, node.ErrNotSent) && ctx.Err() != nil
		for _, broke := range []error{node.ErrNotSent, node.ErrLost} {
			if errors.Is(err, broke) { // the rest of it, with ports that are others each time, tells the reader nothing
				log.Printf("update: %s: %v", n.Name, err)
				err = broke
			}
		}
		if err = selfupdate.Full(err); err != nil {
			res.Error = err.Error()
		}
	}
	if v.Update.Via == "panel" {
		bin, sum, err := s.selfBinary()
		if err != nil {
			res.Error = "cannot read this panel's binary: " + err.Error()
			return res
		}
		// the server looks at the signature itself; one from before the signed
		// releases takes the program without
		list, unsigned := s.signedList()
		if send(bin, sum, list); res.Error != "" && !res.lost && unsigned != nil {
			res.Error += " (" + unsigned.Error() + ")"
		}
	} else if send(nil, "", nil); strings.Contains(res.Error, "could not download Dunvex") { // it cannot reach GitHub: this panel can, or knows a way
		if bin, sum, list, err := s.binaryFor(v.Status.OS, v.Status.Arch); errors.Is(err, coremgr.ErrOutOfReach) {
			log.Printf("update: %s: %s", n.Name, res.Error)
			res.Error = plain(err).Error()
		} else if err != nil {
			res.Error += "; nor could this panel: " + err.Error()
		} else {
			send(bin, sum, list)
		}
	}
	if res.Error == "" || res.lost {
		// it restarts with the new binary; look again once it is back
		go func() {
			for _, d := range []time.Duration{5, 10, 20} {
				time.Sleep(d * time.Second)
				s.KickNodes()
			}
		}()
	}
	return res
}

// updateNodeVersion updates one server (POST /nodes/{id}/update). It answers
// once the server has the program; the events hear how it went.
func (s *Server) updateNodeVersion(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.NodeByID(pathID(r))
	if err != nil {
		fail(w, 404, "server not found")
		return
	}
	if err := selfupdate.Unproved(); err != nil {
		fail(w, 409, err.Error())
		return
	}
	who := adminOf(r).Username
	took := make(chan nodeUpdateResult, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), oneLasts)
		defer cancel()
		res := s.updateAndProve(ctx, ctx, n, func(r nodeUpdateResult) { took <- r })
		s.report(who, false, []nodeUpdateResult{res}, nil)
	}()
	res := <-took
	if res.Error != "" {
		fail(w, 400, res.Error)
		return
	}
	writeJSON(w, 200, res)
}
