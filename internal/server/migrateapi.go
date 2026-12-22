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
	"slices"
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
	As        string `json:"as"` // the Dunvex name
	Enabled   bool   `json:"enabled"`
	DataLimit int64  `json:"dataLimit"`
	Used      int64  `json:"used"`
	ExpireAt  int64  `json:"expireAt"`
	Days      int    `json:"days"`
	Link      bool   `json:"link"`
	Clash     bool   `json:"clash"` // may be the Dunvex user As: the owner says
	Here      bool   `json:"here"`  // is in Dunvex already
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
	Clashes  int               `json:"clashes"` // may be a Dunvex user, by the name or an earlier answer: the owner says
	Here     int               `json:"here"`    // in Dunvex already, from an earlier import
	Renamed  int               `json:"renamed"` // new users who get another name
	Left     []migrate.Left    `json:"left"`    // what stays behind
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
	out := map[string]hostCheck{} // written by every lookup, so only under mu
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range slices.Compact(slices.Sorted(slices.Values(names))) {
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

// ---------------------------------------------------------------- who is who

// importName is the Dunvex name of a user named name in the old panel.
func importName(name, key string, n int) string {
	if v := migrate.Latin(name); v != "" {
		return v
	}
	k := util.SanitizeName(key)
	if len(k) > 8 {
		k = k[:8]
	}
	if k == "" {
		k = strconv.Itoa(n + 1)
	}
	return "user-" + k
}

// What a user of the backup is to Dunvex.
const (
	isNew  = "new"
	isHere = "here"  // an earlier import brought them, or their UUID is here
	isSame = "clash" // a user here may be them: the owner says whether they are one person
)

type incoming struct {
	migrate.User
	as   string      // the name they get in Dunvex
	what string      // isNew, isHere or isSame
	user *store.User // the one here, for isHere and isSame
	sure bool        // more than their link says who they are: that may open who the owner said
	lost bool        // their old link opens somebody else here, and goes on doing so (no Key)
}

// whoIsWho finds every user of a backup in Dunvex, or a free name for them
// (rename: for those the owner would be asked about, too). An old link must
// never open somebody else's account, so two users are taken for one only by
// the link itself, by the UUID, or by what they had in the old panel (their
// marks). About others the owner is asked: who was joined by an answer before,
// which can be another one once their old link is closed, whose name v1.45 wrote
// into the note of a user here, and who has the very same name as one. A name
// that had to be put in Latin letters proves nothing, nor does one that two
// people of the backup have.
func (s *Server) whoIsWho(b *migrate.Backup, src oldSource, rename bool) ([]incoming, error) {
	users, err := s.St.Users()
	if err != nil {
		return nil, err
	}
	links, err := s.St.SourceAliases(src.ID)
	if err != nil {
		return nil, err
	}
	marks, err := s.St.SourceAliases(store.Marks)
	if err != nil {
		return nil, err
	}
	joined, err := s.St.SourceAliases(store.Joined)
	if err != nil {
		return nil, err
	}
	type link struct {
		key  string
		user int64
	}
	open := map[link]bool{} // wherever they come in, which another backup of the panel may not say
	for _, o := range s.oldSources() {
		if o.Panel == b.Panel {
			list, err := s.St.SourceAliases(o.ID)
			if err != nil {
				return nil, err
			}
			for key, user := range list {
				open[link{key, user}] = true
			}
		}
	}
	shared := map[string]int{} // how many users of the backup have a UUID or a mark
	called := map[string]int{} // how many have a name
	for _, u := range b.Users {
		shared[strings.ToLower(u.UUID)]++
		called[strings.TrimSpace(u.Name)]++
		for _, m := range u.Marks {
			shared[m]++
		}
	}
	byID, byUUID, byName := map[int64]*store.User{}, map[string]*store.User{}, map[string]*store.User{}
	byNote := map[string][]*store.User{}
	for _, u := range users {
		byID[u.ID], byUUID[strings.ToLower(u.UUID)], byName[strings.ToLower(u.Name)] = u, u, u
		for _, name := range oldNames(u.Note, b.Panel) {
			if called[name] > 0 {
				byNote[name] = append(byNote[name], u)
				break
			}
		}
	}

	out := make([]incoming, len(b.Users))
	asWritten := make([]bool, len(b.Users))
	named := map[string]int{}       // how many users of the backup have a name that stays as it was written
	known := map[*store.User]bool{} // the users here who are one of the backup's, or may be
	for i, u := range b.Users {
		in := incoming{User: u, as: importName(u.Name, u.Key, i), what: isNew}
		if in.as == strings.ReplaceAll(strings.TrimSpace(u.Name), " ", "_") {
			asWritten[i] = true
			named[strings.ToLower(in.as)]++
		}
		if !src.opens() {
			in.Key = ""
		}
		in.Marks = slices.DeleteFunc(slices.Clone(u.Marks), func(m string) bool { return shared[m] > 1 })
		if h := byID[links[in.Key]]; h != nil && onlyTheirs(b, in.Key) {
			in.user = h
		}
		proof := func(h *store.User) {
			if h != nil && (in.user == nil || in.user == h) {
				in.user, in.sure = h, true
			}
		}
		if id := strings.ToLower(u.UUID); id != "" && shared[id] == 1 {
			proof(byUUID[id])
		}
		for _, m := range in.Marks {
			proof(byID[marks[m]])
		}
		for _, m := range in.Marks { // what the owner said holds as long as their old link is open
			if h := byID[joined[m]]; h != nil && in.user == nil && open[link{u.Key, h.ID}] {
				in.user = h
			}
		}
		if in.user != nil {
			in.what, known[in.user] = isHere, true
		}
		out[i] = in
	}
	ask := func(in *incoming, h *store.User) {
		if h != nil && in.what == isNew && !rename && !known[h] {
			in.what, in.user, known[h] = isSame, h, true
		}
	}
	for i := range out {
		for _, m := range out[i].Marks {
			ask(&out[i], byID[joined[m]])
		}
	}
	// v1.45 kept no marks, but the UUID and the link: who has one of those and
	// was not found by it is somebody else. If two had the same link, though,
	// it went to who came last, and the other one was left without
	linked := map[int64]bool{}
	for _, id := range links {
		linked[id] = true
	}
	for i := range out {
		in := &out[i]
		name := strings.TrimSpace(in.Name)
		if in.UUID != "" || called[name] > 1 {
			continue
		}
		for _, h := range byNote[name] {
			if to := links[in.Key]; in.Key == "" || to == h.ID || to != 0 && !linked[h.ID] {
				ask(in, h)
			}
		}
	}
	for i := range out {
		if name := strings.ToLower(out[i].as); asWritten[i] && named[name] == 1 {
			ask(&out[i], byName[name])
		}
	}
	given := map[string]bool{} // the links of those before in the backup
	for i := range out {
		in := &out[i]
		if in.user != nil {
			in.as = in.user.Name
		}
		if h := byID[links[in.Key]]; given[in.Key] || h != nil && h != in.user {
			in.Key, in.lost = "", true
		}
		if in.Key != "" {
			given[in.Key] = true
		}
	}
	// names for the new ones: who keeps the name they had chooses first
	taken := map[string]bool{}
	for n := range byName {
		taken[n] = true
	}
	for _, keeps := range []bool{true, false} {
		for i := range out {
			in := &out[i]
			if in.what != isNew || asWritten[i] != keeps {
				continue
			}
			for base, n := in.as, 2; taken[strings.ToLower(in.as)]; n++ {
				in.as = base + "-" + strconv.Itoa(n)
			}
			taken[strings.ToLower(in.as)] = true
		}
	}
	return out, nil
}

// onlyTheirs says whether a user of the backup with this key in their link is
// sure to be the one an earlier backup gave the same link. Marzban's key is a
// name, which counts because the source is known by its signing key; Hiddify's
// is a UUID and 3X-UI's is 16 random characters. What is shorter was typed in
// by hand, and 3X-UI panels that kept its port and path look like one.
func onlyTheirs(b *migrate.Backup, key string) bool { return b.Secret != "" || len(key) >= 16 }

// opens says whether the source's links can open anybody: where they come in must
// be known and, for Marzban, the key they are signed with.
func (o oldSource) opens() bool {
	return len(o.Routes) > 0 && (o.Panel != migrate.Marzban || o.Secret != "")
}

// oldNames are what v1.45 may have said in a user's note that they were called
// in the old panel, the longest first: it wrote "3X-UI: name" at the end, and
// the owner may have gone on after it.
func oldNames(note, panel string) (names []string) {
	tag := migrate.Title(panel) + ": "
	at := strings.LastIndex(note, tag)
	if at < 0 {
		return nil
	}
	for rest := note[at+len(tag):]; ; rest = rest[:at] {
		names = append(names, strings.TrimSpace(rest))
		if at = max(strings.LastIndex(rest, " · "), strings.LastIndex(rest, "\n")); at < 0 {
			return names
		}
	}
}

// leftBehind is what of a backup does not come over, with the old links lost.
func leftBehind(b *migrate.Backup, lost int) []migrate.Left {
	if lost == 0 {
		return b.Left
	}
	return append([]migrate.Left{{Code: "taken", N: lost}}, b.Left...)
}

func (s *Server) previewOf(r *http.Request, id string, p *pendingImport, examples []migrate.Example) (migratePreview, error) {
	b := p.b
	v := migratePreview{ID: id, Panel: b.Panel, Title: migrate.Title(b.Panel), File: p.file, Users: len(b.Users), Skipped: b.Skipped,
		Warnings: b.Warnings, Examples: examples, Sample: []migrateSample{}, CertMode: s.St.GetSetting("cert_mode", "self")}
	if v.Examples == nil {
		v.Examples = []migrate.Example{}
	}
	if s.Sys != nil {
		v.ServerIP = s.Sys.PublicIP()
	}
	who, err := s.whoIsWho(b, s.sourceFor(b), false)
	if err != nil {
		return v, err
	}
	lost := 0
	for _, u := range who {
		if u.lost {
			lost++
		}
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
		switch {
		case u.what == isSame:
			v.Clashes++
		case u.what == isHere:
			v.Here++
		case u.as != u.Name:
			v.Renamed++
		}
		v.Used += u.Used
		if len(v.Sample) < 8 {
			v.Sample = append(v.Sample, migrateSample{Name: u.Name, As: u.as, Enabled: u.Enabled, DataLimit: u.DataLimit, Used: u.Used,
				ExpireAt: u.ExpireAt, Days: u.DurationDays, Link: u.Key != "", Clash: u.what == isSame, Here: u.what == isHere})
		}
	}
	v.Left = leftBehind(b, lost)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	v.Routes = s.routeViews(ctx, b.Routes, false)
	return v, nil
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
	v, err := s.previewOf(r, id, p, examples)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, v)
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
	s.old.change.Lock()
	defer s.old.change.Unlock()
	p := s.takePending(in.ID, false)
	if p == nil {
		fail(w, 404, "the upload expired: choose the file again")
		return
	}
	b := p.b
	src := s.sourceFor(b)
	who, err := s.whoIsWho(b, src, in.OnClash == "rename")
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	users, err := s.St.Users()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	uuids := map[string]bool{}
	for _, u := range users {
		uuids[strings.ToLower(u.UUID)] = true
	}

	now := time.Now().Unix()
	tag := migrate.Title(b.Panel)
	if b.Panel == migrate.Hiddify {
		tag = "Hiddify"
	}
	var items []store.Imported
	created, linked, skipped, renamed, lost := 0, 0, 0, 0, 0
	for _, mu := range who {
		if mu.what == isSame && in.OnClash == "skip" {
			skipped++
			continue
		}
		if mu.lost {
			lost++
		}
		if mu.what != isNew { // the user here keeps everything; the old link opens them
			if mu.Key != "" || len(mu.Marks) > 0 {
				items = append(items, store.Imported{User: mu.user, Alias: mu.Key, Marks: mu.Marks, Since: mu.Since, Existing: true, Joined: !mu.sure})
			}
			linked++
			continue
		}
		u := s.newUser(mu.as)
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
		// the reset is due when it was in the old panel; where that is not
		// known a period starts now, so the usage is not cleared at once
		u.LastResetAt = mu.LastResetAt
		if u.LastResetAt <= 0 || u.LastResetAt > now {
			u.LastResetAt = now
		}
		u.CreatedAt = mu.CreatedAt
		if u.CreatedAt <= 0 || u.CreatedAt > now {
			u.CreatedAt = now
		}
		u.Note = mu.Note
		if mu.as != mu.Name {
			renamed++
			if mu.Name != "" { // the name people know them by
				u.Note = strings.TrimSuffix(mu.Name+" · "+mu.Note, " · ")
			}
		}
		if r := []rune(u.Note); len(r) > 500 {
			u.Note = string(r[:500])
		}
		u.Tags = []string{tag}
		items = append(items, store.Imported{User: u, Alias: mu.Key, Marks: mu.Marks, Since: mu.Since})
		created++
	}
	// the old panel's users: these, and whoever else an earlier backup of it
	// gave an old link (the same backup twice is not twice the users)
	src.Users = created + linked
	given := map[string]bool{}
	for _, it := range items {
		given[it.Alias] = true
	}
	links, err := s.St.SourceAliases(src.ID)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for key := range links {
		if !given[key] {
			src.Users++
		}
	}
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
	if err := s.St.ImportUsers(src.ID, items, oldLinksValue(next)); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.keepOldSources(next)
	s.takePending(in.ID, true)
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
	writeJSON(w, 200, map[string]any{"created": created, "linked": linked, "skipped": skipped, "renamed": renamed, "certificate": certNote,
		"left": leftBehind(b, lost)})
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
		// the routes of both, without repeats (in a copy: the list is in use)
		o.Routes = slices.Clone(o.Routes)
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
	s.old.change.Lock()
	defer s.old.change.Unlock()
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
