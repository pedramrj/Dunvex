package server

// The panel's side of the filtering (internal/routing/filter.go and
// internal/engine/filter.go): what the notice pages are signed with, a preview
// of them for the Filtering page, and the protocols a child or a user on the
// recharge notice is given.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/notice"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/routing"
	"github.com/pedramrj/dunvex/internal/store"
)

// NoticeBrand is what the notice pages are signed with: the panel's name, the
// shop (when it sells something) and the support link.
func (s *Server) NoticeBrand() notice.Brand {
	b := notice.Brand{Title: s.St.GetSetting("sub_title", "Dunvex"), Support: s.St.GetSetting("support_url", "")}
	if plans, err := s.St.Plans(true); err == nil && len(plans) > 0 {
		b.Shop = s.ShopURL(nil)
	}
	return b
}

// noticeBrandJSON is NoticeBrand for a node.
func (s *Server) noticeBrandJSON() string {
	raw, _ := json.Marshal(s.NoticeBrand())
	return string(raw)
}

// noticePreview shows a notice page as users see it (GET /notice/preview?kind=blocked|ended&lang=fa|en&mode=…).
func (s *Server) noticePreview(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != notice.Ended && kind != notice.Warning {
		kind = notice.Blocked
	}
	q := r.URL.Query()
	q.Set("preview", "1")
	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = q.Encode()
	// the page is self-contained: let the panel show it in a frame
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; font-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'self'")
	notice.Handler(kind, s.NoticeBrand).ServeHTTP(w, r2)
}

// restricted reports whether u may use only protocols with rules per user (a
// child, or a user on the recharge notice).
func (s *Server) restricted(u *store.User) bool {
	if u == nil {
		return false
	}
	set := routing.Load(s.St)
	if set.KidsTag() == "" && !set.Ended.On {
		return false
	}
	return engine.Restricted(u, set, time.Now().Unix())
}

// skipFor reports whether preset p is left out of u's configs.
func skipFor(restricted bool, p *protocol.Preset) bool { return restricted && !engine.UserRules(p) }

// onNoticeNow reports whether u, out of time or data, still gets the
// protocols that show the recharge notice.
func (s *Server) onNoticeNow(u *store.User, now int64) bool {
	return !u.CanConnect(now) && engine.OnNotice(u, routing.Load(s.St).Ended, now)
}

// noticeLinks are the subscription of a user on the recharge notice: the
// reason first, then the protocols that show the notice page.
func (s *Server) noticeLinks(r *http.Request, u *store.User, reason string) []string {
	out := []string{dummyLink(reason)}
	skip := s.appSkips(r)
	for _, c := range s.orderedConfigs(r, u) {
		if strings.HasPrefix(c.Link, "tg://") || strings.HasPrefix(c.Link, "slipnet://") || c.File != "" || skip(c.InboundID) {
			continue
		}
		if strings.HasPrefix(c.Via, entryVia) && !entryForHiddify(r, c.Via) {
			continue
		}
		out = append(out, c.Link)
	}
	return out
}

// cutReason is why u's configs are left out ("" when they are not): a user on
// the recharge notice keeps the protocols that show it.
func (s *Server) cutReason(u *store.User, now int64) string {
	reason := blockedReason(u, now)
	if reason != "" && s.onNoticeNow(u, now) {
		return ""
	}
	return reason
}
