package store

import (
	"strings"
	"time"
)

// The audit trail: who did what in the panel and with what result, refused
// attempts included. Secrets never reach it (the server masks them first).

var auditTables = []string{
	`CREATE TABLE IF NOT EXISTS audit (
		id BIGSERIAL PRIMARY KEY,
		at BIGINT NOT NULL,
		actor TEXT NOT NULL,                -- the admin's name ("" when nobody was signed in)
		actor_id BIGINT NOT NULL DEFAULT 0,
		via TEXT NOT NULL DEFAULT '',       -- session, key:<prefix>
		method TEXT NOT NULL,
		route TEXT NOT NULL,                -- the route's pattern, e.g. PUT /users/{id}
		target TEXT NOT NULL DEFAULT '',    -- what it acted on, e.g. user 12 (ali)
		status INT NOT NULL,
		result TEXT NOT NULL,               -- ok, denied, failed
		detail TEXT NOT NULL DEFAULT '',    -- the request, secrets masked; or why it failed
		changes TEXT NOT NULL DEFAULT '',   -- field: old → new (users and admins)
		ip TEXT NOT NULL DEFAULT '',
		request_id TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS audit_at ON audit(at)`,
	`CREATE INDEX IF NOT EXISTS audit_actor ON audit(actor_id, at)`,
}

// AuditEntry is one line of the audit trail.
type AuditEntry struct {
	ID        int64  `json:"id"`
	At        int64  `json:"at"`
	Actor     string `json:"actor"`
	ActorID   int64  `json:"actorId"`
	Via       string `json:"via"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Target    string `json:"target"`
	Status    int    `json:"status"`
	Result    string `json:"result"`
	Detail    string `json:"detail"`
	Changes   string `json:"changes"`
	IP        string `json:"ip"`
	RequestID string `json:"requestId"`
}

// AddAudit writes one line of the audit trail.
func (s *Store) AddAudit(e *AuditEntry) error {
	if e.At == 0 {
		e.At = time.Now().Unix()
	}
	_, err := s.DB.Exec(`INSERT INTO audit(at,actor,actor_id,via,method,route,target,status,result,detail,changes,ip,request_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, e.At, e.Actor, e.ActorID, e.Via, e.Method, e.Route, e.Target, e.Status, e.Result,
		clipText(e.Detail, 4000), clipText(e.Changes, 4000), e.IP, e.RequestID)
	return err
}

// AuditFilter selects audit lines (newest first).
type AuditFilter struct {
	ActorID int64  // 0 = everyone
	Result  string // "" = all
	Query   string // in the route, target or detail
	From    int64  // Unix seconds, 0 = no bound
	To      int64
	Before  int64 // id cursor: lines older than this one (0 = from the newest)
	Limit   int
}

// Audit lists audit lines.
func (s *Store) Audit(f AuditFilter) ([]AuditEntry, error) {
	q := `SELECT id,at,actor,actor_id,via,method,route,target,status,result,detail,changes,ip,request_id FROM audit WHERE 1=1`
	var args []any
	if f.ActorID != 0 {
		q, args = q+` AND actor_id=?`, append(args, f.ActorID)
	}
	if f.Result != "" {
		q, args = q+` AND result=?`, append(args, f.Result)
	}
	if f.From > 0 {
		q, args = q+` AND at>=?`, append(args, f.From)
	}
	if f.To > 0 {
		q, args = q+` AND at<?`, append(args, f.To)
	}
	if f.Before > 0 {
		q, args = q+` AND id<?`, append(args, f.Before)
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + strings.NewReplacer(`%`, `\%`, `_`, `\_`).Replace(s) + "%"
		q, args = q+` AND (route ILIKE ? OR target ILIKE ? OR detail ILIKE ? OR actor ILIKE ?)`, append(args, like, like, like, like)
	}
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 200
	}
	q, args = q+` ORDER BY id DESC LIMIT ?`, append(args, f.Limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.ActorID, &e.Via, &e.Method, &e.Route, &e.Target, &e.Status, &e.Result,
			&e.Detail, &e.Changes, &e.IP, &e.RequestID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneAudit drops audit lines older than before.
func (s *Store) PruneAudit(before int64) (int64, error) {
	res, err := s.DB.Exec(`DELETE FROM audit WHERE at<?`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
