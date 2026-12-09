package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// App notifications: messages the panel keeps for the Dunvex app, which asks
// for them at the subscription's address (/sub/<token>/notify; see
// server/notify.go and docs/NOTIFICATIONS.md).
//
// A notice is one message: its title and text in the languages it was written
// in, what tapping it does, how loud it is, when it goes out and until when it
// stays.
// Its targets are the users it goes to, a row each, with when the app got it
// and when the user opened it. A target's id is the app's id for the item.
//
// The app asks with the cursor of its last answer. A target takes a number
// from one sequence when it is made (its id) and again when it is taken back
// (seq), and every write that takes numbers holds one lock until it commits,
// so numbers become visible in order and a cursor never passes a row that is
// still on its way.
//
// An automatic notice (a rule) is one notice for many events: a target per
// user and event, told apart by ref ("the subscription that ends on …").

// Notice priorities.
const (
	NoticeLow    = "low"    // the inbox only
	NoticeNormal = "normal" // a system notification
	NoticeHigh   = "high"   // heads-up
)

// Notice channels.
const (
	NoticeApp  = "app"  // the Dunvex app
	NoticeBoth = "both" // the app and Telegram (the bot sends its half)
)

// noticeLock keeps the writes that number targets in one line (see above).
const noticeLock = 4242077

// noticeSeq takes the next number of the targets' sequence.
const noticeSeq = `nextval(pg_get_serial_sequence('app_notice_targets', 'id')::regclass)`

var noticeTables = []string{
	`CREATE TABLE IF NOT EXISTS app_notices (
		id BIGSERIAL PRIMARY KEY,
		created_at BIGINT NOT NULL,
		by_admin TEXT NOT NULL DEFAULT '',
		owner_id BIGINT NOT NULL DEFAULT 0,
		channel TEXT NOT NULL DEFAULT 'app',
		rule TEXT NOT NULL DEFAULT '',
		rule_key TEXT NOT NULL DEFAULT '',
		audience TEXT NOT NULL DEFAULT '',
		tag TEXT NOT NULL DEFAULT '',
		plan_id BIGINT NOT NULL DEFAULT 0,
		days BIGINT NOT NULL DEFAULT 0,
		user_ids TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '{}',
		body TEXT NOT NULL DEFAULT '{}',
		action TEXT NOT NULL DEFAULT '',
		priority TEXT NOT NULL DEFAULT 'normal',
		start_at BIGINT NOT NULL DEFAULT 0,
		expire_at BIGINT NOT NULL DEFAULT 0,
		started_at BIGINT NOT NULL DEFAULT 0,
		canceled_at BIGINT NOT NULL DEFAULT 0,
		canceled_by TEXT NOT NULL DEFAULT '',
		telegram TEXT NOT NULL DEFAULT '',
		pruned_total BIGINT NOT NULL DEFAULT 0,
		pruned_delivered BIGINT NOT NULL DEFAULT 0,
		pruned_read BIGINT NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS app_notices_rule ON app_notices(rule, rule_key)`,
	`CREATE TABLE IF NOT EXISTS app_notice_targets (
		id BIGSERIAL PRIMARY KEY,
		notice_id BIGINT NOT NULL,
		user_id BIGINT NOT NULL,
		ref TEXT NOT NULL DEFAULT '',
		added_at BIGINT NOT NULL,
		expire_at BIGINT NOT NULL DEFAULT 0,
		seq BIGINT NOT NULL DEFAULT 0,
		delivered_at BIGINT NOT NULL DEFAULT 0,
		read_at BIGINT NOT NULL DEFAULT 0,
		gone_at BIGINT NOT NULL DEFAULT 0
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS app_notice_targets_one ON app_notice_targets(notice_id, user_id, ref)`,
	`CREATE INDEX IF NOT EXISTS app_notice_targets_user ON app_notice_targets(user_id, id)`,
	`CREATE TABLE IF NOT EXISTS app_clients (
		user_id BIGINT PRIMARY KEY,
		first_at BIGINT NOT NULL,
		seen_at BIGINT NOT NULL,
		version TEXT NOT NULL DEFAULT '',
		platform TEXT NOT NULL DEFAULT ''
	)`,
}

// Texts are one text in several languages, by language code ("fa", "en", …).
type Texts map[string]string

// JSON is t as stored: its texts that are not empty, keys in order.
func (t Texts) JSON() string {
	out := make(map[string]string, len(t))
	for l, v := range t {
		if v != "" {
			out[l] = v
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func parseTexts(raw string) Texts {
	t := Texts{}
	json.Unmarshal([]byte(raw), &t)
	return t
}

// Notice is one message for the app.
type Notice struct {
	ID         int64   `json:"id"`
	CreatedAt  int64   `json:"createdAt"`
	By         string  `json:"by"`
	Owner      int64   `json:"owner,omitempty"` // the reseller who sent it (0 = the owner's)
	Channel    string  `json:"channel"`         // NoticeApp or NoticeBoth
	Rule       string  `json:"rule,omitempty"`  // "" = an admin wrote it; else the automatic rule
	RuleKey    string  `json:"ruleKey,omitempty"`
	Audience   string  `json:"audience"` // the broadcast's audience (all, active, ending, ended, selected, tag, plan)
	Tag        string  `json:"tag,omitempty"`
	PlanID     int64   `json:"planId,omitempty"`
	Days       int     `json:"days,omitempty"` // "ending": within this many days
	UserIDs    []int64 `json:"-"`              // "selected": the users, until it starts
	Title      Texts   `json:"title"`
	Body       Texts   `json:"body"`
	Action     string  `json:"action,omitempty"` // what tapping it does: {"type":…} (JSON)
	Priority   string  `json:"priority"`
	StartAt    int64   `json:"startAt"`  // when it goes out (0 = at once)
	ExpireAt   int64   `json:"expireAt"` // when it leaves the inbox (0 = it stays)
	StartedAt  int64   `json:"startedAt"`
	CanceledAt int64   `json:"canceledAt,omitempty"`
	CanceledBy string  `json:"canceledBy,omitempty"`
	Telegram   string  `json:"telegram,omitempty"` // a "both": the Telegram request until it goes, then {"id":…} or {"error":…}
	Total      int     `json:"total"`              // users it went to
	Delivered  int     `json:"delivered"`          // the app got it
	Read       int     `json:"read"`               // the user opened it
}

const noticeCols = `n.id, n.created_at, n.by_admin, n.owner_id, n.channel, n.rule, n.rule_key, n.audience, n.tag, n.plan_id, n.days,
	n.user_ids, n.title, n.body, n.action, n.priority, n.start_at, n.expire_at, n.started_at,
	n.canceled_at, n.canceled_by, n.telegram, n.pruned_total, n.pruned_delivered, n.pruned_read`

func scanNotice(r scanner) (*Notice, error) {
	n := &Notice{}
	var ids, title, body string
	err := r.Scan(&n.ID, &n.CreatedAt, &n.By, &n.Owner, &n.Channel, &n.Rule, &n.RuleKey, &n.Audience, &n.Tag, &n.PlanID, &n.Days,
		&ids, &title, &body, &n.Action, &n.Priority, &n.StartAt, &n.ExpireAt, &n.StartedAt,
		&n.CanceledAt, &n.CanceledBy, &n.Telegram, &n.Total, &n.Delivered, &n.Read)
	if err != nil {
		return nil, err
	}
	if ids != "" {
		json.Unmarshal([]byte(ids), &n.UserIDs)
	}
	n.Title, n.Body = parseTexts(title), parseTexts(body)
	return n, nil
}

func (s *Store) notices(where string, args ...any) ([]*Notice, error) {
	rows, err := s.DB.Query(`SELECT `+noticeCols+` FROM app_notices n `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Notice
	for rows.Next() {
		n, err := scanNotice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// countNotices adds each notice's targets to the counts kept from pruned ones.
func (s *Store) countNotices(ns []*Notice) error {
	if len(ns) == 0 {
		return nil
	}
	by := map[int64]*Notice{}
	ids := make([]int64, 0, len(ns))
	for _, n := range ns {
		by[n.ID] = n
		ids = append(ids, n.ID)
	}
	in, args := idList(ids)
	rows, err := s.DB.Query(`SELECT notice_id, COUNT(*), COUNT(*) FILTER (WHERE delivered_at>0), COUNT(*) FILTER (WHERE read_at>0)
		FROM app_notice_targets WHERE notice_id IN `+in+` GROUP BY notice_id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var total, delivered, read int
		if err := rows.Scan(&id, &total, &delivered, &read); err != nil {
			return err
		}
		if n := by[id]; n != nil {
			n.Total += total
			n.Delivered += delivered
			n.Read += read
		}
	}
	return rows.Err()
}

// idList is "(?,?,…)" for ids, with its arguments.
func idList(ids []int64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")", args
}

// lockNotices begins a transaction that holds the targets' numbering lock.
func (s *Store) lockNotices() (*sql.Tx, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, noticeLock); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func noticeArgs(n *Notice) []any {
	var ids string
	if len(n.UserIDs) > 0 {
		b, _ := json.Marshal(n.UserIDs)
		ids = string(b)
	}
	if n.Priority == "" {
		n.Priority = NoticeNormal
	}
	if n.Channel == "" {
		n.Channel = NoticeApp
	}
	return []any{n.CreatedAt, n.By, n.Owner, n.Channel, n.Rule, n.RuleKey, n.Audience, n.Tag, n.PlanID, n.Days, ids,
		n.Title.JSON(), n.Body.JSON(), n.Action, n.Priority, n.StartAt, n.ExpireAt, n.StartedAt, n.Telegram}
}

const noticeInsert = `INSERT INTO app_notices(created_at, by_admin, owner_id, channel, rule, rule_key, audience, tag, plan_id, days,
	user_ids, title, body, action, priority, start_at, expire_at, started_at, telegram)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

// CreateNotice keeps a new notice. It goes to nobody yet: StartNotice gives
// it to its users.
func (s *Store) CreateNotice(n *Notice) error {
	res, err := s.DB.Exec(noticeInsert, noticeArgs(n)...)
	if err != nil {
		return err
	}
	n.ID, _ = res.LastInsertId()
	return nil
}

// NoticeByID loads a notice with its counts.
func (s *Store) NoticeByID(id int64) (*Notice, error) {
	ns, err := s.notices(`WHERE n.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(ns) == 0 {
		return nil, ErrNotFound
	}
	return ns[0], s.countNotices(ns)
}

// Notices are the notices admins wrote, newest first, with their counts
// (owner: a reseller's own only; 0 = everyone's).
func (s *Store) Notices(owner int64, limit int) ([]*Notice, error) {
	where, args := `WHERE n.rule=''`, []any{}
	if owner != 0 {
		where += ` AND n.owner_id=?`
		args = append(args, owner)
	}
	ns, err := s.notices(where+` ORDER BY n.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	return ns, s.countNotices(ns)
}

// DueNotices are the notices whose time to go out has come.
func (s *Store) DueNotices(now int64) ([]*Notice, error) {
	return s.notices(`WHERE n.started_at=0 AND n.canceled_at=0 AND n.start_at<=? ORDER BY n.id`, now)
}

// StartNotice gives a notice to its users, once: false when it was started
// or canceled meanwhile.
func (s *Store) StartNotice(id int64, users []int64, now int64) (bool, error) {
	tx, err := s.lockNotices()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var expire int64
	err = tx.QueryRow(`UPDATE app_notices SET started_at=?, user_ids='' WHERE id=? AND started_at=0 AND canceled_at=0 RETURNING expire_at`,
		now, id).Scan(&expire)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := addTargets(tx, id, users, "", expire, now); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func addTargets(tx *sql.Tx, notice int64, users []int64, ref string, expire, now int64) error {
	seen := map[int64]bool{}
	rows := make([][]any, 0, len(users))
	for _, u := range users {
		if !seen[u] {
			seen[u] = true
			rows = append(rows, []any{notice, u, ref, now, expire})
		}
	}
	return upsertRows(tx, `INSERT INTO app_notice_targets(notice_id, user_id, ref, added_at, expire_at)`, rows, `ON CONFLICT DO NOTHING`)
}

// SetNoticeTelegram keeps what became of a notice's Telegram half.
func (s *Store) SetNoticeTelegram(id int64, v string) error {
	_, err := s.DB.Exec(`UPDATE app_notices SET telegram=? WHERE id=?`, v, id)
	return err
}

// withdraw takes targets back: the apps that have them remove them.
func withdraw(tx *sql.Tx, now int64, where string, args ...any) error {
	_, err := tx.Exec(`UPDATE app_notice_targets SET gone_at=?, seq=`+noticeSeq+` WHERE gone_at=0 AND `+where,
		append([]any{now}, args...)...)
	return err
}

// CancelNotice takes a notice back: it does not go out, and the apps that
// have it remove it. False when it was canceled already.
func (s *Store) CancelNotice(id int64, by string, now int64) (bool, error) {
	tx, err := s.lockNotices()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE app_notices SET canceled_at=?, canceled_by=? WHERE id=? AND canceled_at=0`, now, by, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if err := withdraw(tx, now, `notice_id=?`, id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// WithdrawNotice takes every target of a notice back (what it said no longer
// holds), keeping the notice and its counts.
func (s *Store) WithdrawNotice(id, now int64) error {
	tx, err := s.lockNotices()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := withdraw(tx, now, `notice_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// WithdrawTargets takes some of a user's targets back.
func (s *Store) WithdrawTargets(user int64, ids []int64, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.lockNotices()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	in, args := idList(ids)
	if err := withdraw(tx, now, `user_id=? AND id IN `+in, append([]any{user}, args...)...); err != nil {
		return err
	}
	return tx.Commit()
}

// RuleNotice is the notice of an automatic rule and key, made when missing.
// A rule with a key per event (an app version, a relay's shutdown) keeps the
// first notice of the key. A rule with a target per user and event (key "")
// starts a new notice when its wording changes.
func (s *Store) RuleNotice(n *Notice) (int64, error) {
	tx, err := s.lockNotices()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var old Notice
	var title, body string
	err = tx.QueryRow(`SELECT id, title, body, action, priority FROM app_notices
		WHERE rule=? AND rule_key=? AND canceled_at=0 ORDER BY id DESC LIMIT 1`, n.Rule, n.RuleKey).Scan(
		&old.ID, &title, &body, &old.Action, &old.Priority)
	switch {
	case err == nil && (n.RuleKey != "" || title == n.Title.JSON() && body == n.Body.JSON() && old.Action == n.Action &&
		old.Priority == n.Priority):
		n.ID = old.ID
		return old.ID, nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}
	if n.StartedAt == 0 {
		n.StartedAt = n.CreatedAt
	}
	res, err := tx.Exec(noticeInsert, noticeArgs(n)...)
	if err != nil {
		return 0, err
	}
	n.ID, _ = res.LastInsertId()
	return n.ID, tx.Commit()
}

// AddRuleTarget gives a rule's notice to a user for one event (ref), unless
// the rule gave them that event already (under any wording). It says whether
// it did.
func (s *Store) AddRuleTarget(notice int64, rule string, user int64, ref string, expire, now int64) (bool, error) {
	tx, err := s.lockNotices()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO app_notice_targets(notice_id, user_id, ref, added_at, expire_at)
		SELECT ?::bigint, ?::bigint, ?::text, ?::bigint, ?::bigint WHERE NOT EXISTS (SELECT 1 FROM app_notice_targets t
		JOIN app_notices n ON n.id=t.notice_id WHERE n.rule=? AND t.user_id=? AND t.ref=?) ON CONFLICT DO NOTHING`,
		notice, user, ref, now, expire, rule, user, ref)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}

// AddNoticeTargets gives a notice to more users (those who have it already
// are left alone).
func (s *Store) AddNoticeTargets(notice int64, users []int64, expire, now int64) error {
	tx, err := s.lockNotices()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := addTargets(tx, notice, users, "", expire, now); err != nil {
		return err
	}
	return tx.Commit()
}

// RuleTarget is a target an automatic rule made, still in the user's inbox.
type RuleTarget struct {
	ID       int64
	NoticeID int64
	Rule     string
	RuleKey  string
	Ref      string
}

// LiveRuleTargets are a user's targets from automatic rules that were not
// taken back.
func (s *Store) LiveRuleTargets(user int64) ([]RuleTarget, error) {
	rows, err := s.DB.Query(`SELECT t.id, t.notice_id, n.rule, n.rule_key, t.ref FROM app_notice_targets t
		JOIN app_notices n ON n.id=t.notice_id WHERE t.user_id=? AND t.gone_at=0 AND n.rule<>'' AND n.canceled_at=0 ORDER BY t.id`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RuleTarget
	for rows.Next() {
		var t RuleTarget
		if err := rows.Scan(&t.ID, &t.NoticeID, &t.Rule, &t.RuleKey, &t.Ref); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RuleNotices are the notices of an automatic rule, newest first.
func (s *Store) RuleNotices(rule string, limit int) ([]*Notice, error) {
	ns, err := s.notices(`WHERE n.rule=? ORDER BY n.id DESC LIMIT ?`, rule, limit)
	if err != nil {
		return nil, err
	}
	return ns, s.countNotices(ns)
}

// NoticeStat counts what one automatic rule sent.
type NoticeStat struct {
	Total     int `json:"total"`
	Delivered int `json:"delivered"`
	Read      int `json:"read"`
}

// RuleStats counts what each automatic rule sent.
func (s *Store) RuleStats() (map[string]NoticeStat, error) {
	out := map[string]NoticeStat{}
	rows, err := s.DB.Query(`SELECT n.rule, SUM(n.pruned_total)::bigint, SUM(n.pruned_delivered)::bigint, SUM(n.pruned_read)::bigint FROM app_notices n
		WHERE n.rule<>'' GROUP BY n.rule`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r string
		var st NoticeStat
		if err := rows.Scan(&r, &st.Total, &st.Delivered, &st.Read); err != nil {
			rows.Close()
			return nil, err
		}
		out[r] = st
	}
	rows.Close()
	rows, err = s.DB.Query(`SELECT n.rule, COUNT(*), COUNT(*) FILTER (WHERE t.delivered_at>0), COUNT(*) FILTER (WHERE t.read_at>0)
		FROM app_notice_targets t JOIN app_notices n ON n.id=t.notice_id WHERE n.rule<>'' GROUP BY n.rule`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		var st NoticeStat
		if err := rows.Scan(&r, &st.Total, &st.Delivered, &st.Read); err != nil {
			return nil, err
		}
		o := out[r]
		o.Total += st.Total
		o.Delivered += st.Delivered
		o.Read += st.Read
		out[r] = o
	}
	return out, rows.Err()
}

// NoticeItem is a target as its user's app gets it.
type NoticeItem struct {
	ID        int64 // the app's id for it
	Change    int64 // its newest number: made, or taken back (the cursor)
	NoticeID  int64
	Rule      string
	Ref       string
	AddedAt   int64
	ExpireAt  int64
	Delivered bool
	Read      bool
	Gone      bool // taken back
	Title     Texts
	Body      Texts
	Action    string
	Priority  string
}

// NoticesFor are a user's targets made or taken back after the cursor since,
// in order, at most limit.
func (s *Store) NoticesFor(user, since int64, limit int) ([]NoticeItem, error) {
	rows, err := s.DB.Query(`SELECT t.id, GREATEST(t.id, t.seq) AS chg, t.notice_id, n.rule, t.ref, t.added_at, t.expire_at,
		t.delivered_at, t.read_at, t.gone_at, n.canceled_at, n.title, n.body, n.action, n.priority
		FROM app_notice_targets t JOIN app_notices n ON n.id=t.notice_id
		WHERE t.user_id=? AND GREATEST(t.id, t.seq)>? ORDER BY chg LIMIT ?`, user, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NoticeItem
	for rows.Next() {
		var it NoticeItem
		var delivered, read, gone, canceled int64
		var title, body string
		if err := rows.Scan(&it.ID, &it.Change, &it.NoticeID, &it.Rule, &it.Ref, &it.AddedAt, &it.ExpireAt, &delivered, &read,
			&gone, &canceled, &title, &body, &it.Action, &it.Priority); err != nil {
			return nil, err
		}
		it.Delivered, it.Read, it.Gone = delivered > 0, read > 0, gone > 0 || canceled > 0
		it.Title, it.Body = parseTexts(title), parseTexts(body)
		out = append(out, it)
	}
	return out, rows.Err()
}

// NoticeCursorMax is the largest cursor the targets' numbers reach now. A
// larger cursor comes from another database (a restore, another panel).
func (s *Store) NoticeCursorMax() (int64, error) {
	var v sql.NullInt64
	err := s.DB.QueryRow(`SELECT pg_sequence_last_value(pg_get_serial_sequence('app_notice_targets', 'id')::regclass)`).Scan(&v)
	return v.Int64, err
}

// MarkNoticesDelivered notes that the user's app got these targets.
func (s *Store) MarkNoticesDelivered(user int64, ids []int64, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	in, args := idList(ids)
	_, err := s.DB.Exec(`UPDATE app_notice_targets SET delivered_at=? WHERE user_id=? AND delivered_at=0 AND id IN `+in,
		append([]any{now, user}, args...)...)
	return err
}

// MarkNoticesRead notes that the user opened these targets.
func (s *Store) MarkNoticesRead(user int64, ids []int64, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	in, args := idList(ids)
	_, err := s.DB.Exec(`UPDATE app_notice_targets SET read_at=?, delivered_at=CASE WHEN delivered_at=0 THEN ? ELSE delivered_at END
		WHERE user_id=? AND read_at=0 AND id IN `+in, append([]any{now, now, user}, args...)...)
	return err
}

// PruneNotices removes targets that ended a while ago (their counts stay
// with their notice), targets of removed users, and the oldest notices.
func (s *Store) PruneNotices(now int64) error {
	const keep = 30 * 86400
	tx, err := s.lockNotices()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`WITH gone AS (
			DELETE FROM app_notice_targets t WHERE (t.expire_at>0 AND t.expire_at<?) OR (t.gone_at>0 AND t.gone_at<?)
				OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id=t.user_id)
			RETURNING t.notice_id, t.delivered_at, t.read_at),
		c AS (SELECT notice_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE delivered_at>0) AS delivered,
			COUNT(*) FILTER (WHERE read_at>0) AS rd FROM gone GROUP BY notice_id)
		UPDATE app_notices n SET pruned_total=n.pruned_total+c.total, pruned_delivered=n.pruned_delivered+c.delivered,
			pruned_read=n.pruned_read+c.rd FROM c WHERE n.id=c.notice_id`, now-keep, now-keep); err != nil {
		return err
	}
	// the admins' notices: the newest 200 stay
	const oldest = `(SELECT MIN(id) FROM (SELECT id FROM app_notices WHERE rule='' ORDER BY id DESC LIMIT 200) k)`
	if _, err := tx.Exec(`DELETE FROM app_notice_targets WHERE notice_id IN (SELECT id FROM app_notices WHERE rule='' AND id<` + oldest + `)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM app_notices WHERE rule='' AND id<` + oldest); err != nil {
		return err
	}
	// an event's automatic notice, half a year after its last target went
	if _, err := tx.Exec(`DELETE FROM app_notices n WHERE n.rule<>'' AND n.rule_key<>'' AND n.created_at<?
		AND NOT EXISTS (SELECT 1 FROM app_notice_targets t WHERE t.notice_id=n.id)`, now-180*86400); err != nil {
		return err
	}
	// the apps of removed users
	if _, err := tx.Exec(`DELETE FROM app_clients c WHERE NOT EXISTS (SELECT 1 FROM users u WHERE u.id=c.user_id)`); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------------------------------------------------------------- the apps

// AppClient is a user's Dunvex app, as it last asked for notifications.
type AppClient struct {
	UserID   int64  `json:"userId"`
	FirstAt  int64  `json:"firstAt"`
	SeenAt   int64  `json:"seenAt"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
}

// TouchAppClient notes that a user's app asked.
func (s *Store) TouchAppClient(c AppClient) error {
	_, err := s.DB.Exec(`INSERT INTO app_clients(user_id, first_at, seen_at, version, platform) VALUES(?,?,?,?,?)
		ON CONFLICT (user_id) DO UPDATE SET seen_at=EXCLUDED.seen_at, version=EXCLUDED.version, platform=EXCLUDED.platform`,
		c.UserID, c.SeenAt, c.SeenAt, c.Version, c.Platform)
	return err
}

// AppClients are the apps that asked since a time, by user.
func (s *Store) AppClients(since int64) (map[int64]AppClient, error) {
	rows, err := s.DB.Query(`SELECT user_id, first_at, seen_at, version, platform FROM app_clients WHERE seen_at>=?`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]AppClient{}
	for rows.Next() {
		var c AppClient
		if err := rows.Scan(&c.UserID, &c.FirstAt, &c.SeenAt, &c.Version, &c.Platform); err != nil {
			return nil, err
		}
		out[c.UserID] = c
	}
	return out, rows.Err()
}

// PlanUserIDs are the users whose latest paid order was for a plan (the
// broadcasts' per-plan audience).
func (s *Store) PlanUserIDs(plan int64) (map[int64]bool, error) {
	rows, err := s.DB.Query(`SELECT o.user_id FROM orders o WHERE o.status=? AND o.user_id>0 AND o.plan_id=?
		AND o.id=(SELECT MAX(x.id) FROM orders x WHERE x.user_id=o.user_id AND x.status=?)`, OrderPaid, plan, OrderPaid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
