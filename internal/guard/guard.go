// Package guard keeps the threat lists of the security warning: domains known
// for phishing, malware and scams, downloaded once a day from public feeds.
// Each server downloads its own copy and turns it into a site list for Xray
// (ext:dunvex-guard.dat:<list>) and sing-box; the warning page asks it why a
// site was flagged.
package guard

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/geodata"
)

// Source is one public threat feed (plain domains, one per line).
type Source struct {
	ID   string
	URL  string
	Min  int // fewer entries than this means a broken download
	Name string
}

// Sources are the feeds behind the lists (HaGeZi's DNS blocklists: the
// threat-intelligence feed, size-optimised, and fake shops and scams).
var Sources = []Source{
	{"threats", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/tif.mini-onlydomains.txt", 1000, "HaGeZi Threat Intelligence (mini)"},
	{"fake", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/fake-onlydomains.txt", 100, "HaGeZi Fake"},
}

// DatName is the site-list file Xray reads (next to geosite.dat).
const DatName = "dunvex-guard.dat"

// Every is how often the lists are downloaded again.
const Every = 24 * time.Hour

// DB holds the lists of one server.
type DB struct {
	Dir string // where the lists and the .dat live (Xray's directory)

	mu      sync.Mutex
	sets    map[string][]string // sorted domains per list
	stamp   string              // what the loaded copy was read from
	lastTry time.Time
	err     string
}

func (d *DB) textPath(id string) string { return filepath.Join(d.Dir, "guard-"+id+".txt") }

// DatPath is the Xray site list.
func (d *DB) DatPath() string { return filepath.Join(d.Dir, DatName) }

// Have lists the ids whose list is on disk (in the order asked).
func (d *DB) Have(ids []string) []string {
	var out []string
	if _, err := os.Stat(d.DatPath()); err != nil {
		return nil
	}
	for _, id := range ids {
		if st, err := os.Stat(d.textPath(id)); err == nil && st.Size() > 0 {
			out = append(out, id)
		}
	}
	return out
}

// Stamp changes whenever the lists on disk change (Xray must then restart to
// read them again).
func (d *DB) Stamp() string {
	st, err := os.Stat(d.DatPath())
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", st.ModTime().Unix()^st.Size())
}

// Status is what the panel shows about the lists.
type Status struct {
	Updated int64          `json:"updated"` // when the lists were last written (0: never)
	Counts  map[string]int `json:"counts"`
	Error   string         `json:"error,omitempty"`
}

// Status reports the lists' age and size.
func (d *DB) Status() Status {
	d.load()
	d.mu.Lock()
	defer d.mu.Unlock()
	st := Status{Counts: map[string]int{}, Error: d.err}
	if fi, err := os.Stat(d.DatPath()); err == nil {
		st.Updated = fi.ModTime().Unix()
	}
	for id, l := range d.sets {
		st.Counts[id] = len(l)
	}
	return st
}

// Due reports whether the lists should be downloaded again.
func (d *DB) Due(ids []string) bool {
	d.mu.Lock()
	tried := d.lastTry
	d.mu.Unlock()
	if time.Since(tried) < time.Hour {
		return false // a failed try waits an hour
	}
	if len(d.Have(ids)) < len(ids) {
		return true
	}
	st, err := os.Stat(d.DatPath())
	return err != nil || time.Since(st.ModTime()) > Every
}

// Update downloads the lists ids and rewrites the site list when anything
// changed. A list that fails keeps its last copy.
func (d *DB) Update(ids []string, client *http.Client) (changed bool, err error) {
	d.mu.Lock()
	d.lastTry = time.Now()
	d.mu.Unlock()
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return false, err
	}
	var errs []string
	for _, id := range ids {
		src := source(id)
		if src == nil {
			continue
		}
		list, e := fetch(client, *src)
		if e != nil {
			errs = append(errs, id+": "+e.Error())
			continue
		}
		data := []byte(strings.Join(list, "\n") + "\n")
		if old, e := os.ReadFile(d.textPath(id)); e == nil && bytes.Equal(old, data) {
			continue
		}
		if e := writeFile(d.textPath(id), data); e != nil {
			errs = append(errs, e.Error())
			continue
		}
		changed = true
	}
	if _, e := os.Stat(d.DatPath()); e != nil {
		changed = true
	}
	if changed {
		if e := d.writeDat(); e != nil {
			errs = append(errs, e.Error())
			changed = false
		}
	}
	d.mu.Lock()
	d.err = strings.Join(errs, "; ")
	d.mu.Unlock()
	if len(errs) > 0 {
		err = errors.New(strings.Join(errs, "; "))
	}
	return changed, err
}

func source(id string) *Source {
	for i := range Sources {
		if Sources[i].ID == id {
			return &Sources[i]
		}
	}
	return nil
}

// writeDat turns every list on disk into one site list file (a code per list).
func (d *DB) writeDat() error {
	lists := map[string][]geodata.Domain{}
	for _, s := range Sources {
		raw, err := os.ReadFile(d.textPath(s.ID))
		if err != nil {
			continue
		}
		var ds []geodata.Domain
		for _, line := range strings.Split(string(raw), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				ds = append(ds, geodata.Domain{Kind: geodata.Suffix, Value: line})
			}
		}
		lists[strings.ToUpper(s.ID)] = ds
	}
	tmp := d.DatPath() + ".tmp"
	if err := geodata.WriteSite(tmp, lists); err != nil {
		return err
	}
	return os.Rename(tmp, d.DatPath())
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// fetch downloads one feed and keeps the names that look like domains.
func fetch(client *http.Client, src Source) ([]string, error) {
	resp, err := client.Get(src.URL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s answered %s", src.Name, resp.Status)
	}
	list, err := Parse(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if len(list) < src.Min {
		return nil, fmt.Errorf("%s sent only %d names", src.Name, len(list))
	}
	return list, nil
}

// Parse reads a feed: one domain per line, comments after #, and the
// "0.0.0.0 name" form of hosts files.
func Parse(r io.Reader) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#!"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		name := f[len(f)-1]
		name = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(name), "*."), ".")
		if !looksLikeDomain(name) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

func looksLikeDomain(s string) bool {
	if len(s) < 3 || len(s) > 253 || !strings.Contains(s, ".") || s == "localhost" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return false
		}
	}
	return !strings.HasPrefix(s, ".") && !strings.Contains(s, "..")
}

// load reads the lists into memory when they changed on disk.
func (d *DB) load() {
	stamp := ""
	for _, s := range Sources {
		if st, err := os.Stat(d.textPath(s.ID)); err == nil {
			stamp += fmt.Sprintf("%s:%d:%d;", s.ID, st.Size(), st.ModTime().UnixNano())
		}
	}
	d.mu.Lock()
	same := stamp == d.stamp && d.sets != nil
	d.mu.Unlock()
	if same {
		return
	}
	sets := map[string][]string{}
	for _, s := range Sources {
		raw, err := os.ReadFile(d.textPath(s.ID))
		if err != nil {
			continue
		}
		var l []string
		for _, line := range strings.Split(string(raw), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				l = append(l, line)
			}
		}
		sort.Strings(l)
		sets[s.ID] = l
	}
	d.mu.Lock()
	d.sets, d.stamp = sets, stamp
	d.mu.Unlock()
}

// Lookup finds why host is flagged: the list it is on and the listed name it
// falls under ("", "" when it is on none of ids).
func (d *DB) Lookup(host string, ids []string) (list, domain string) {
	d.load()
	host = Host(host)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, id := range ids {
		if name := Match(d.sets[id], host); name != "" {
			return id, name
		}
	}
	return "", ""
}

// Match finds the name in the sorted list host falls under (itself or a
// parent domain), "" when none.
func Match(sorted []string, host string) string {
	for h := host; h != ""; {
		i := sort.SearchStrings(sorted, h)
		if i < len(sorted) && sorted[i] == h {
			return h
		}
		dot := strings.IndexByte(h, '.')
		if dot < 0 {
			break
		}
		h = h[dot+1:]
		if !strings.Contains(h, ".") {
			break // never a bare top-level domain
		}
	}
	return ""
}

// Host is a host name without port, trailing dot or capitals.
func Host(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(h, ".")
}
