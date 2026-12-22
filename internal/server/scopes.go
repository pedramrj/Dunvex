package server

// Team roles with a scope, and confirming who you are before a sensitive
// action.
//
// Support and Finance are staff of the owner: they see every user (no quota,
// no wallet), but reach only the routes their work needs. The list is of
// route patterns as registered, so a new route is closed to them until it is
// added here.
//
// A sensitive action (a restore, changing admins, an API key, turning off
// two-step sign-in, moving a wallet, deleting users in bulk) needs the
// password (and the two-step code when it is on) typed again within the last
// ten minutes; signing in counts. API keys never reach these routes, or are
// already refused them.

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/pedramrj/dunvex/internal/store"
)

// scopeCommon is what every scoped role may do: its own account, the
// shell's status, and reading users.
var scopeCommon = []string{
	"POST /logout", "GET /me", "PUT /account",
	"POST /account/2fa/setup", "POST /account/2fa/enable", "POST /account/2fa/disable",
	"GET /account/passkeys", "POST /account/passkeys/begin", "POST /account/passkeys/finish", "DELETE /account/passkeys/{id}",
	"GET /account/sessions", "DELETE /account/sessions/{id}", "POST /account/sessions/others", "POST /account/step-up",
	"GET /account/keys", "POST /account/keys", "DELETE /account/keys/{id}", // a key carries the role's scope
	"GET /status", "GET /diagnostics", "GET /support/unread",
	"GET /users", "GET /users/tags", "GET /users/{id}", "GET /users/{id}/usage",
}

var scopes = map[string]map[string]bool{
	store.RoleSupport: routeSet(scopeCommon,
		"GET /support", "GET /support/threads/{id}", "PUT /support/threads/{id}", "GET /support/photos/{name}",
		"POST /support/threads/{id}/seen", "POST /support/threads/{id}/reply", "POST /support/threads/{id}/typing",
		"GET /users/{id}/configs"), // to send a person their links again
	store.RoleFinance: routeSet(scopeCommon,
		"GET /billing", "GET /billing/plans",
		"GET /billing/orders", "GET /billing/orders/totals", "GET /billing/orders/export", "POST /billing/orders",
		"POST /billing/orders/{id}/approve", "POST /billing/orders/{id}/reject", "POST /billing/orders/{id}/cancel",
		"GET /billing/orders/{id}/receipt",
		"GET /billing/wallets", "GET /billing/wallets/{id}", "POST /billing/wallets/{id}"),
}

func routeSet(common []string, more ...string) map[string]bool {
	m := map[string]bool{}
	for _, p := range append(append([]string{}, common...), more...) {
		m[p] = true
	}
	return m
}

// scopeAllows says whether a scoped role may use a route (its pattern as registered).
func scopeAllows(role, pattern string) bool { return scopes[role][pattern] }

// sensitive routes ask for the password again (see stepUpFresh).
var sensitive = map[string]bool{
	"GET /restore": true, "POST /restore": true, "POST /backups/{name}/restore": true, "POST /backups/pitr/restore": true,
	"POST /admins": true, "PUT /admins/{id}": true, "DELETE /admins/{id}": true,
	"POST /account/keys": true, "POST /account/2fa/disable": true,
	"POST /billing/wallets/{id}": true,
}

// stepUpFor is how long a confirmation lasts.
const stepUpFor = 10 * time.Minute

type stepUps struct {
	mu sync.Mutex
	at map[string]time.Time // session id → when the password was last confirmed
}

func (s *Server) stepUpMark(sid string) {
	if sid == "" {
		return
	}
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	if s.steps.at == nil {
		s.steps.at = map[string]time.Time{}
	}
	now := time.Now()
	for k, t := range s.steps.at { // forget the stale ones
		if now.Sub(t) > stepUpFor {
			delete(s.steps.at, k)
		}
	}
	s.steps.at[sid] = now
}

// stepUpFresh says whether the session confirmed the password lately.
func (s *Server) stepUpFresh(sid string) bool {
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	t, ok := s.steps.at[sid]
	return ok && time.Since(t) <= stepUpFor
}

// needStepUp answers a sensitive request the session has not confirmed.
func needStepUp(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "confirm your password to do this", "code": "step_up"})
}

// stepUp confirms the signed-in admin's password (and two-step code) for
// the sensitive actions of the next minutes: POST /account/step-up {password, code}.
func (s *Server) stepUp(w http.ResponseWriter, r *http.Request) {
	a, sid := adminOf(r), sessionOf(r)
	if sid == "" {
		fail(w, http.StatusForbidden, "only a person signed in to the panel can confirm")
		return
	}
	var in struct{ Password, Code string }
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	ip := clientIP(r)
	if s.tooManyFailures(ip) {
		fail(w, http.StatusTooManyRequests, "too many attempts, try again in a few minutes")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(in.Password)) != nil {
		s.recordFailure(ip)
		s.logFailure(ip, a.Username, "wrong password when confirming")
		time.Sleep(600 * time.Millisecond)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "the password is not right", "code": "step_up_wrong"})
		return
	}
	if a.TOTPSecret != "" {
		if strings.TrimSpace(in.Code) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "enter the 6-digit code from your authenticator app", "need2fa": true, "code": "step_up_wrong"})
			return
		}
		if !s.totpOK(a, a.TOTPSecret, in.Code) {
			s.recordFailure(ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "the code is not right", "need2fa": true, "code": "step_up_wrong"})
			return
		}
	}
	s.stepUpMark(sid)
	writeJSON(w, 200, map[string]any{"ok": true, "until": time.Now().Add(stepUpFor).Unix()})
}
