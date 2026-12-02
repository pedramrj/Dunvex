package store

// Hourly pictures of the network for the scene's replay: who was online,
// where users connected from (as places with counts, never a name or an
// address) and which servers were up. One row an hour, kept for
// KeyReplayDays days (0 keeps none and stops taking them).

import "database/sql"

const KeyReplayDays = "replay_keep_days" // default 30

var snapshotTables = []string{
	`CREATE TABLE IF NOT EXISTS net_snapshots (
		hour BIGINT PRIMARY KEY,
		users BIGINT NOT NULL DEFAULT 0,
		devices BIGINT NOT NULL DEFAULT 0,
		data TEXT NOT NULL
	)`,
}

// SnapshotPoint is one hour in the replay's timeline.
type SnapshotPoint struct {
	Hour    int64 `json:"t"` // unix seconds of the hour's start
	Users   int   `json:"users"`
	Devices int   `json:"devices"`
}

// SaveSnapshot keeps the picture of an hour (a second one for the same hour replaces it).
func (s *Store) SaveSnapshot(hour int64, users, devices int, data string) error {
	_, err := s.DB.Exec(`INSERT INTO net_snapshots (hour, users, devices, data) VALUES (?,?,?,?)
		ON CONFLICT(hour) DO UPDATE SET users=excluded.users, devices=excluded.devices, data=excluded.data`, hour, users, devices, data)
	return err
}

// HasSnapshot reports whether an hour's picture is kept.
func (s *Store) HasSnapshot(hour int64) bool {
	var n int
	err := s.DB.QueryRow(`SELECT 1 FROM net_snapshots WHERE hour=?`, hour).Scan(&n)
	return err == nil
}

// Snapshots lists the kept hours since `since`, oldest first.
func (s *Store) Snapshots(since int64) ([]SnapshotPoint, error) {
	rows, err := s.DB.Query(`SELECT hour, users, devices FROM net_snapshots WHERE hour >= ? ORDER BY hour`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SnapshotPoint{}
	for rows.Next() {
		var p SnapshotPoint
		if err := rows.Scan(&p.Hour, &p.Users, &p.Devices); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Snapshot is one hour's picture ("" when none is kept).
func (s *Store) Snapshot(hour int64) (string, error) {
	var data string
	err := s.DB.QueryRow(`SELECT data FROM net_snapshots WHERE hour=?`, hour).Scan(&data)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return data, err
}

// PruneSnapshots drops the pictures from before `before`.
func (s *Store) PruneSnapshots(before int64) error {
	_, err := s.DB.Exec(`DELETE FROM net_snapshots WHERE hour < ?`, before)
	return err
}
