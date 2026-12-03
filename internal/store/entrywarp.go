package store

// The WARP devices of users' apps, for the WARP entry network: WARP in front
// of this server, set up in the app. Each app gets its own device (two apps
// on one device push each other off Cloudflare), from a small pool per user
// that Dunvex registers; Hiddify registers its own on the phone instead.

var entryTables = []string{
	`CREATE TABLE IF NOT EXISTS entry_warp (
		id BIGSERIAL PRIMARY KEY,
		user_id BIGINT NOT NULL,
		transport TEXT NOT NULL,
		slot INTEGER NOT NULL,
		client TEXT NOT NULL DEFAULT '',
		account TEXT NOT NULL,
		created BIGINT NOT NULL,
		used BIGINT NOT NULL DEFAULT 0,
		UNIQUE(user_id, transport, slot)
	)`,
}

// EntryWarp is one WARP device of a user's app.
type EntryWarp struct {
	ID        int64
	UserID    int64
	Transport string // wireguard | masque
	Slot      int
	Client    string // the app it was handed to last
	Account   string // the warp.Account, JSON
	Created   int64  // unix seconds
	Used      int64  // when it was last handed out, unix milliseconds
}

// EntryWarps are a user's WARP devices of one transport, by slot.
func (s *Store) EntryWarps(userID int64, transport string) ([]EntryWarp, error) {
	rows, err := s.DB.Query(`SELECT id, user_id, transport, slot, client, account, created, used FROM entry_warp
		WHERE user_id=? AND transport=? ORDER BY slot`, userID, transport)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EntryWarp
	for rows.Next() {
		var e EntryWarp
		if err := rows.Scan(&e.ID, &e.UserID, &e.Transport, &e.Slot, &e.Client, &e.Account, &e.Created, &e.Used); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddEntryWarp keeps a newly registered device; false when the slot was
// taken meanwhile (another request of the same user registered one).
func (s *Store) AddEntryWarp(e *EntryWarp) (bool, error) {
	res, err := s.DB.Exec(`INSERT INTO entry_warp (user_id, transport, slot, client, account, created, used) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(user_id, transport, slot) DO NOTHING`, e.UserID, e.Transport, e.Slot, e.Client, e.Account, e.Created, e.Used)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// HandEntryWarp notes that a device went to an app.
func (s *Store) HandEntryWarp(id int64, client string, at int64) error {
	_, err := s.DB.Exec(`UPDATE entry_warp SET client=?, used=? WHERE id=?`, client, at, id)
	return err
}

// EntryWarpCount is how many devices the apps have, of each transport.
func (s *Store) EntryWarpCount() (map[string]int, error) {
	rows, err := s.DB.Query(`SELECT transport, COUNT(*) FROM entry_warp GROUP BY transport`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out[t] = n
	}
	return out, rows.Err()
}

// PruneEntryWarps forgets the devices of users that are gone.
func (s *Store) PruneEntryWarps() error {
	_, err := s.DB.Exec(`DELETE FROM entry_warp WHERE user_id NOT IN (SELECT id FROM users)`)
	return err
}
