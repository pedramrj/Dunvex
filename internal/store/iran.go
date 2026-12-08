package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Two signals for servers whose users are in the countries the panel serves
// (docs/COUNTRIES.md; docs/IRAN-2026.md for Iran):
//
//   - "seen from [country]": the last result of each config as a relay inside
//     the country tried it (iran_probes), one row per relay, inbound and address;
//   - IP wear: how much traffic each server's address has carried since the
//     address last changed (ip_wear), against the ~50 GB / ~4 days after
//     which Iran was reported to block a Reality address.

var iranTables = []string{
	`CREATE TABLE IF NOT EXISTS iran_probes (
		relay_id BIGINT NOT NULL,
		inbound_id BIGINT NOT NULL,
		addr TEXT NOT NULL,
		sni TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL DEFAULT '',
		via TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		stage TEXT NOT NULL DEFAULT '',
		connect_ms BIGINT NOT NULL DEFAULT 0,
		tls_ms BIGINT NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		checked_at BIGINT NOT NULL,
		since BIGINT NOT NULL,
		last_ok BIGINT NOT NULL DEFAULT 0,
		PRIMARY KEY (relay_id, inbound_id, addr, sni)
	)`,
	`CREATE TABLE IF NOT EXISTS ip_wear (
		server_id BIGINT PRIMARY KEY,
		ip TEXT NOT NULL,
		since BIGINT NOT NULL,
		bytes BIGINT NOT NULL DEFAULT 0,
		partial BIGINT NOT NULL DEFAULT 0,
		alerted BIGINT NOT NULL DEFAULT 0,
		prev_ip TEXT NOT NULL DEFAULT '',
		prev_since BIGINT NOT NULL DEFAULT 0,
		prev_bytes BIGINT NOT NULL DEFAULT 0
	)`,
}

// ---------------------------------------------------------------- seen from a relay's country

// ProbeRow is the latest result of one config as one relay tried it.
type ProbeRow struct {
	RelayID   int64  `json:"relayId"`
	InboundID int64  `json:"inboundId"`
	Addr      string `json:"addr"` // host:port the app dials
	SNI       string `json:"sni,omitempty"`
	Name      string `json:"name"`          // the config as the apps name it
	Via       string `json:"via,omitempty"` // "cdn" for a copy through the CDN or another name
	Status    string `json:"status"`        // ok, reset, timeout, refused, error, skip
	Stage     string `json:"stage,omitempty"`
	ConnectMS int    `json:"connectMs,omitempty"`
	TLSMS     int    `json:"tlsMs,omitempty"`
	Error     string `json:"error,omitempty"`
	CheckedAt int64  `json:"checkedAt"`
	Since     int64  `json:"since"`            // when the config last went from reachable to not, or back
	LastOK    int64  `json:"lastOk,omitempty"` // the last round it got through
}

const probeCols = `relay_id,inbound_id,addr,sni,name,via,status,stage,connect_ms,tls_ms,error,checked_at,since,last_ok`

func (s *Store) probeRows(where string, args ...any) ([]ProbeRow, error) {
	rows, err := s.DB.Query(`SELECT `+probeCols+` FROM iran_probes `+where+` ORDER BY relay_id, inbound_id, addr, sni`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProbeRow{}
	for rows.Next() {
		var r ProbeRow
		if err := rows.Scan(&r.RelayID, &r.InboundID, &r.Addr, &r.SNI, &r.Name, &r.Via, &r.Status, &r.Stage, &r.ConnectMS, &r.TLSMS,
			&r.Error, &r.CheckedAt, &r.Since, &r.LastOK); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Probes are every relay's latest results.
func (s *Store) Probes() ([]ProbeRow, error) { return s.probeRows("") }

// ProbesOf are one relay's latest results.
func (s *Store) ProbesOf(relayID int64) ([]ProbeRow, error) {
	return s.probeRows("WHERE relay_id=?", relayID)
}

// SaveProbes makes a relay's results equal to rows (its last round).
func (s *Store) SaveProbes(relayID int64, rows []ProbeRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM iran_probes WHERE relay_id=?`, relayID); err != nil {
		return err
	}
	seen := map[[3]any]bool{}
	var vals [][]any
	for _, r := range rows {
		k := [3]any{r.InboundID, r.Addr, r.SNI}
		if seen[k] {
			continue
		}
		seen[k] = true
		vals = append(vals, []any{relayID, r.InboundID, r.Addr, r.SNI, r.Name, r.Via, r.Status, r.Stage, r.ConnectMS, r.TLSMS, r.Error, r.CheckedAt, r.Since, r.LastOK})
	}
	if err := upsertRows(tx, `INSERT INTO iran_probes(`+probeCols+`)`, vals, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------------------------------------------------------------- IP wear

// Wear is how much one server's address has carried since it changed.
type Wear struct {
	ServerID  int64  `json:"serverId"` // 0 = this panel's server, else a node
	IP        string `json:"ip"`
	Since     int64  `json:"since"`   // when the address was first seen (or the count was reset)
	Bytes     int64  `json:"bytes"`   // protocol traffic since then, both ways
	Partial   bool   `json:"partial"` // the count began when Dunvex started keeping it, not with the address
	Alerted   bool   `json:"alerted"` // the owner was told it is past the threshold
	PrevIP    string `json:"prevIp,omitempty"`
	PrevSince int64  `json:"prevSince,omitempty"`
	PrevBytes int64  `json:"prevBytes,omitempty"`
}

const wearCols = `server_id,ip,since,bytes,partial,alerted,prev_ip,prev_since,prev_bytes`

func scanWear(r scanner) (*Wear, error) {
	w := &Wear{}
	var partial, alerted int
	err := r.Scan(&w.ServerID, &w.IP, &w.Since, &w.Bytes, &partial, &alerted, &w.PrevIP, &w.PrevSince, &w.PrevBytes)
	w.Partial, w.Alerted = partial == 1, alerted == 1
	return w, err
}

// Wears are every server's counts, by server.
func (s *Store) Wears() (map[int64]*Wear, error) {
	rows, err := s.DB.Query(`SELECT ` + wearCols + ` FROM ip_wear`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*Wear{}
	for rows.Next() {
		w, err := scanWear(rows)
		if err != nil {
			return nil, err
		}
		out[w.ServerID] = w
	}
	return out, rows.Err()
}

// WearOf is one server's count (ErrNotFound before its address was seen).
func (s *Store) WearOf(serverID int64) (*Wear, error) {
	w, err := scanWear(s.DB.QueryRow(`SELECT `+wearCols+` FROM ip_wear WHERE server_id=?`, serverID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// SeeAddress records the address a server has now. A new address starts its
// count at zero; the one before is kept, and returned, so the change can be
// reported. The first address of a server returns nil: its count starts now
// (partial), since nobody knows how long it had been in use.
func (s *Store) SeeAddress(serverID int64, ip string, now time.Time) (*Wear, error) {
	if ip == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := scanWear(s.DB.QueryRow(`SELECT `+wearCols+` FROM ip_wear WHERE server_id=?`, serverID))
	if errors.Is(err, sql.ErrNoRows) {
		_, err := s.DB.Exec(`INSERT INTO ip_wear(server_id,ip,since,bytes,partial) VALUES(?,?,?,0,1) ON CONFLICT (server_id) DO NOTHING`, serverID, ip, now.Unix())
		return nil, err
	}
	if err != nil || old.IP == ip {
		return nil, err
	}
	_, err = s.DB.Exec(`UPDATE ip_wear SET ip=?, since=?, bytes=0, partial=0, alerted=0, prev_ip=?, prev_since=?, prev_bytes=? WHERE server_id=?`,
		ip, now.Unix(), old.IP, old.Since, old.Bytes, serverID)
	if err != nil {
		return nil, err
	}
	return old, nil
}

// ResetWear starts a server's count again (the owner moved it to a fresh
// address that kept its name, or knows the address is new).
func (s *Store) ResetWear(serverID int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.DB.Exec(`UPDATE ip_wear SET since=?, bytes=0, partial=0, alerted=0 WHERE server_id=?`, now.Unix(), serverID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetWearAlerted remembers that the owner was told about a worn address.
func (s *Store) SetWearAlerted(serverID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`UPDATE ip_wear SET alerted=1 WHERE server_id=?`, serverID)
	return err
}

// addWear adds a traffic batch to its server's address (inside the batch's
// transaction, so a batch counts exactly once).
func addWear(tx *sql.Tx, serverID int64, inbounds map[int64]Traffic) error {
	var n int64
	for _, t := range inbounds {
		n += t.Up + t.Down
	}
	if n <= 0 {
		return nil
	}
	_, err := tx.Exec(`UPDATE ip_wear SET bytes=bytes+? WHERE server_id=?`, n, serverID)
	return err
}
