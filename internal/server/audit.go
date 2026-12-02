package server

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// The audit trail (docs/AUDIT.md): every change made through the panel or the
// API, and every refused attempt, with who, what, the result and (for users
// and admins) what changed. Passwords, keys, tokens and UUIDs are masked
// before anything is written; uploaded files are never kept.

// auditKeep is how long audit lines are kept.
const auditKeep = 180 * 24 * time.Hour

// secretKey matches the names of values that must never be written down.
var secretKey = regexp.MustCompile(`(?i)pass|secret|token|key|totp|otp|uuid|hash|cookie|credential|auth|private|seed|receipt`)

// redact masks the secret values of a JSON request (nested ones included).
func redact(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if secretKey.MatchString(k) {
				if s, ok := val.(string); ok && s == "" {
					continue // empty: nothing to hide, and "cleared" is worth seeing
				}
				x[k] = "•••"
				continue
			}
			x[k] = redact(val)
		}
	case []any:
		for i := range x {
			x[i] = redact(x[i])
		}
	}
	return v
}

// auditBody reads (and puts back) the request's body, secrets masked.
func auditBody(r *http.Request) string {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/") {
		return "(file upload)"
	}
	if r.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), r.Body))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "(not JSON)"
	}
	b, _ := json.Marshal(redact(v))
	return string(b)
}

// auditWriter keeps the status and the start of an error answer.
type auditWriter struct {
	http.ResponseWriter
	status int
	head   []byte
}

func (w *auditWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *auditWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	if w.status >= 400 && len(w.head) < 300 {
		w.head = append(w.head, b[:min(len(b), 300-len(w.head))]...)
	}
	return w.ResponseWriter.Write(b)
}

func (w *auditWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// auditTarget names what a request acts on, and snapshots users and admins
// so their changes can be listed.
func (s *Server) auditTarget(r *http.Request) (string, func() string) {
	id := r.PathValue("id")
	route := r.Pattern
	n, _ := strconv.ParseInt(id, 10, 64)
	switch {
	case id == "":
		return "", nil
	case strings.Contains(route, "/users/{id}"):
		before, err := s.St.UserByID(n)
		if err != nil {
			return "user " + id, nil
		}
		return fmt.Sprintf("user %d (%s)", n, before.Name), func() string {
			after, err := s.St.UserByID(n)
			if err != nil {
				return "deleted"
			}
			return diffFields(before, after)
		}
	case strings.Contains(route, "/admins/{id}"):
		before, err := s.St.AdminByID(n)
		if err != nil {
			return "admin " + id, nil
		}
		return fmt.Sprintf("admin %d (%s)", n, before.Username), func() string {
			after, err := s.St.AdminByID(n)
			if err != nil {
				return "deleted"
			}
			return diffFields(before, after)
		}
	}
	// the first path word names the kind: /inbounds/{id}, /nodes/{id}…
	kind := strings.Trim(route[strings.IndexByte(route, '/')+1:], "/")
	if i := strings.IndexByte(kind, '/'); i > 0 {
		kind = kind[:i]
	}
	return strings.TrimSuffix(kind, "s") + " " + id, nil
}

// diffFields lists the fields that differ between two versions of a record,
// "field: old → new", secrets only as "changed".
func diffFields(before, after any) string {
	flat := func(v any) map[string]string {
		b, _ := json.Marshal(v)
		var m map[string]any
		json.Unmarshal(b, &m)
		out := map[string]string{}
		for k, val := range m {
			j, _ := json.Marshal(val)
			out[k] = string(j)
		}
		return out
	}
	a, b := flat(before), flat(after)
	var keys []string
	for k := range b {
		if a[k] != b[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		switch k {
		case "usedUp", "usedDown", "lastOnlineAt", "online", "devices", "lifetimeUsed":
			continue // traffic moves on its own
		}
		if secretKey.MatchString(k) {
			out = append(out, k+": changed")
			continue
		}
		out = append(out, k+": "+a[k]+" → "+b[k])
	}
	return strings.Join(out, "; ")
}

var auditPrune sync.Once

// audit writes one line of the audit trail.
func (s *Server) audit(r *http.Request, a *store.Admin, key *store.APIKey, status int, detail, target, changes, reqID string) {
	auditPrune.Do(func() {
		go func() {
			for {
				s.St.PruneAudit(time.Now().Add(-auditKeep).Unix())
				time.Sleep(24 * time.Hour)
			}
		}()
	})
	e := &store.AuditEntry{Method: r.Method, Route: r.Pattern, Target: target, Status: status, Detail: detail,
		Changes: changes, IP: clientAddr(r), RequestID: reqID}
	if e.Route == "" {
		e.Route = r.Method + " " + r.URL.Path
	}
	if a != nil {
		e.Actor, e.ActorID, e.Via = a.Username, a.ID, "session"
	}
	if key != nil {
		e.Via = "key:" + key.Prefix
	}
	switch {
	case status < 400:
		e.Result = "ok"
	case status == 401 || status == 402 || status == 403:
		e.Result = "denied"
	default:
		e.Result = "failed"
	}
	s.St.AddAudit(e)
}

// clientAddr is the address a request came from (the router's view).
func clientAddr(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i > 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}

// getAudit lists the audit trail (owner only), as JSON or CSV.
func (s *Server) getAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return n }
	f := store.AuditFilter{ActorID: num("actor"), Result: q.Get("result"), Query: q.Get("q"), From: num("from"), To: num("to"),
		Before: num("before"), Limit: int(num("limit"))}
	csvOut := q.Get("format") == "csv"
	if csvOut && f.Limit == 0 {
		f.Limit = 5000
	}
	list, err := s.St.Audit(f)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if !csvOut {
		writeJSON(w, 200, map[string]any{"entries": list})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dunvex-audit.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"time (UTC)", "actor", "via", "method", "route", "target", "status", "result", "detail", "changes", "ip", "request"})
	for _, e := range list {
		cw.Write([]string{time.Unix(e.At, 0).UTC().Format("2006-01-02 15:04:05"), csvCell(e.Actor), csvCell(e.Via), e.Method,
			csvCell(e.Route), csvCell(e.Target), strconv.Itoa(e.Status), e.Result, csvCell(e.Detail), csvCell(e.Changes), csvCell(e.IP), e.RequestID})
	}
	cw.Flush()
}

// utf8BOM starts a CSV file so Excel reads it as UTF-8 (Persian text).
const utf8BOM = "\ufeff"

// csvCell keeps a spreadsheet from running a cell as a formula: text that
// came from outside (a buyer's contact, a username, a note) and starts with
// = + - @ or a control character gets a leading apostrophe (OWASP CSV injection).
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// newRequestID is a short id that ties an audit line to its answer.
func newRequestID() string { return util.RandomLower(10) }
