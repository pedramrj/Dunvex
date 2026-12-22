package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Old subscription links. Users brought over from another panel (3X-UI,
// Marzban, Hiddify) keep the links that panel gave them: each link names the
// user by that panel's own key (3X-UI's subscription id, Hiddify's UUID,
// Marzban's user name), kept here with the source it came from.

var aliasTables = []string{
	`CREATE TABLE IF NOT EXISTS sub_aliases (
		source TEXT NOT NULL,
		alias TEXT NOT NULL,
		user_id BIGINT NOT NULL,
		since BIGINT NOT NULL DEFAULT 0,
		PRIMARY KEY (source, alias)
	)`,
	`CREATE INDEX IF NOT EXISTS sub_aliases_user ON sub_aliases(user_id)`,
}

// The sources in sub_aliases of what is not a link: the marks an imported user
// is known by when their old panel's backup comes again.
const (
	Marks  = "marks"
	Joined = "joined" // of people who are this user only because the owner said so, and may say otherwise
)

// Imported is one user brought over from another panel: the user, the key its
// old links name it by ("" = it had no link), and its marks.
type Imported struct {
	User  *User
	Alias string
	Marks []string
	// Since: links made before this time (unix milliseconds) no longer open
	// the user, as Marzban refused them after "revoke subscription".
	Since int64
	// Existing: the user is already in Dunvex (same name): only the old link
	// is attached to it.
	Existing bool
	// Joined: nothing but the owner's answer says that the two are one person.
	Joined bool
}

// ImportUsers saves users brought over from another panel, with the keys of
// their old links and the settings that go with them (where those links come
// in), in one transaction: all of it or nothing.
func (s *Store) ImportUsers(source string, items []Imported, settings map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var next sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(wg_index) FROM users`).Scan(&next); err != nil {
		return err
	}
	wg := int(next.Int64) + 1
	if !next.Valid || wg < 2 {
		wg = 2
	}
	for _, it := range items {
		u := it.User
		if !it.Existing {
			if u.WGIndex == 0 {
				u.WGIndex = wg
				wg++
			}
			if err := createUser(tx, u); err != nil {
				return err
			}
		}
		keep := func(source, alias string, since int64) error {
			_, err := tx.Exec(`INSERT INTO sub_aliases(source,alias,user_id,since) VALUES(?,?,?,?)
				ON CONFLICT (source, alias) DO UPDATE SET user_id=excluded.user_id, since=excluded.since`, source, alias, u.ID, since)
			return err
		}
		if it.Alias != "" {
			if err := keep(source, it.Alias, it.Since); err != nil {
				return fmt.Errorf("old link of %s: %w", u.Name, err)
			}
		}
		marks := Marks
		if it.Joined {
			marks = Joined
		}
		for _, m := range it.Marks {
			if err := keep(marks, m, 0); err != nil {
				return fmt.Errorf("the old panel's %s: %w", u.Name, err)
			}
		}
	}
	// who has a user of their own is not somebody else's any more
	if _, err := tx.Exec(`DELETE FROM sub_aliases WHERE source=? AND alias IN (SELECT alias FROM sub_aliases WHERE source=?)`, Joined, Marks); err != nil {
		return err
	}
	if err := setSettings(tx, settings); err != nil {
		return err
	}
	return tx.Commit()
}

// UserByAlias finds the user an old link of source names, and the time
// before which that user's links were revoked (unix milliseconds, 0 = none).
func (s *Store) UserByAlias(source, alias string) (*User, int64, error) {
	var id, since int64
	err := s.DB.QueryRow(`SELECT user_id, since FROM sub_aliases WHERE source=? AND alias=?`, source, alias).Scan(&id, &since)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	u, err := s.UserByID(id)
	return u, since, err
}

// AliasUser is the user an old link of source names (0 = none).
func (s *Store) AliasUser(source, alias string) int64 {
	var id int64
	s.DB.QueryRow(`SELECT user_id FROM sub_aliases WHERE source=? AND alias=?`, source, alias).Scan(&id)
	return id
}

// SourceAliases are the old links of a source: key → user.
func (s *Store) SourceAliases(source string) (map[string]int64, error) {
	rows, err := s.DB.Query(`SELECT alias, user_id FROM sub_aliases WHERE source=?`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var alias string
		var id int64
		if err := rows.Scan(&alias, &id); err != nil {
			return nil, err
		}
		out[alias] = id
	}
	return out, rows.Err()
}

// AliasCounts is how many old links each source keeps.
func (s *Store) AliasCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.DB.Query(`SELECT source, COUNT(*) FROM sub_aliases GROUP BY source`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var src string
		var n int
		if rows.Scan(&src, &n) == nil {
			out[src] = n
		}
	}
	return out
}

// AliasesOf are the old links of a user: source → key.
func (s *Store) AliasesOf(userID int64) map[string]string {
	out := map[string]string{}
	rows, err := s.DB.Query(`SELECT source, alias FROM sub_aliases WHERE user_id=?`, userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var src, alias string
		if rows.Scan(&src, &alias) == nil {
			out[src] = alias
		}
	}
	return out
}

// DeleteAliases forgets every old link of a source (its users stay).
func (s *Store) DeleteAliases(source string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`DELETE FROM sub_aliases WHERE source=?`, source)
	return err
}
