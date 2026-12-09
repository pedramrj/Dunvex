package store

// The one place SQLite is still read: Dunvex kept its data in a SQLite file
// (data.db) before PostgreSQL. ImportSQLite copies such a file, or a backup
// from that time, into PostgreSQL. The file itself is never written: a copy
// of it (with its write-ahead log) is read.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite" // read-only use: the importer
)

// ImportResult is what an import copied.
type ImportResult struct {
	Tables  []TableCount `json:"tables"`
	Rows    int64        `json:"rows"`
	Cleaned int          `json:"cleaned"` // text values with bytes PostgreSQL refuses (NUL, broken UTF-8), cleaned
	Skipped []string     `json:"skipped"` // columns the SQLite file has and this Dunvex does not
}

// ErrNotEmpty is returned when an import would land on data.
var ErrNotEmpty = errors.New("the database already holds Dunvex data")

// ImportSQLite copies every table of a Dunvex SQLite file into the database in
// one transaction, which commits only when each table holds as many rows as
// in the file. With wipe the database's rows go first; without it the
// database must be empty. Columns the file lacks (an older Dunvex) get their
// defaults; the id sequences move past the copied ids.
func (s *Store) ImportSQLite(path string, wipe bool) (ImportResult, error) {
	var res ImportResult
	tmp, err := os.MkdirTemp("", "dunvex-import-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "data.db")
	for _, ext := range []string{"", "-wal", "-shm"} {
		if err := copyFile(path+ext, copyPath+ext); err != nil && !(ext != "" && os.IsNotExist(err)) {
			return res, err
		}
	}
	lite, err := sql.Open("sqlite", "file:"+filepath.ToSlash(copyPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return res, err
	}
	defer lite.Close()
	lite.SetMaxOpenConns(1)

	ctx := context.Background()
	have := map[string][]column{}
	for _, t := range Tables() {
		cols, err := sqliteColumns(lite, t)
		if err != nil {
			return res, fmt.Errorf("reading %s: %w", filepath.Base(path), err)
		}
		have[t] = cols
	}
	pgCols := map[string][]column{}
	for _, t := range Tables() {
		if pgCols[t], err = s.columns(t); err != nil {
			return res, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if wipe {
		if _, err := tx.ExecContext(ctx, `TRUNCATE `+strings.Join(Tables(), ", ")); err != nil {
			return res, err
		}
	} else {
		for _, t := range Tables() {
			var n int64
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t).Scan(&n); err != nil {
				return res, err
			}
			if n > 0 {
				return res, fmt.Errorf("%w (table %s)", ErrNotEmpty, t)
			}
		}
	}
	for _, t := range Tables() {
		n, err := importTable(ctx, lite, tx, t, have[t], pgCols[t], &res)
		if err != nil {
			return res, fmt.Errorf("table %s: %w", t, err)
		}
		res.Tables = append(res.Tables, TableCount{t, n})
		res.Rows += n
	}
	if err := fixSequences(ctx, tx, Tables()...); err != nil {
		return res, err
	}
	if olderFile(have["admins"]) { // a panel from before currencies and languages
		if err := worldDefaultsTx(ctx, tx); err != nil {
			return res, err
		}
	}
	return res, tx.Commit()
}

// olderFile reports whether an SQLite file's admins table is from before
// admins had their own language (every SQLite Dunvex is).
func olderFile(admins []column) bool {
	if len(admins) == 0 {
		return false
	}
	for _, c := range admins {
		if strings.EqualFold(c.name, "prefs") {
			return false
		}
	}
	return true
}

type column struct {
	name    string
	integer bool
}

func sqliteColumns(db *sql.DB, table string) ([]column, error) {
	rows, err := db.Query(`SELECT name, type FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		var typ string
		if err := rows.Scan(&c.name, &typ); err != nil {
			return nil, err
		}
		c.integer = strings.Contains(strings.ToUpper(typ), "INT")
		out = append(out, c)
	}
	return out, rows.Err()
}

// columns lists a table's columns in PostgreSQL, in order.
func (s *Store) columns(table string) ([]column, error) {
	rows, err := s.DB.Query(`SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		var typ string
		if err := rows.Scan(&c.name, &typ); err != nil {
			return nil, err
		}
		c.integer = strings.Contains(strings.ToUpper(typ), "INT")
		out = append(out, c)
	}
	return out, rows.Err()
}

func importTable(ctx context.Context, lite *sql.DB, tx *sql.Tx, table string, src, dst []column, res *ImportResult) (int64, error) {
	if len(src) == 0 { // a table the file does not have yet
		return 0, nil
	}
	in := map[string]bool{}
	for _, c := range src {
		in[strings.ToLower(c.name)] = true
	}
	var cols []column
	var names []string
	known := map[string]bool{}
	for _, c := range dst {
		known[strings.ToLower(c.name)] = true
		if in[strings.ToLower(c.name)] {
			cols = append(cols, c)
			names = append(names, `"`+c.name+`"`)
		}
	}
	for _, c := range src {
		if !known[strings.ToLower(c.name)] {
			res.Skipped = append(res.Skipped, table+"."+c.name)
		}
	}
	var want int64
	if err := lite.QueryRowContext(ctx, `SELECT COUNT(*) FROM "`+table+`"`).Scan(&want); err != nil {
		return 0, err
	}
	rows, err := lite.QueryContext(ctx, `SELECT `+strings.Join(names, ", ")+` FROM "`+table+`"`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	per := min(batchRows, 20000/len(cols))
	head := `INSERT INTO ` + table + ` (` + strings.Join(names, ", ") + `) VALUES `
	one := `(` + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + `)`
	var args []any
	batch, size := 0, 0
	var copied int64
	flush := func() error {
		if batch == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, head+strings.TrimSuffix(strings.Repeat(one+",", batch), ","), args...); err != nil {
			return err
		}
		copied += int64(batch)
		args, batch, size = args[:0], 0, 0
		return nil
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return 0, err
		}
		for i, v := range vals {
			x, err := importValue(v, cols[i].integer, res)
			if err != nil {
				return 0, fmt.Errorf("column %s: %w", cols[i].name, err)
			}
			args = append(args, x)
			if str, ok := x.(string); ok {
				size += len(str)
			}
		}
		batch++
		if batch >= per || size >= 4<<20 {
			if err := flush(); err != nil {
				return 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := flush(); err != nil {
		return 0, err
	}
	var got int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&got); err != nil {
		return 0, err
	}
	if got != want || copied != want {
		return 0, fmt.Errorf("row counts differ: %d in the file, %d copied, %d in PostgreSQL", want, copied, got)
	}
	return got, nil
}

// importValue turns a SQLite value into what its PostgreSQL column takes:
// SQLite keeps any type in any column.
func importValue(v any, integer bool, res *ImportResult) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []byte:
		v = string(x)
	}
	if integer {
		switch x := v.(type) {
		case int64:
			return x, nil
		case float64:
			return int64(math.Round(x)), nil
		case bool:
			if x {
				return int64(1), nil
			}
			return int64(0), nil
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
				return n, nil
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return int64(math.Round(f)), nil
			}
			return nil, fmt.Errorf("%q is not a number", x)
		}
		return nil, fmt.Errorf("unexpected value %T", v)
	}
	var str string
	switch x := v.(type) {
	case string:
		str = x
	case int64:
		str = strconv.FormatInt(x, 10)
	case float64:
		str = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		str = strconv.FormatBool(x)
	default:
		str = fmt.Sprint(x)
	}
	if strings.ContainsRune(str, 0) || !utf8.ValidString(str) {
		str = strings.ToValidUTF8(strings.ReplaceAll(str, "\x00", ""), "�")
		res.Cleaned++
	}
	return str, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
