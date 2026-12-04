package server

// Users from another panel (Backups → "Users from another panel"): the owner
// uploads the old panel's backup and sees what is in it, then brings the
// users in, with the links they already have kept working.

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/cdn"
	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/migrate"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// pendingImport is a backup read and shown, waiting for the owner's go.
type pendingImport struct {
	b    *migrate.Backup
	file string
	at   time.Time
}

const pendingFor = time.Hour

func (s *Server) keepPending(b *migrate.Backup, file string) string {
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	if s.old.pending == nil {
		s.old.pending = map[string]*pendingImport{}
	}
	for id, p := range s.old.pending {
		if time.Since(p.at) > pendingFor {
			delete(s.old.pending, id)
		}
	}
	for len(s.old.pending) >= 4 { // the oldest goes
		var oldest string
		for id, p := range s.old.pending {
			if oldest == "" || p.at.Before(s.old.pending[oldest].at) {
				oldest = id
			}
		}
		delete(s.old.pending, oldest)
	}
	id := util.RandomString(20)
	s.old.pending[id] = &pendingImport{b: b, file: file, at: time.Now()}
	return id
}

func (s *Server) takePending(id string, remove bool) *pendingImport {
	s.old.mu.Lock()
	defer s.old.mu.Unlock()
	p := s.old.pending[id]
	if p == nil || time.Since(p.at) > pendingFor {
		return nil
	}
	if remove {
		delete(s.old.pending, id)
	}
	return p
}

// ---------------------------------------------------------------- the views

type migrateSample struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	DataLimit int64  `json:"dataLimit"`
	Used      int64  `json:"used"`
	ExpireAt  int64  `json:"expireAt"`
	Days      int    `json:"days"`
	Link      bool   `json:"link"`
	Clash     bool   `json:"clash"` // a Dunvex user has the name
}

type hostCheck struct {
	Name  string   `json:"name"`
	DNS   string   `json:"dns"` // here, cdn (behind Cloudflare), elsewhere, none, unknown
	Addrs []string `json:"addrs,omitempty"`
	Cert  bool     `json:"cert"`  // this server's certificate covers it now
	Known bool     `json:"known"` // it is on the Domains page
}

type routeView struct {
	migrate.Route
	Checks  []hostCheck `json:"checks"`
	State   string      `json:"state"`             // panel, own, front, ready (opens on import), or "" with a problem
	Problem string      `json:"problem,omitempty"` // in English
	Why     string      `json:"why,omitempty"`     // the problem's code (see portProblem)
	By      string      `json:"by,omitempty"`      // the protocol that holds the port
}

type migratePreview struct {
	ID       string            `json:"id"`
	Panel    string            `json:"panel"`
	Title    string            `json:"title"`
	File     string            `json:"file"`
	Users    int               `json:"users"`
	Enabled  int               `json:"enabled"`
	WithLink int               `json:"withLink"`
	Limited  int               `json:"limited"`
	Expiring int               `json:"expiring"`
	Waiting  int               `json:"waiting"`
	Used     int64             `json:"used"`
	Skipped  int               `json:"skipped"`
	Clashes  int               `json:"clashes"`
	Sample   []migrateSample   `json:"sample"`
	Routes   []routeView       `json:"routes"`
	Examples []migrate.Example `json:"examples"`
	Warnings []string          `json:"warnings"`
	CertMode string            `json:"certMode"`
	ServerIP string            `json:"serverIp"`
}

// serverIPs are the addresses this server is reached at.
func (s *Server) serverIPs() map[string]bool {
	out := map[string]bool{}
	if s.Sys != nil {
		if ip := s.Sys.PublicIP(); ip != "" {
			out[ip] = true
		}
	}
	if h := strings.TrimSpace(s.St.GetSetting("host", "")); net.ParseIP(h) != nil {
		out[h] = true
	}
	if ifs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() && !n.IP.IsPrivate() {
				out[n.IP.String()] = true
			}
		}
	}
	return out
}

// checkHosts looks the old links' names up, all at once.
func (s *Server) checkHosts(ctx context.Context, names []string) map[string]hostCheck {
	ips := s.serverIPs()
	cert, _ := s.CertPaths()
	info := s.certInfo(cert)
	list := domains.Load(s.St)
	out := map[string]hostCheck{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range names {
		if _, done := out[n]; done {
			continue
		}
		out[n] = hostCheck{Name: n}
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			c := hostCheck{Name: n, DNS: "unknown", Known: list.Find(n) != nil, Cert: info != nil && !info.SelfSigned && info.Covers(n)}
			if ip := net.ParseIP(n); ip != nil {
				c.DNS, c.Addrs = "none", []string{n}
				if ips[ip.String()] {
					c.DNS = "here"
				}
			} else {
				lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
				addrs, err := net.DefaultResolver.LookupIPAddr(lctx, n)
				cancel()
				switch {
				case err != nil && strings.Contains(err.Error(), "no such host"):
					c.DNS = "none"
				case err == nil && len(addrs) > 0:
					c.DNS = "elsewhere"
					here, cf := false, true
					for _, a := range addrs {
						c.Addrs = append(c.Addrs, a.IP.String())
						if ips[a.IP.String()] {
							here = true
						}
						if !cdn.IsCloudflare(a.IP) {
							cf = false
						}
					}
					switch {
					case here:
						c.DNS = "here"
					case cf:
						c.DNS = "cdn"
					}
				}
			}
			mu.Lock()
			out[n] = c
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return out
}

func (s *Server) routeViews(ctx context.Context, routes []migrate.Route, live bool) []routeView {
	var names []string
	for _, rt := range routes {
		names = append(names, rt.Hosts...)
	}
	checks := s.checkHosts(ctx, names)
	out := make([]routeView, 0, len(routes))
	for _, rt := range routes {
		v := routeView{Route: rt, Checks: []hostCheck{}}
		for _, h := range rt.Hosts {
			v.Checks = append(v.Checks, checks[h])
		}
		state, p := s.oldPortState(rt.Port, rt.Scheme)
		if state == "" && p.Why == "" {
			if live {
				p.Why = "closed"
			} else if name := s.tcpInboundOn(rt.Port); name != "" {
				p = portProblem{Why: "inbound", By: name}
			} else if _, mine := s.oldLinkPorts()[rt.Port]; !mine && !util.FreePort(rt.Port) {
				p.Why = "busy"
			} else {
				state = "ready"
			}
		}
		v.State, v.Problem, v.Why, v.By = state, p.Text(rt.Port), p.Why, p.By
		out = append(out, v)
	}
	return out
}

// importName is the Dunvex name of a user named name in the old panel.
func importName(name, key string, n int) string {
	v := util.SanitizeName(name)
	if len(v) > 48 {
		v = v[:48]
	}
	if v == "" {
		k := util.SanitizeName(key)
		if len(k) > 8 {
			k = k[:8]
		}
		if k == "" {
			k = strconv.Itoa(n + 1)
		}
		v = "user-" + k
	}
	return v
}

func (s *Server) previewOf(r *http.Request, id string, p *pendingImport, examples []migrate.Example) migratePreview {
	b := p.b
	v := migratePreview{ID: id, Panel: b.Panel, Title: migrate.Title(b.Panel), File: p.file, Users: len(b.Users), Skipped: b.Skipped,
		Warnings: b.Warnings, Examples: examples, Sample: []migrateSample{}, CertMode: s.St.GetSetting("cert_mode", "self")}
	if v.Examples == nil {
		v.Examples = []migrate.Example{}
	}
	if s.Sys != nil {
		v.ServerIP = s.Sys.PublicIP()
	}
	have := map[string]bool{}
	if users, err := s.St.Users(); err == nil {
		for _, u := range users {
			have[strings.ToLower(u.Name)] = true
		}
	}
	for i, u := range b.Users {
		clash := have[strings.ToLower(importName(u.Name, u.Key, i))]
		if u.Enabled {
			v.Enabled++
		}
		if u.Key != "" {
			v.WithLink++
		}
		if u.DataLimit > 0 {
			v.Limited++
		}
		if u.ExpireAt > 0 {
			v.Expiring++
		}
		if u.DurationDays > 0 && u.ExpireAt == 0 {
			v.Waiting++
		}
		if clash {
			v.Clashes++
		}
		v.Used += u.Used
		if len(v.Sample) < 8 {
			v.Sample = append(v.Sample, migrateSample{Name: u.Name, Enabled: u.Enabled, DataLimit: u.DataLimit, Used: u.Used,
				ExpireAt: u.ExpireAt, Days: u.DurationDays, Link: u.Key != "", Clash: clash})
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	v.Routes = s.routeViews(ctx, b.Routes, false)
	return v
}

// ---------------------------------------------------------------- the API

// readMigration reads an uploaded backup and shows what is in it.
func (s *Server) readMigration(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "upload the old panel's backup file")
		return
	}
	defer f.Close()
	tmp, err := os.CreateTemp("", "dunvex-upload-*")
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, f)
	tmp.Close()
	if err != nil {
		fail(w, 400, "the upload did not finish")
		return
	}
	b, err := migrate.Read(tmp.Name())
	if err != nil {
		code := 400
		if errors.Is(err, migrate.ErrDunvex) {
			code = 409
		}
		fail(w, code, err.Error())
		return
	}
	var examples []migrate.Example
	for i, l := range strings.Split(r.FormValue("links"), "\n") {
		if l = strings.TrimSpace(l); l != "" && i < 20 {
			examples = append(examples, b.ApplyLink(l))
		}
	}
	p := &pendingImport{b: b, file: hdr.Filename}
	id := s.keepPending(b, hdr.Filename)
	writeJSON(w, 200, s.previewOf(r, id, p, examples))
}

// importMigration brings the users of a backup that was read in.
func (s *Server) importMigration(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"id"`
		OnClash string `json:"onClash"` // link (default), rename, skip
		Domains bool   `json:"domains"` // add the old links' names to Domains, with a certificate
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	p := s.takePending(in.ID, false)
	if p == nil {
		fail(w, 404, "the upload expired: choose the file again")
		return
	}
	b := p.b
	users, err := s.St.Users()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	byName := map[string]*store.User{}
	uuids := map[string]bool{}
	for _, u := range users {
		byName[strings.ToLower(u.Name)] = u
		uuids[strings.ToLower(u.UUID)] = true
	}
	taken := func(name string) bool { return byName[strings.ToLower(name)] != nil }
	unique := func(name string) string {
		for i := 2; ; i++ {
			c := name + "-" + strconv.Itoa(i)
			if !taken(c) {
				return c
			}
		}
	}

	src := s.sourceFor(b)
	now := time.Now().Unix()
	tag := migrate.Title(b.Panel)
	if b.Panel == migrate.Hiddify {
		tag = "Hiddify"
	}
	var items []store.Imported
	created, linked, skipped, renamed := 0, 0, 0, 0
	fresh := map[string]bool{} // names this import gave
	for i, mu := range b.Users {
		name := importName(mu.Name, mu.Key, i)
		if fresh[strings.ToLower(name)] {
			name = unique(name) // two users of the backup with one name
			renamed++
		}
		if ex := byName[strings.ToLower(name)]; ex != nil {
			switch in.OnClash {
			case "skip":
				skipped++
				continue
			case "rename":
				name = unique(name)
				renamed++
			default: // the Dunvex user keeps everything; the old link opens it
				if mu.Key != "" {
					items = append(items, store.Imported{User: ex, Alias: mu.Key, Since: mu.Since, Existing: true})
				}
				linked++
				continue
			}
		}
		u := s.newUser(name)
		u.WGIndex = 0 // numbered in the import's transaction
		if id := strings.ToLower(mu.UUID); id != "" && !uuids[id] {
			u.UUID = id
		}
		uuids[strings.ToLower(u.UUID)] = true
		u.Enabled, u.DataLimit, u.ExpireAt, u.DurationDays, u.IPLimit = mu.Enabled, mu.DataLimit, mu.ExpireAt, mu.DurationDays, mu.IPLimit
		u.ResetPeriod = mu.ResetPeriod
		if u.ResetPeriod == "" {
			u.ResetPeriod = "none"
		}
		u.UsedDown, u.LifetimeUsed = mu.Used, mu.Used
		u.LastResetAt = now // a reset period starts now, so the usage brought along is not cleared at once
		u.CreatedAt = mu.CreatedAt
		if u.CreatedAt <= 0 || u.CreatedAt > now {
			u.CreatedAt = now
		}
		note := mu.Note
		if name != mu.Name && mu.Name != "" {
			note = strings.TrimSpace(note + " · " + tag + ": " + mu.Name)
			note = strings.TrimPrefix(note, "· ")
		}
		if len([]rune(note)) > 500 {
			note = string([]rune(note)[:500])
		}
		u.Note = note
		u.Tags = []string{tag}
		byName[strings.ToLower(name)] = u
		fresh[strings.ToLower(name)] = true
		items = append(items, store.Imported{User: u, Alias: mu.Key, Since: mu.Since})
		created++
	}
	if err := s.St.ImportUsers(src.ID, items); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.takePending(in.ID, true)
	src.Users += created + linked
	if src.File == "" || created > 0 {
		src.File = p.file
	}
	list := s.oldSources()
	next := make([]oldSource, 0, len(list)+1)
	replaced := false
	for _, o := range list {
		if o.ID == src.ID {
			next = append(next, src)
			replaced = true
			continue
		}
		next = append(next, o)
	}
	if !replaced && len(src.Routes) > 0 {
		next = append(next, src)
	}
	if err := s.saveOldSources(next); err != nil {
		fail(w, 500, err.Error())
		return
	}
	certNote := ""
	if in.Domains {
		certNote = s.addOldDomains(src)
	}
	if s.Mgr != nil {
		s.Mgr.RequestApply()
	}
	s.ApplyOldLinks()
	s.St.Log("users", "%s brought %d users from %s (%s): %d new, %d joined to users already here, %d left out",
		adminOf(r).Username, created+linked, migrate.Title(b.Panel), p.file, created, linked, skipped)
	writeJSON(w, 200, map[string]any{"created": created, "linked": linked, "skipped": skipped, "renamed": renamed, "certificate": certNote})
}

// sourceFor is the source a backup's users join: the one an earlier import
// of the same panel made (its links again), else a new one.
func (s *Server) sourceFor(b *migrate.Backup) oldSource {
	for _, o := range s.oldSources() {
		if o.Panel != b.Panel || (b.Panel == migrate.Marzban && o.Secret != b.Secret) {
			continue
		}
		same := false
		for _, a := range o.Routes {
			for _, c := range b.Routes {
				if a.Path == c.Path && a.Port == c.Port {
					same = true
				}
			}
		}
		if !same {
			continue
		}
		// the routes of both, without repeats
		for _, c := range b.Routes {
			dup := false
			for i := range o.Routes {
				a := &o.Routes[i]
				if a.Path == c.Path && a.Port == c.Port && a.Scheme == c.Scheme && a.Format == c.Format {
					a.Hosts = mergeHosts(a.Hosts, c.Hosts)
					dup = true
				}
			}
			if !dup {
				o.Routes = append(o.Routes, c)
			}
		}
		return o
	}
	return oldSource{ID: "src-" + util.RandomLower(10), Panel: b.Panel, Routes: b.Routes, Secret: b.Secret, Added: time.Now().Unix()}
}

func mergeHosts(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, h := range append(append([]string{}, a...), b...) {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// addOldDomains puts the names of a source's https links on the Domains page
// (kept for old links only), so the panel's certificate covers them; it says
// what stands in the way, if anything.
func (s *Server) addOldDomains(src oldSource) string {
	l := domains.Load(s.St)
	added := 0
	for _, rt := range src.Routes {
		if rt.Scheme != "https" {
			continue
		}
		for _, h := range rt.Hosts {
			if net.ParseIP(h) != nil || l.Find(h) != nil || !cdn.IsHostname(h) {
				continue
			}
			l.Domains = append(l.Domains, domains.Domain{Name: h, Role: domains.Sub, Cert: true, Old: true,
				Note: "Old links of " + migrate.Title(src.Panel)})
			added++
		}
	}
	if added == 0 {
		return ""
	}
	mode := s.St.GetSetting("cert_mode", "self")
	if mode == "custom" {
		if _, err := domains.Save(s.St, l); err != nil {
			return err.Error()
		}
		s.afterDomains()
		return "custom"
	}
	if mode == "self" {
		s.St.SetSetting("cert_mode", "acme")
	}
	if _, err := domains.Save(s.St, l); err != nil {
		return err.Error()
	}
	s.afterDomains()
	return ""
}

// oldSourceView is a source as the owner sees it (no signing key).
type oldSourceView struct {
	ID     string      `json:"id"`
	Panel  string      `json:"panel"`
	Title  string      `json:"title"`
	File   string      `json:"file"`
	Added  int64       `json:"added"`
	Users  int         `json:"users"`
	Links  int         `json:"links"` // old links kept
	Routes []routeView `json:"routes"`
}

func (s *Server) getMigrations(w http.ResponseWriter, r *http.Request) {
	counts := s.St.AliasCounts()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	out := []oldSourceView{}
	for _, src := range s.oldSources() {
		out = append(out, oldSourceView{ID: src.ID, Panel: src.Panel, Title: migrate.Title(src.Panel), File: src.File, Added: src.Added,
			Users: src.Users, Links: counts[src.ID], Routes: s.routeViews(ctx, src.Routes, true)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added > out[j].Added })
	ip := ""
	if s.Sys != nil {
		ip = s.Sys.PublicIP()
	}
	writeJSON(w, 200, map[string]any{"sources": out, "serverIp": ip})
}

// deleteMigration stops a source's old links (its users stay).
func (s *Server) deleteMigration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list := s.oldSources()
	next := make([]oldSource, 0, len(list))
	var gone *oldSource
	for i := range list {
		if list[i].ID == id {
			gone = &list[i]
			continue
		}
		next = append(next, list[i])
	}
	if gone == nil {
		fail(w, 404, "not found")
		return
	}
	if err := s.St.DeleteAliases(id); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := s.saveOldSources(next); err != nil {
		fail(w, 500, err.Error())
		return
	}
	// the names kept only for these links leave the Domains page
	still := map[string]bool{}
	for _, o := range next {
		for _, rt := range o.Routes {
			for _, h := range rt.Hosts {
				still[h] = true
			}
		}
	}
	l := domains.Load(s.St)
	kept := l.Domains[:0:0]
	removed := false
	for _, d := range l.Domains {
		if d.Old && !still[d.Name] {
			removed = true
			continue
		}
		kept = append(kept, d)
	}
	if removed {
		l.Domains = kept
		if _, err := domains.Save(s.St, l); err == nil {
			s.afterDomains()
		}
	}
	s.ApplyOldLinks()
	s.St.Log("users", "%s stopped the old links of %s (%s)", adminOf(r).Username, migrate.Title(gone.Panel), gone.File)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
