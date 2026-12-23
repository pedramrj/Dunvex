// Package migrate reads the users out of another panel's backup — 3X-UI
// (and the x-ui it grew from), Marzban and Hiddify Manager — so they can come
// into Dunvex with the subscription links they already have: what each user
// may use (data, days, devices), and the key their old link names them by.
//
// Only users are read: the old panel's inbounds, admins and settings stay
// behind, apart from where it served its subscription links. What a Hiddify
// backup holds beyond that is counted, so the owner is told (see Left).
package migrate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The panels it reads.
const (
	XUI     = "3x-ui"
	Marzban = "marzban"
	Hiddify = "hiddify"
)

// Title is how a panel is named to people.
func Title(panel string) string {
	switch panel {
	case XUI:
		return "3X-UI"
	case Marzban:
		return "Marzban"
	case Hiddify:
		return "Hiddify Manager"
	}
	return panel
}

// What an old link asks for, in Dunvex's names ("" = by the app that asks).
const (
	FormatAuto    = ""
	FormatLinks   = "links"
	FormatClash   = "clash"
	FormatSingbox = "singbox"
	FormatXray    = "xray"
	FormatInfo    = "info"
)

// Limits on what one backup may hold.
const (
	MaxUsers = 200000
	maxFile  = 1 << 30 // one file taken out of an archive
	maxFiles = 64      // files taken out of one archive
)

// User is one user as the other panel kept it.
type User struct {
	Name string `json:"name"` // as the panel showed it
	// Key is what the panel's subscription link names the user by (3X-UI's
	// subscription id, Hiddify's UUID, Marzban's user name in lower case);
	// "" when the user had no link.
	Key          string `json:"key,omitempty"`
	UUID         string `json:"uuid,omitempty"` // the VLESS/VMess id, kept when it is free in Dunvex
	Enabled      bool   `json:"enabled"`
	DataLimit    int64  `json:"dataLimit"`    // bytes, 0 = unlimited
	Used         int64  `json:"used"`         // bytes used in the current period
	ExpireAt     int64  `json:"expireAt"`     // unix seconds, 0 = never (or not started)
	DurationDays int    `json:"durationDays"` // days from the first connection, when the clock has not started
	ResetPeriod  string `json:"resetPeriod"`  // none, daily, weekly or monthly
	LastResetAt  int64  `json:"lastResetAt"`  // unix seconds the current period began (0 = not known)
	IPLimit      int    `json:"ipLimit"`
	Note         string `json:"note,omitempty"`
	CreatedAt    int64  `json:"createdAt,omitempty"` // unix seconds
	// Since: links made before this time (unix milliseconds) no longer open
	// the user (Marzban's "revoke subscription", and its creation time).
	Since int64 `json:"since,omitempty"`
	// Marks tell the user from everybody else where the key and the UUID do
	// not, so that the next backup of the same panel finds them again: hashes
	// of the name with each secret they had there, and of what nobody else had
	// (3X-UI's own subscription id, the password of a client without a name,
	// Marzban's user name, Hiddify's UUID).
	Marks []string `json:"-"`
	// KeyMark is the one of them that is of the key itself, which nobody else has ("" where
	// somebody may have typed it in).
	KeyMark string `json:"-"`
}

// Route is where the panel served its subscription links: the user's key
// follows Path.
type Route struct {
	Scheme string   `json:"scheme"` // https or http
	Hosts  []string `json:"hosts"`  // the names in the links (none known = only the port and path are)
	Port   int      `json:"port"`
	Path   string   `json:"path"`             // "/sub/"
	Format string   `json:"format,omitempty"` // what the path gives ("" = what the app asks for)
	// Guess: the backup did not say where the links were served; one old
	// link pasted with the upload settles it.
	Guess bool `json:"guess,omitempty"`
}

// Backup is what was read.
type Backup struct {
	Panel    string   `json:"panel"`
	Users    []User   `json:"users"`
	Routes   []Route  `json:"routes"`
	Secret   string   `json:"-"`        // Marzban: the key its links are signed with
	Warnings []string `json:"warnings"` // codes, see warn
	Skipped  int      `json:"skipped"`  // users left out (deleted in the old panel)
	Left     []Left   `json:"left"`     // what else the backup holds and stays behind
}

// Left is something in the backup that does not come over, and how much of
// it there is. The panel words it, with the reason, from the code: admins,
// telegram (users' bot links), keys (users' WireGuard and SSH keys), noId
// (users without a UUID), taken (old links that open somebody else in Dunvex
// already; the panel counts them), names (names of other sites, or for DNS
// alone), wildcards (*.example.com), protocols, outbounds, servers,
// certificates, tags and settings.
type Left struct {
	Code string `json:"code"`
	N    int    `json:"n"`
}

func (b *Backup) leave(code string, n int) {
	if n > 0 {
		b.Left = append(b.Left, Left{code, n})
	}
}

// warn notes something the owner should know, once. The panel words it from
// the code: noPath (Hiddify's backup lacks the links' path), noSecret
// (Marzban's signing key is missing, old links cannot be checked), subOff
// (3X-UI's subscription service was off), hourlyReset and yearlyReset
// (a reset period Dunvex has not; those users come in without one).
func (b *Backup) warn(code string) {
	for _, w := range b.Warnings {
		if w == code {
			return
		}
	}
	b.Warnings = append(b.Warnings, code)
}

// ErrDunvex is a Dunvex backup handed to the importer: it belongs to Restore.
var ErrDunvex = errors.New("this is a Dunvex backup: restore it with Restore above instead")

// ErrUnknown is a file none of the readers knows.
var ErrUnknown = errors.New("not a backup of a panel Dunvex can read: upload 3X-UI's x-ui.db, Marzban's db.sqlite3 (or its backup archive, or a MySQL dump), or Hiddify's JSON backup")

// Read reads a backup file: a panel's database (SQLite), its JSON export, a
// MySQL dump, or a .zip / .tar / .gz holding one of those.
func Read(path string) (*Backup, error) {
	dir, err := os.MkdirTemp("", "dunvex-migrate-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	r := &reader{dir: dir}
	b, err := r.read(path, 0)
	if err != nil {
		return nil, err
	}
	if len(b.Users) > MaxUsers {
		return nil, fmt.Errorf("the backup holds %d users; at most %d come in at once", len(b.Users), MaxUsers)
	}
	b.finish()
	return b, nil
}

// Sniff reads a backup that was handed to Restore and is not Dunvex's: nil
// when it is not of a panel Read knows either.
func Sniff(data []byte) *Backup {
	f, err := os.CreateTemp("", "dunvex-migrate-*")
	if err != nil {
		return nil
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err != nil || cerr != nil {
		return nil
	}
	b, err := Read(f.Name())
	if err != nil {
		return nil
	}
	return b
}

// NotRestore says where a backup of this panel belongs: its users come in
// through their own door, they are not restored over a Dunvex panel.
func (b *Backup) NotRestore() string {
	return fmt.Sprintf("this is a backup of %s, not of Dunvex: bring its %d users in with Settings › Backup › Bring users from another panel", Title(b.Panel), len(b.Users))
}

type reader struct {
	dir string
	env map[string]string // Marzban's .env, when an archive holds one
	n   int
}

func (r *reader) temp(ext string) string {
	r.n++
	return filepath.Join(r.dir, strconv.Itoa(r.n)+ext)
}

func peek(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	m, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:m], nil
}

func (r *reader) read(path string, depth int) (*Backup, error) {
	if depth > 3 {
		return nil, errors.New("the archive is packed inside too many others")
	}
	head, err := peek(path, 1024)
	if err != nil {
		return nil, err
	}
	switch {
	case bytes.HasPrefix(head, []byte("SQLite format 3\x00")):
		return r.sqlite(path)
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		return r.gunzip(path, depth)
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return r.zip(path, depth)
	case len(head) >= 262 && string(head[257:262]) == "ustar":
		return r.tar(path, depth)
	}
	text := bytes.TrimLeft(head, " \t\r\n\xef\xbb\xbf")
	switch {
	case len(text) > 0 && text[0] == '{':
		return readHiddify(path)
	case looksLikeDump(head):
		return r.dump(path)
	}
	return nil, ErrUnknown
}

// copyLimited writes at most maxFile bytes of src to a new file at path.
func copyLimited(path string, src io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(src, maxFile+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxFile {
		err = errors.New("a file in the backup is larger than 1 GB")
	}
	return err
}

func (r *reader) gunzip(path string, depth int) (*Backup, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("the .gz file cannot be opened: %w", err)
	}
	out := r.temp("")
	if err := copyLimited(out, zr); err != nil {
		return nil, err
	}
	return r.read(out, depth+1)
}

// candidate is a file in an archive that may be the backup itself.
type candidate struct {
	name string // inside the archive
	path string // taken out, here
	rank int
}

// rank orders the files of an archive: databases first, then JSON, then
// dumps and archives inside it; -1 is a file that is none of those.
func rank(name string) int {
	base := strings.ToLower(filepath.Base(name))
	switch {
	case base == "db.sqlite3" || base == "x-ui.db":
		return 0
	case strings.HasSuffix(base, ".db") || strings.HasSuffix(base, ".sqlite") || strings.HasSuffix(base, ".sqlite3"):
		return 1
	case strings.HasSuffix(base, ".json"):
		return 2
	case strings.HasSuffix(base, ".sql"):
		return 3
	case strings.HasSuffix(base, ".gz") || strings.HasSuffix(base, ".tgz") || strings.HasSuffix(base, ".zip") || strings.HasSuffix(base, ".tar"):
		return 4
	}
	return -1
}

func isEnv(name string) bool { return strings.ToLower(filepath.Base(name)) == ".env" }

// pick tries the candidates in order and returns the first that reads.
func (r *reader) pick(cands []candidate, depth int) (*Backup, error) {
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].rank < cands[j].rank })
	var first error
	for _, c := range cands {
		b, err := r.read(c.path, depth+1)
		if err == nil {
			return b, nil
		}
		if errors.Is(err, ErrDunvex) {
			return nil, err
		}
		if first == nil || errors.Is(first, ErrUnknown) {
			first = fmt.Errorf("%s: %w", c.name, err)
		}
	}
	if first == nil {
		return nil, errors.New("the archive holds no database or JSON backup of a panel")
	}
	return nil, first
}

func (r *reader) zip(path string, depth int) (*Backup, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("the .zip file cannot be opened: %w", err)
	}
	defer zr.Close()
	var cands []candidate
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if isEnv(f.Name) {
			if rc, err := f.Open(); err == nil {
				r.readEnv(rc)
				rc.Close()
			}
			continue
		}
		rk := rank(f.Name)
		if rk < 0 || len(cands) >= maxFiles {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		out := r.temp(filepath.Ext(f.Name))
		err = copyLimited(out, rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		cands = append(cands, candidate{name: f.Name, path: out, rank: rk})
	}
	return r.pick(cands, depth)
}

func (r *reader) tar(path string, depth int) (*Backup, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	var cands []candidate
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the .tar file cannot be read: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if isEnv(h.Name) {
			r.readEnv(tr)
			continue
		}
		rk := rank(h.Name)
		if rk < 0 || len(cands) >= maxFiles {
			continue
		}
		out := r.temp(filepath.Ext(h.Name))
		if err := copyLimited(out, tr); err != nil {
			return nil, err
		}
		cands = append(cands, candidate{name: h.Name, path: out, rank: rk})
	}
	return r.pick(cands, depth)
}

// readEnv keeps the settings of a .env file (KEY = value, # comments).
func (r *reader) readEnv(src io.Reader) {
	data, _ := io.ReadAll(io.LimitReader(src, 256<<10))
	if r.env == nil {
		r.env = map[string]string{}
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(k), "export "))
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		r.env[k] = v
	}
}

// fromTables reads the users of a database read whole (SQLite or a dump).
func (r *reader) fromTables(tabs map[string]*table) (*Backup, error) {
	if u := tabs["users"]; u != nil && u.has("sub_token") {
		return nil, ErrDunvex
	}
	if in := tabs["inbounds"]; in != nil && in.has("settings") && in.has("protocol") && (tabs["client_traffics"] != nil || tabs["settings"] != nil) {
		return readXUI(tabs)
	}
	if tabs["users"] != nil && tabs["proxies"] != nil {
		return readMarzban(tabs, r.env)
	}
	return nil, ErrUnknown
}

// finish tidies what was read: text the database can keep, and one route per
// address and path.
func (b *Backup) finish() {
	for i := range b.Users {
		u := &b.Users[i]
		for _, s := range []*string{&u.Name, &u.Key, &u.UUID, &u.Note} {
			*s = strings.ToValidUTF8(strings.ReplaceAll(*s, "\x00", ""), "")
		}
	}
	var out []Route
	for _, rt := range b.Routes {
		rt.Path = normPath(rt.Path)
		rt.Hosts = cleanHosts(rt.Hosts)
		merged := false
		for i := range out {
			o := &out[i]
			if o.Scheme == rt.Scheme && o.Port == rt.Port && o.Path == rt.Path && o.Format == rt.Format {
				o.Hosts = cleanHosts(append(o.Hosts, rt.Hosts...))
				o.Guess = o.Guess && rt.Guess
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, rt)
		}
	}
	b.Routes = out
	if b.Warnings == nil {
		b.Warnings = []string{}
	}
	if b.Left == nil {
		b.Left = []Left{}
	}
	for i := range b.Routes {
		if b.Routes[i].Hosts == nil {
			b.Routes[i].Hosts = []string{}
		}
	}
}

// normPath makes a path "/x/" (and "/" for none).
func normPath(p string) string {
	p = "/" + strings.Trim(strings.TrimSpace(p), "/") + "/"
	if p == "//" {
		return "/"
	}
	return p
}

// cleanHosts drops empty names, ports and repeats.
func cleanHosts(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, h := range in {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://"), "/")
		if i := strings.IndexAny(h, "/?#"); i >= 0 {
			h = h[:i]
		}
		if host, _, err := splitHostPort(h); err == nil {
			h = host
		}
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

func splitHostPort(h string) (string, string, error) {
	u, err := url.Parse("//" + h)
	if err != nil || u.Port() == "" {
		return "", "", errors.New("no port")
	}
	return u.Hostname(), u.Port(), nil
}

// routeFromURL is the route a link prefix such as "https://sub.example.com:2096/sub/" gives.
func routeFromURL(raw, format string) (Route, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return Route{}, false
	}
	return Route{Scheme: u.Scheme, Hosts: []string{u.Hostname()}, Port: portOf(u), Path: normPath(u.Path), Format: format}, true
}

func portOf(u *url.URL) int {
	if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 {
		return p
	}
	if u.Scheme == "http" {
		return 80
	}
	return 443
}

// ceilDays turns a span into whole days, rounding up.
func ceilDays(seconds int64) int {
	if seconds <= 0 {
		return 0
	}
	return int((seconds + 86399) / 86400)
}

// resetOf maps a panel's reset words to Dunvex's (none, daily, weekly, monthly).
func resetOf(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "none", "never", "no_reset", "noreset":
		return "none", true
	case "day", "daily":
		return "daily", true
	case "week", "weekly":
		return "weekly", true
	case "month", "monthly":
		return "monthly", true
	}
	return "none", false
}

// isUUID reports whether s looks like a UUID (8-4-4-4-12 hex).
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}
