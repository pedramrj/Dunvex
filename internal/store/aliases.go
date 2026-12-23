package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Old subscription links. Users brought over from another panel (3X-UI,
// Marzban, Hiddify) keep the links that panel gave them: each link names the
// user by that panel's own key (3X-UI's subscription id, Hiddify's UUID,
// Marzban's user name), kept here with the source it came from. A link made before
// since (unix milliseconds) opens nobody: the old panel said so of its own, or new
// keys ended it, then renewed is when.

var aliasTables = []string{
	`CREATE TABLE IF NOT EXISTS sub_aliases (
		source TEXT NOT NULL,
		alias TEXT NOT NULL,
		user_id BIGINT NOT NULL,
		since BIGINT NOT NULL DEFAULT 0,
		renewed BIGINT NOT NULL DEFAULT 0,
		PRIMARY KEY (source, alias)
	)`,
	`CREATE INDEX IF NOT EXISTS sub_aliases_user ON sub_aliases(user_id)`,
}

// The sources in sub_aliases of what is not a link. Joined and Lent are followed by
// the source they are about: people who are a user here only because the owner
// said so, and about whom he may say otherwise once its links are closed. ended
// is followed by the user.
const (
	Marks  = "marks"   // what an imported user is known by when their old panel's backup comes again
	Joined = "joined:" // the marks of such people (of no source: its links are closed, or never came in)
	Lent   = "lent:"   // their links that opened nobody before
	ended  = "ended:"  // the same once that source is closed: for new keys to end them, before or after
)

// Imported is one user brought over from another panel: the user, the key its
// old links name it by ("" = it had no link), and its marks.
type Imported struct {
	User    *User
	Alias   string
	Marks   []string
	KeyMark string // the one of them that is of the old link itself ("" = none)
	// Since: links made before this time (unix milliseconds) no longer open
	// the user, as Marzban refused them after "revoke subscription". A link
	// that does not say when it was made is older than any such time.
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
	links, err := s.SourceAliases(source)
	if err != nil {
		return err
	}
	lent, err := s.SourceAliases(Lent + source)
	if err != nil {
		return err
	}
	renewed, err := s.renewed()
	if err != nil {
		return err
	}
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
		// what new keys ended stays ended when its panel's backup comes again
		keep := func(source, alias string, since int64, marks ...string) error {
			at := renewed[u.ID][alias]
			for _, m := range marks {
				at = max(at, renewed[u.ID][m])
			}
			_, err := tx.Exec(`INSERT INTO sub_aliases(source,alias,user_id,since,renewed) VALUES(?,?,?,?,?)
				ON CONFLICT (source, alias) DO UPDATE SET user_id=excluded.user_id, since=excluded.since, renewed=excluded.renewed`,
				source, alias, u.ID, max(since, at), at)
			return err
		}
		if it.Alias != "" {
			// a link is known by its mark, too: that is there when the link is not, because it did not open
			// anybody or was closed. Without a mark of its own (an id typed by hand) by all that they have
			marks := it.Marks
			if it.KeyMark != "" {
				marks = []string{it.KeyMark}
			}
			err := keep(source, it.Alias, it.Since, marks...)
			if err == nil && it.Joined && links[it.Alias] == 0 {
				err = keep(Lent+source, it.Alias, 0, marks...)
			} else if err == nil && !it.Joined && lent[it.Alias] != 0 {
				_, err = tx.Exec(`DELETE FROM sub_aliases WHERE source=? AND alias=?`, Lent+source, it.Alias)
			}
			if err != nil {
				return fmt.Errorf("old link of %s: %w", u.Name, err)
			}
		}
		marks := Marks
		if it.Joined {
			marks = Joined + source
		}
		for _, m := range it.Marks {
			if err := keep(marks, m, 0); err != nil {
				return fmt.Errorf("the old panel's %s: %w", u.Name, err)
			}
		}
	}
	// who has a user of their own is not somebody else's any more
	if _, err := tx.Exec(`DELETE FROM sub_aliases WHERE source LIKE ? AND alias IN (SELECT alias FROM sub_aliases WHERE source=?)`, Joined+"%", Marks); err != nil {
		return err
	}
	if err := setSettings(tx, settings); err != nil {
		return err
	}
	return tx.Commit()
}

// renewed is what new keys ended, and when: user → link or mark → time. The times that an old panel
// gave its links are not in it: they say nothing about the links of another one.
func (s *Store) renewed() (map[int64]map[string]int64, error) {
	rows, err := s.DB.Query(`SELECT user_id, alias, MAX(renewed) FROM sub_aliases WHERE renewed>0 GROUP BY user_id, alias`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]int64{}
	for rows.Next() {
		var id, at int64
		var alias string
		if err := rows.Scan(&id, &alias, &at); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]int64{}
		}
		out[id][alias] = at
	}
	return out, rows.Err()
}

// UserByAlias finds the user an old link of source names, and the time
// before which that user's links were revoked (unix milliseconds, 0 = none).
// Both are read at once: new keys that come in between would open an ended link.
func (s *Store) UserByAlias(source, alias string) (*User, int64, error) {
	var since int64
	u, err := scanUser(and{s.DB.QueryRow(`SELECT `+userCols+`, since FROM sub_aliases JOIN users ON id=user_id WHERE source=? AND alias=?`, source, alias), &since})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	return u, since, err
}

// and is a row with one more column at its end.
type and struct {
	scanner
	last any
}

func (r and) Scan(dest ...any) error { return r.scanner.Scan(append(dest, r.last)...) }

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

// Aliases is all of it: source → key → user.
func (s *Store) Aliases() (map[string]map[string]int64, error) {
	rows, err := s.DB.Query(`SELECT source, alias, user_id FROM sub_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int64{}
	for rows.Next() {
		var source, alias string
		var id int64
		if err := rows.Scan(&source, &alias, &id); err != nil {
			return nil, err
		}
		if out[source] == nil {
			out[source] = map[string]int64{}
		}
		out[source][alias] = id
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

// CloseAliases ends the old links of a source (its users stay). The source closed
// keeps whose they were, so that the next backup finds these people again, but
// not who had one only because the owner said so: that he can take back now. Such
// a link is noted for its user alone, so that new keys end it, whether they come
// before the closing or after it: the same answer does not bring it to life again.
func (s *Store) CloseAliases(source, closed string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO sub_aliases(source,alias,user_id,since,renewed) SELECT ? || user_id, alias, user_id, since, renewed FROM sub_aliases
		WHERE source=? AND alias IN (SELECT alias FROM sub_aliases WHERE source=?)
		ON CONFLICT (source, alias) DO UPDATE SET since=excluded.since, renewed=excluded.renewed`, ended, source, Lent+source); err != nil {
		return err
	}
	const (
		drop = `DELETE FROM sub_aliases WHERE source=? AND alias IN (SELECT alias FROM sub_aliases WHERE source=?)`
		move = `UPDATE sub_aliases SET source=? WHERE source=?`
	)
	for _, q := range [][3]string{
		{drop, source, Lent + source},
		{drop, Lent + source, Lent + source}, // all of it
		{drop, closed, source},               // who had a link last
		{move, closed, source},
		{drop, Joined, Joined + source},
		{move, Joined, Joined + source},
	} {
		if _, err := tx.Exec(q[0], q[1], q[2]); err != nil {
			return err
		}
	}
	return tx.Commit()
}
