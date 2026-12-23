package store

import (
	"cmp"
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

// GiveKeys puts new credentials into u: everything of theirs that links and configs
// are made of, whatever the protocol. (The Telegram proxy and an open DNS tunnel
// have one link for everybody, with nothing of the user in it.)
func (u *User) GiveKeys() {
	u.UUID, u.Password, u.SubToken = util.UUID(), util.RandomString(20), util.RandomString(22)
	u.WGPrivate, u.WGPublic = util.WireGuardKeys()
	if u.UserKey != "" {
		u.UserKey = util.SSKey(32)
	}
}

// NewKeys gives a user new credentials and ends the links another panel once
// gave them: none of their keys from before lets anybody in. Credentials are saved
// here and nowhere else, so whoever read the user earlier and saves them later
// (UpdateUser) does not bring the old ones back.
func (s *Store) NewKeys(u *User) error {
	n := *u
	n.GiveKeys()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	done, err := tx.Exec(`UPDATE users SET uuid=?, password=?, sub_token=?, wg_private=?, wg_public=?, user_key=? WHERE id=?`,
		n.UUID, n.Password, n.SubToken, n.WGPrivate, n.WGPublic, n.UserKey, n.ID)
	if err != nil {
		return err
	}
	if found, err := done.RowsAffected(); err != nil || found == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	now := time.Now().UnixMilli() // a clock that was ahead may have ended a link later than that
	if _, err := tx.Exec(`UPDATE sub_aliases SET since=GREATEST(since, ?), renewed=GREATEST(renewed, ?) WHERE user_id=?`, now, now, n.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*u = n
	return nil
}
