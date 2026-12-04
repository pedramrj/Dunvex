package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Marzban on MySQL or MariaDB is backed up as a dump (mysqldump): CREATE
// TABLE statements, then INSERT statements with the rows. Only the tables
// the readers need are kept.

const maxDump = 512 << 20

func looksLikeDump(head []byte) bool {
	h := bytes.ToUpper(head)
	for _, s := range []string{"-- MYSQL DUMP", "-- MARIADB DUMP", "CREATE TABLE", "INSERT INTO", "/*!40101", "SET NAMES", "-- HOST:"} {
		if bytes.Contains(h, []byte(s)) {
			return true
		}
	}
	return false
}

func (r *reader) dump(path string) (*Backup, error) {
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if st.Size() > maxDump {
		return nil, errors.New("the SQL dump is larger than 512 MB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(data, []byte("COPY public.")) {
		return nil, errors.New("this is a PostgreSQL dump; Dunvex reads MySQL/MariaDB dumps and SQLite databases")
	}
	tabs, err := parseDump(string(data), wantedTables...)
	if err != nil {
		return nil, err
	}
	return r.fromTables(tabs)
}

// sqlScan walks SQL text.
type sqlScan struct {
	s string
	i int
}

func (p *sqlScan) space() {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.i++
		case strings.HasPrefix(p.s[p.i:], "/*"):
			if j := strings.Index(p.s[p.i+2:], "*/"); j >= 0 {
				p.i += j + 4
			} else {
				p.i = len(p.s)
			}
		default:
			return
		}
	}
}

// word reads `name`, "name" or name.
func (p *sqlScan) word() string {
	p.space()
	if p.i >= len(p.s) {
		return ""
	}
	if q := p.s[p.i]; q == '`' || q == '"' {
		j := strings.IndexByte(p.s[p.i+1:], q)
		if j < 0 {
			p.i = len(p.s)
			return ""
		}
		w := p.s[p.i+1 : p.i+1+j]
		p.i += j + 2
		return w
	}
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if !(c == '_' || c == '.' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			break
		}
		p.i++
	}
	return p.s[start:p.i]
}

func (p *sqlScan) take(c byte) bool {
	p.space()
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}

// str reads a quoted string with MySQL's escapes; the quote is at p.i.
func (p *sqlScan) str() (string, error) {
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == '\\' && p.i+1 < len(p.s):
			p.i++
			switch e := p.s[p.i]; e {
			case '0':
				b.WriteByte(0)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'Z':
				b.WriteByte(0x1a)
			default:
				b.WriteByte(e)
			}
			p.i++
		case c == q:
			if p.i+1 < len(p.s) && p.s[p.i+1] == q { // '' inside '...'
				b.WriteByte(q)
				p.i += 2
				continue
			}
			p.i++
			return b.String(), nil
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return "", errors.New("a string in the dump has no end")
}

// value reads one value of an INSERT row.
func (p *sqlScan) value() (any, error) {
	p.space()
	if p.i >= len(p.s) {
		return nil, errors.New("the dump ends inside a row")
	}
	c := p.s[p.i]
	switch {
	case c == '\'' || c == '"':
		return p.str()
	case c == '_': // _binary '…', _utf8mb4'…'
		p.word()
		p.space()
		if p.i < len(p.s) && (p.s[p.i] == '\'' || p.s[p.i] == '"') {
			return p.str()
		}
		return nil, errors.New("an odd value in the dump")
	case (c == 'x' || c == 'X' || c == 'b' || c == 'B') && p.i+1 < len(p.s) && p.s[p.i+1] == '\'':
		p.i++
		s, err := p.str()
		if err != nil {
			return nil, err
		}
		if c == 'b' || c == 'B' {
			n, _ := strconv.ParseInt(s, 2, 64)
			return n, nil
		}
		return hexBytes(s), nil
	case c == '0' && p.i+1 < len(p.s) && (p.s[p.i+1] == 'x' || p.s[p.i+1] == 'X'):
		p.i += 2
		w := p.word()
		return hexBytes(w), nil
	}
	w := p.word()
	if w == "" {
		// a sign: -12, +3.5
		if c == '-' || c == '+' {
			p.i++
			w = string(c) + p.word()
		} else {
			return nil, fmt.Errorf("an odd value in the dump near %q", snippet(p.s, p.i))
		}
	}
	if strings.EqualFold(w, "NULL") {
		return nil, nil
	}
	if strings.EqualFold(w, "TRUE") {
		return int64(1), nil
	}
	if strings.EqualFold(w, "FALSE") {
		return int64(0), nil
	}
	if n, err := strconv.ParseInt(w, 10, 64); err == nil {
		return n, nil
	}
	if f, err := strconv.ParseFloat(w, 64); err == nil {
		return f, nil
	}
	return w, nil
}

func hexBytes(s string) string {
	var b strings.Builder
	for i := 0; i+1 < len(s); i += 2 {
		n, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			break
		}
		b.WriteByte(byte(n))
	}
	return b.String()
}

func snippet(s string, i int) string {
	end := i + 24
	if end > len(s) {
		end = len(s)
	}
	return s[i:end]
}

// columns reads the column list of CREATE TABLE … ( … ).
func (p *sqlScan) columns() ([]string, error) {
	if !p.take('(') {
		return nil, errors.New("CREATE TABLE without columns")
	}
	var cols []string
	for {
		p.space()
		if p.i >= len(p.s) {
			return nil, errors.New("the dump ends inside CREATE TABLE")
		}
		start := p.i
		name := p.word()
		switch strings.ToUpper(name) {
		case "PRIMARY", "KEY", "UNIQUE", "CONSTRAINT", "INDEX", "FOREIGN", "CHECK", "FULLTEXT", "SPATIAL":
		default:
			if name != "" && p.i > start {
				cols = append(cols, name)
			}
		}
		// skip to the next comma or the closing parenthesis at this depth
		depth := 0
		for p.i < len(p.s) {
			c := p.s[p.i]
			switch {
			case c == '\'' || c == '"' || c == '`':
				if c == '`' {
					j := strings.IndexByte(p.s[p.i+1:], '`')
					if j < 0 {
						return nil, errors.New("the dump ends inside CREATE TABLE")
					}
					p.i += j + 2
					continue
				}
				if _, err := p.str(); err != nil {
					return nil, err
				}
				continue
			case c == '(':
				depth++
			case c == ')':
				if depth == 0 {
					p.i++
					return cols, nil
				}
				depth--
			case c == ',' && depth == 0:
				p.i++
				goto next
			}
			p.i++
		}
		return nil, errors.New("the dump ends inside CREATE TABLE")
	next:
	}
}

// parseDump reads the tables in want out of a MySQL dump.
func parseDump(s string, want ...string) (map[string]*table, error) {
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[w] = true
	}
	tabs := map[string]*table{}
	colsOf := map[string][]string{}
	p := &sqlScan{s: s}
	for {
		next := nextStatement(s, p.i)
		if next < 0 {
			break
		}
		p.i = next
		switch {
		case hasPrefixFold(s[p.i:], "CREATE TABLE"):
			p.i += len("CREATE TABLE")
			save := p.i
			if strings.EqualFold(p.word(), "IF") {
				p.word() // NOT
				p.word() // EXISTS
			} else {
				p.i = save
			}
			name := strings.ToLower(lastPart(p.word()))
			cols, err := p.columns()
			if err != nil {
				return nil, fmt.Errorf("table %s: %w", name, err)
			}
			colsOf[name] = cols
		default: // INSERT [IGNORE] INTO
			p.i += len("INSERT")
			w := p.word()
			if strings.EqualFold(w, "IGNORE") {
				w = p.word()
			}
			if !strings.EqualFold(w, "INTO") {
				continue
			}
			name := strings.ToLower(lastPart(p.word()))
			cols := colsOf[name]
			p.space()
			if p.i < len(p.s) && p.s[p.i] == '(' {
				p.i++
				cols = nil
				for {
					cols = append(cols, p.word())
					if p.take(',') {
						continue
					}
					if !p.take(')') {
						return nil, fmt.Errorf("table %s: an odd INSERT", name)
					}
					break
				}
			}
			if !strings.EqualFold(p.word(), "VALUES") {
				continue
			}
			keep := wanted[name] || len(wanted) == 0
			t := tabs[name]
			if keep && t == nil {
				if cols == nil {
					return nil, fmt.Errorf("table %s: its rows come before its columns", name)
				}
				t = newTable(cols)
				tabs[name] = t
			}
			for {
				if !p.take('(') {
					return nil, fmt.Errorf("table %s: an odd INSERT near %q", name, snippet(s, p.i))
				}
				var row []any
				for {
					v, err := p.value()
					if err != nil {
						return nil, fmt.Errorf("table %s: %w", name, err)
					}
					row = append(row, v)
					if p.take(',') {
						continue
					}
					if !p.take(')') {
						return nil, fmt.Errorf("table %s: an odd row near %q", name, snippet(s, p.i))
					}
					break
				}
				if keep {
					t.rows = append(t.rows, row)
					if len(t.rows) > MaxUsers*8 {
						return nil, fmt.Errorf("table %s: more than %d rows", name, MaxUsers*8)
					}
				}
				if p.take(',') {
					continue
				}
				p.take(';')
				break
			}
		}
	}
	return tabs, nil
}

func lastPart(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return strings.Trim(name[i+1:], "`\"")
	}
	return name
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// nextStatement finds the next CREATE TABLE or INSERT at the start of a
// statement (after a newline or a semicolon), from i; -1 when none.
func nextStatement(s string, i int) int {
	for i < len(s) {
		a := indexFold(s, "CREATE TABLE", i)
		b := indexFold(s, "INSERT ", i)
		j := a
		if j < 0 || (b >= 0 && b < j) {
			j = b
		}
		if j < 0 {
			return -1
		}
		// it must begin a statement: only spaces before it on its line
		k := j - 1
		for k >= 0 && (s[k] == ' ' || s[k] == '\t') {
			k--
		}
		if k < 0 || s[k] == '\n' || s[k] == ';' || s[k] == '\r' {
			return j
		}
		i = j + 1
	}
	return -1
}

func indexFold(s, sub string, from int) int {
	if from >= len(s) {
		return -1
	}
	if j := strings.Index(s[from:], sub); j >= 0 {
		return from + j
	}
	return -1
}
