package store

// PostgreSQL: the connection, and a thin wrapper around the pgx driver so the
// store's SQL reads naturally. The SQL here uses ? for arguments (the wrapper
// numbers them $1, $2, … for PostgreSQL), and an INSERT into a table with a
// serial id gets RETURNING id added, so Result.LastInsertId works as with
// database/sql's other drivers.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

// MinServerVersion is the oldest PostgreSQL Dunvex runs on (12).
const MinServerVersion = 120000

// IsPostgresTarget says whether s is a PostgreSQL address
// (postgres://user:password@host:5432/database).
func IsPostgresTarget(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(t, "postgres://") || strings.HasPrefix(t, "postgresql://")
}

// Redact is a database address safe to print: the password hidden.
func Redact(dsn string) string {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil || u.Scheme == "" {
		return "(a database address that does not parse)"
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "xxxxx")
		}
	}
	q := u.Query()
	if q.Has("password") {
		q.Set("password", "xxxxx")
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// Open connects to the PostgreSQL database at dsn and brings its tables up to
// date. The database must exist and use UTF-8.
func Open(dsn string) (*Store, error) {
	s, err := OpenAsIs(dsn)
	if err != nil {
		return nil, err
	}
	if err := s.migrate(); err != nil {
		s.DB.Close()
		return nil, err
	}
	return s, nil
}

// OpenAsIs is Open without a look at the tables: for a restore, which puts
// others in their place.
func OpenAsIs(dsn string) (*Store, error) {
	if !IsPostgresTarget(dsn) {
		return nil, fmt.Errorf("the database address must look like postgres://user:password@host:5432/database, not %q", Redact(dsn))
	}
	cfg, err := pgx.ParseConfig(strings.TrimSpace(dsn))
	if err != nil {
		return nil, fmt.Errorf("the database address %s does not parse: %s", Redact(dsn), strings.ReplaceAll(err.Error(), dsn, Redact(dsn)))
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	if cfg.RuntimeParams["application_name"] == "" {
		cfg.RuntimeParams["application_name"] = "dunvex"
	}
	db := sql.OpenDB(&pgConnector{inner: stdlib.GetConnector(*cfg), serial: serialTables()})
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("cannot use the database %s: %w", Redact(dsn), err)
	}
	var num int
	var version, encoding string
	err = db.QueryRowContext(ctx, `SELECT current_setting('server_version_num')::int, current_setting('server_version'),
		pg_encoding_to_char(encoding) FROM pg_database WHERE datname = current_database()`).Scan(&num, &version, &encoding)
	if err != nil {
		db.Close()
		return nil, err
	}
	if num < MinServerVersion {
		db.Close()
		return nil, fmt.Errorf("PostgreSQL %s is too old: Dunvex needs PostgreSQL 12 or newer", version)
	}
	if encoding != "UTF8" {
		db.Close()
		return nil, fmt.Errorf("the database uses the %s encoding: Dunvex needs UTF8 (CREATE DATABASE … ENCODING 'UTF8' TEMPLATE template0)", encoding)
	}
	return &Store{DB: db, dsn: strings.TrimSpace(dsn), version: version}, nil
}

// Where is the database, safe to print (the password hidden).
func (s *Store) Where() string { return Redact(s.dsn) }

// ServerVersion is the PostgreSQL server's version, e.g. "17.5".
func (s *Store) ServerVersion() string { return s.version }

// DSN is the database address, password included: only for the tools that
// back the database up and restore it.
func (s *Store) DSN() string { return s.dsn }

// isDuplicate says whether err is a unique key (a name already taken).
func isDuplicate(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// ---------------------------------------------------------------- the driver wrapper

type pgConnector struct {
	inner  driver.Connector
	serial map[string]bool // tables whose id is a serial
}

func (c *pgConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &pgConn{Conn: conn.(*stdlib.Conn), serial: c.serial}, nil
}

func (c *pgConnector) Driver() driver.Driver { return c.inner.Driver() }

// pgConn is pgx's connection with the store's SQL rewritten on the way in;
// everything else (transactions, pings, sessions) is pgx's own.
type pgConn struct {
	*stdlib.Conn
	serial map[string]bool
}

func (c *pgConn) Prepare(q string) (driver.Stmt, error) { return c.Conn.Prepare(rebind(q)) }

func (c *pgConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	return c.Conn.PrepareContext(ctx, rebind(q))
}

func (c *pgConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.QueryContext(ctx, rebind(q), args)
}

var (
	reInsertInto = regexp.MustCompile(`(?is)^\s*INSERT\s+INTO\s+"?(\w+)"?`)
	reReturning  = regexp.MustCompile(`(?i)\bRETURNING\b`)
)

func (c *pgConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	q = rebind(q)
	if m := reInsertInto.FindStringSubmatch(q); m != nil && c.serial[strings.ToLower(m[1])] && !reReturning.MatchString(q) {
		rows, err := c.Conn.QueryContext(ctx, q+" RETURNING id", args)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var res insertResult
		dest := make([]driver.Value, 1)
		for {
			err := rows.Next(dest)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			res.rows++
			if id, ok := dest[0].(int64); ok {
				res.id = id
			}
		}
		return res, nil
	}
	return c.Conn.ExecContext(ctx, q, args)
}

// insertResult is an INSERT … RETURNING id: the last id and the rows written.
type insertResult struct{ id, rows int64 }

func (r insertResult) LastInsertId() (int64, error) { return r.id, nil }
func (r insertResult) RowsAffected() (int64, error) { return r.rows, nil }

var rebound sync.Map // query → rewritten query

// rebind numbers the ? placeholders of a query $1, $2, … for PostgreSQL,
// leaving alone any ? inside quotes or comments. (So the jsonb ? operators
// cannot be used in the store's SQL; jsonb_exists() does the same.)
func rebind(q string) string {
	if !strings.Contains(q, "?") {
		return q
	}
	if v, ok := rebound.Load(q); ok {
		return v.(string)
	}
	var b strings.Builder
	b.Grow(len(q) + 16)
	n := 0
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == '\'' || c == '"': // a string or a quoted name, to its closing quote
			j := i + 1
			for j < len(q) {
				if q[j] == c {
					if j+1 < len(q) && q[j+1] == c { // a doubled quote inside
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(q) {
				j = len(q) - 1
			}
			b.WriteString(q[i : j+1])
			i = j
		case c == '-' && i+1 < len(q) && q[i+1] == '-': // a comment to the end of the line
			j := strings.IndexByte(q[i:], '\n')
			if j < 0 {
				j = len(q) - i - 1
			}
			b.WriteString(q[i : i+j+1])
			i += j
		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			j := strings.Index(q[i+2:], "*/")
			end := len(q) - 1
			if j >= 0 {
				end = i + 2 + j + 1
			}
			b.WriteString(q[i : end+1])
			i = end
		case c == '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	out := b.String()
	rebound.Store(q, out)
	return out
}

// ---------------------------------------------------------------- schema helpers

var (
	reCreateTable = regexp.MustCompile(`(?is)^\s*CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+"?(\w+)"?\s*\((.*)\)\s*$`)
	reSerialID    = regexp.MustCompile(`(?i)(^|[(,])\s*id\s+BIGSERIAL\b`)
	reIntegerType = regexp.MustCompile(`(?i)^\s*INTEGER\b`)
)

// Tables are the names of every table, in the order the schema makes them.
func Tables() []string {
	var out []string
	for _, stmt := range schema() {
		if m := reCreateTable.FindStringSubmatch(stmt); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// serialTables are the tables whose id is a BIGSERIAL.
func serialTables() map[string]bool {
	out := map[string]bool{}
	for _, stmt := range schema() {
		if m := reCreateTable.FindStringSubmatch(stmt); m != nil && reSerialID.MatchString(m[2]) {
			out[strings.ToLower(m[1])] = true
		}
	}
	return out
}

// columnType keeps a column added later 64-bit: INTEGER (as SQLite wrote
// it, and as a column added the old way still says) becomes BIGINT.
func columnType(def string) string { return reIntegerType.ReplaceAllString(def, "BIGINT") }

// fixSequences moves each serial id's sequence past the largest id in its
// table: rows inserted with their ids (a copy, a node's inbounds) do not move it.
func fixSequences(ctx context.Context, x interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, tables ...string) error {
	serial := serialTables()
	for _, t := range tables {
		if !serial[strings.ToLower(t)] {
			continue
		}
		q := fmt.Sprintf(`SELECT setval(pg_get_serial_sequence('%[1]s', 'id'), GREATEST(COALESCE(MAX(id), 0), 1), MAX(id) IS NOT NULL) FROM %[1]s`, t)
		if _, err := x.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("sequence of %s: %w", t, err)
		}
	}
	return nil
}

// upsertRows writes many rows with few statements: insert is
// "INSERT INTO t(a,b,c)" without VALUES, conflict its ON CONFLICT clause. A
// key must come once in rows (PostgreSQL does not update a row twice in one
// statement).
func upsertRows(tx *sql.Tx, insert string, rows [][]any, conflict string) error {
	if len(rows) == 0 {
		return nil
	}
	one := "(" + strings.TrimSuffix(strings.Repeat("?,", len(rows[0])), ",") + ")"
	for i := 0; i < len(rows); i += batchRows {
		chunk := rows[i:min(i+batchRows, len(rows))]
		args := make([]any, 0, len(chunk)*len(rows[0]))
		for _, r := range chunk {
			args = append(args, r...)
		}
		q := insert + " VALUES " + strings.TrimSuffix(strings.Repeat(one+",", len(chunk)), ",") + " " + conflict
		if _, err := tx.Exec(q, args...); err != nil {
			return err
		}
	}
	return nil
}
