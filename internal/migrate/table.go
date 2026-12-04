package migrate

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" driver
)

// table is a database table read whole: its columns and rows.
type table struct {
	cols map[string]int
	rows [][]any
}

func newTable(cols []string) *table {
	t := &table{cols: map[string]int{}}
	for i, c := range cols {
		t.cols[strings.ToLower(c)] = i
	}
	return t
}

func (t *table) has(col string) bool { _, ok := t.cols[col]; return ok }

func (t *table) get(row []any, col string) any {
	i, ok := t.cols[col]
	if !ok || i >= len(row) {
		return nil
	}
	return row[i]
}

func (t *table) str(row []any, col string) string { return asString(t.get(row, col)) }
func (t *table) num(row []any, col string) int64  { return asInt(t.get(row, col)) }
func (t *table) isNull(row []any, col string) bool {
	return t.get(row, col) == nil
}

// bool reads a flag; def is what a missing column means.
func (t *table) bool(row []any, col string, def bool) bool {
	if !t.has(col) {
		return def
	}
	return asBool(t.get(row, col), def)
}

// millis reads a date and time (unix milliseconds, 0 = none). Text and
// DATETIME columns are read as UTC, as Marzban and the others write them.
func (t *table) millis(row []any, col string) int64 { return asMillis(t.get(row, col)) }

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case time.Time:
		return x.UTC().Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string, []byte:
		f, _ := strconv.ParseFloat(strings.TrimSpace(asString(x)), 64)
		return f
	}
	return 0
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return int64(x)
	case string, []byte:
		s := strings.TrimSpace(asString(x))
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		f, _ := strconv.ParseFloat(s, 64)
		return int64(f)
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func asBool(v any, def bool) bool {
	switch x := v.(type) {
	case nil:
		return def
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string, []byte:
		switch strings.ToLower(strings.TrimSpace(asString(x))) {
		case "1", "true", "t", "yes", "y", "on":
			return true
		case "0", "false", "f", "no", "n", "off":
			return false
		}
	}
	return def
}

var timeLayouts = []string{
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	time.RFC3339Nano,
	"2006-01-02 15:04",
	"2006-01-02",
}

func asMillis(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case time.Time:
		if x.IsZero() || x.Year() < 1971 {
			return 0
		}
		return x.UnixMilli()
	case int64, float64:
		n := asInt(x)
		switch {
		case n <= 0:
			return 0
		case n > 1e14: // microseconds
			return n / 1000
		case n > 1e11: // milliseconds
			return n
		}
		return n * 1000
	case string, []byte:
		s := strings.TrimSpace(asString(x))
		if s == "" {
			return 0
		}
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return asMillis(n)
		}
		for _, l := range timeLayouts {
			if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
				return asMillis(t)
			}
		}
	}
	return 0
}

// loadSQLite reads the tables of a SQLite database that are in want (all
// when want is empty).
func loadSQLite(path string, want ...string) (map[string]*table, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	names, err := func() ([]string, error) {
		rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, rows.Err()
	}()
	if err != nil {
		return nil, fmt.Errorf("the database cannot be read: %w", err)
	}
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[w] = true
	}
	tabs := map[string]*table{}
	for _, n := range names {
		key := strings.ToLower(n)
		if len(wanted) > 0 && !wanted[key] {
			continue
		}
		t, err := readSQLiteTable(db, n)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", n, err)
		}
		tabs[key] = t
	}
	return tabs, nil
}

func readSQLiteTable(db *sql.DB, name string) (*table, error) {
	rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(name, `"`, `""`) + `"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	t := newTable(cols)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[i] = string(b) // the driver may reuse the buffer
			}
		}
		t.rows = append(t.rows, vals)
		if len(t.rows) > MaxUsers*8 {
			return nil, fmt.Errorf("more than %d rows", MaxUsers*8)
		}
	}
	return t, rows.Err()
}

// the tables the readers use
var wantedTables = []string{"settings", "inbounds", "client_traffics", "clients", "client_inbounds", "users", "proxies", "jwt", "admins"}

func (r *reader) sqlite(path string) (*Backup, error) {
	tabs, err := loadSQLite(path, wantedTables...)
	if err != nil {
		return nil, err
	}
	return r.fromTables(tabs)
}
