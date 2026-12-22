package server

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/migrate"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// People who came in with Dunvex 1.45, when their old panel's backup comes
// again. It kept their UUIDs and link ids, and in the note the name of who had
// to be called something else, but nothing says which link it gave to somebody
// who was here before.

// bringWithV145 is what v1.45.1 made of a backup: a user for everybody, or the
// one of the same name (onClash "link"), and the link ids, which it kept also
// when no link came in anywhere. It returns who everybody is here (nil = left out).
func bringWithV145(t *testing.T, srv *Server, file, onClash string) []*store.User {
	t.Helper()
	b, err := migrate.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	all, err := srv.St.Users()
	if err != nil {
		t.Fatal(err)
	}
	byName, uuids, fresh := map[string]*store.User{}, map[string]bool{}, map[string]bool{}
	for _, u := range all {
		byName[strings.ToLower(u.Name)], uuids[strings.ToLower(u.UUID)] = u, true
	}
	free := func(name string) string {
		for n := 2; ; n++ {
			if c := name + "-" + strconv.Itoa(n); byName[strings.ToLower(c)] == nil {
				return c
			}
		}
	}
	src, tag := srv.sourceFor(b), strings.TrimSuffix(migrate.Title(b.Panel), " Manager")
	came := make([]*store.User, len(b.Users))
	for i, mu := range b.Users {
		name := util.SanitizeName(mu.Name)
		if name = name[:min(len(name), 48)]; name == "" {
			key := util.SanitizeName(mu.Key)
			if key = key[:min(len(key), 8)]; key == "" {
				key = strconv.Itoa(i + 1)
			}
			name = "user-" + key
		}
		if fresh[strings.ToLower(name)] {
			name = free(name)
		}
		u := byName[strings.ToLower(name)]
		if u != nil && onClash == "skip" {
			continue
		}
		if u != nil && onClash == "rename" {
			name, u = free(name), nil
		}
		if u == nil {
			u = srv.newUser(name)
			if id := strings.ToLower(mu.UUID); id != "" && !uuids[id] {
				u.UUID = id
			}
			u.DataLimit, u.Note, u.Tags = mu.DataLimit, mu.Note, []string{tag}
			if name != mu.Name && mu.Name != "" {
				u.Note = strings.TrimPrefix(strings.TrimSpace(mu.Note+" · "+tag+": "+mu.Name), "· ")
			}
			if err := srv.St.CreateUser(u); err != nil {
				t.Fatal(err)
			}
			byName[strings.ToLower(name)], uuids[strings.ToLower(u.UUID)], fresh[strings.ToLower(name)] = u, true, true
		}
		if came[i] = u; mu.Key != "" {
			if _, err := srv.St.DB.Exec(`INSERT INTO sub_aliases(source,alias,user_id,since) VALUES(?,?,?,?)
				ON CONFLICT (source, alias) DO UPDATE SET user_id=excluded.user_id`, src.ID, mu.Key, u.ID, mu.Since); err != nil {
				t.Fatal(err)
			}
		}
	}
	list, listed := []oldSource{}, false
	for _, o := range srv.oldSources() {
		if o.ID == src.ID {
			o, listed = src, true
		}
		list = append(list, o)
	}
	if !listed && len(src.Routes) > 0 {
		list = append(list, src)
	}
	if err := srv.saveOldSources(list); err != nil {
		t.Fatal(err)
	}
	return came
}

// closeWithV145 closes the old links as v1.45.1 did: it forgot whose they were.
func closeWithV145(t *testing.T, srv *Server) {
	t.Helper()
	for _, o := range srv.oldSources() {
		if _, err := srv.St.DB.Exec(`DELETE FROM sub_aliases WHERE source=?`, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.saveOldSources(nil); err != nil {
		t.Fatal(err)
	}
}

// opensFor is who an old link opens, by the data limit, which tells who it is (0
// = nobody). path says at which address, when two have the same key.
func opensFor(t *testing.T, srv *Server, path, key string) int {
	t.Helper()
	for _, src := range srv.oldSources() {
		if u, _, err := srv.St.UserByAlias(src.ID, key); err == nil && (path == "" || src.Routes[0].Path == path) {
			return int(u.DataLimit >> 30)
		}
	}
	return 0
}

const otherPort = `,('subPort','2097')`

// Closing the old links and giving the same file again is how an answer is
// changed; panels are moved to another port, and turn their subscriptions off
// and on. None of it makes a second account for somebody v1.45 brought in, nor
// does a new password or UUID, as long as the link id 3X-UI made is the same.
func TestPeopleOfAnOldImportAreKnownAgain(t *testing.T) {
	const id = "k3v9x2m1q8w7e5r" // 16 characters with the number
	xui := func(settings string, n int) func(*testing.T) string {
		client := func(i int, field, email string, secret func(int) string) map[string]any {
			return map[string]any{field: secret(n + i), "email": email, "subId": id + strconv.Itoa(i), "totalGB": i << 30, "enable": true}
		}
		return func(t *testing.T) string {
			return xuiPanel(t, settings,
				xuiInbound{"t", "trojan", []map[string]any{client(1, "password", "علی", passwordOf), client(2, "password", "مریم", passwordOf),
					client(3, "password", "sara@shop", passwordOf), client(4, "password", "plain", passwordOf)}},
				xuiInbound{"v", "vless", []map[string]any{client(5, "id", "کیان", uuidOf)}})
		}
	}
	shadowsocks := func(t *testing.T) string {
		return xuiBackup(t, "shadowsocks", "password", panelA,
			oldUser{"علی", id + "1", passwordOf(1), 1}, oldUser{"رضا", id + "2", passwordOf(2), 2}, oldUser{"mina@shop", id + "3", passwordOf(3), 3})
	}
	marzban := func(t *testing.T) string {
		return marzbanFile(t, oldUser{"sara@shop", "", "", 1}, oldUser{"mina", "", "", 2})
	}
	keys := []string{id + "1", id + "2", id + "3", id + "4", id + "5"}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		then, now       func(*testing.T) string
		closed, newKeys bool
		keys            []string // whose links open at the end; the first is of who has 1 GB
	}{
		"the links closed":                                  {xui(panelA, 0), xui(panelA, 0), true, false, keys},
		"the links closed, and new secrets there":           {xui(panelA, 0), xui(panelA, 10), true, false, keys},
		"the links closed, subscriptions off now":           {xui(panelA, 0), xui(panelA+subsOff, 0), true, false, nil},
		"another port now":                                  {xui(panelA, 0), xui(panelA+otherPort, 0), false, false, keys},
		"another port now, and new secrets there":           {xui(panelA, 0), xui(panelA+otherPort, 10), false, false, keys},
		"another port now, and new keys here":               {xui(panelA, 0), xui(panelA+otherPort, 0), false, true, keys},
		"subscriptions off then, on now":                    {xui(panelA+subsOff, 0), xui(panelA, 0), false, false, keys},
		"subscriptions on then, off now":                    {xui(panelA, 0), xui(panelA+subsOff, 0), false, false, keys},
		"subscriptions on then, off now, new secrets there": {xui(panelA, 0), xui(panelA+subsOff, 10), false, false, keys},
		"subscriptions off then and now, new secrets there": {xui(panelA+subsOff, 0), xui(panelA+subsOff, 10), false, false, nil},
		"Shadowsocks, the links closed":                     {shadowsocks, shadowsocks, true, false, keys[:3]},
		"Marzban, the links closed":                         {marzban, marzban, true, false, []string{"sara@shop", "mina"}},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			bringWithV145(t, srv, c.then(t), "")
			people := countUsers(t, st)
			if c.closed {
				owner.closeLinks()
			}
			if c.newKeys {
				all, _ := st.Users()
				for i, u := range all {
					u.UUID = uuidOf(90 + i)
					if err := st.UpdateUser(u); err != nil {
						t.Fatal(err)
					}
				}
			}
			file := c.now(t)
			for _, when := range []string{"the first time", "the same file again"} {
				prev, res := owner.bring(file, "")
				if got, want := figures(prev, "here", "clashes", "renamed"), fmt.Sprintf("here=%d clashes=0 renamed=0", people); got != want {
					t.Errorf("%s: the page says %s, want %s", when, got, want)
				}
				if got, want := figures(res, "created", "linked"), fmt.Sprintf("created=0 linked=%d", people); got != want {
					t.Errorf("%s: %s, want %s", when, got, want)
				}
			}
			for i, key := range c.keys {
				if got := opensFor(t, srv, "", key); got != i+1 {
					t.Errorf("the old link of number %d opens that of number %d", i+1, got)
				}
			}
			// and with the links closed once more, whatever the answer
			owner.closeLinks()
			if _, res := owner.bring(file, "rename"); figures(res, "created") != "created=0" {
				t.Errorf("closed once more: %s", figures(res, "created", "linked"))
			}
			if n := countUsers(t, st); n != people {
				t.Errorf("%d users, want %d", n, people)
			}
		})
	}
}

// marzbanFile is a small Marzban database: its Trojan users have no UUID.
func marzbanFile(t *testing.T, users ...oldUser) string {
	t.Helper()
	stmts := []string{
		`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`, `INSERT INTO jwt VALUES (1,'` + oldSecret + `')`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34), status VARCHAR(8), used_traffic BIGINT, data_limit BIGINT)`,
		`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
	}
	for i, u := range users {
		stmts = append(stmts, fmt.Sprintf(`INSERT INTO users VALUES (%d,'%s','active',0,%d)`, i+1, u.name, u.gb<<30),
			fmt.Sprintf(`INSERT INTO proxies VALUES (%d,%d,'Trojan','{"password":"%s"}')`, i+1, i+1, passwordOf(u.gb)))
	}
	file := filepath.Join(t.TempDir(), "db.sqlite3")
	writeSQLite(t, file, stmts...)
	return file
}

// Two old panels had somebody of the same name each, and v1.45 kept whose link
// was whose: nobody is taken for their namesake, whichever backup comes again.
func TestNamesakesOfAnOldImport(t *testing.T) {
	const idA, idB = "k3v9x2m1q8w7e5r4", "h1d4s7a2f5g8j3k6"
	empty := oneServer(t)
	for _, name := range []string{"mina", "علی"} {
		for where, place := range map[string]string{"at one address": "", "each at its own address": ownPath} {
			a := func(more string) string {
				return xuiBackup(t, "trojan", "password", panelA+more, oldUser{name, idA, passwordOf(11), 11})
			}
			b := func(more string) string {
				return xuiBackup(t, "trojan", "password", panelB+place+more, oldUser{name, idB, passwordOf(21), 21})
			}
			for what, c := range map[string]struct {
				files  []string // "" closes the links
				aOpens int      // the user the link of the first panel's opens then, by the data limit
			}{
				"the first panel, off and then on":    {[]string{a(subsOff), a("")}, 11},
				"the second panel, off, off and on":   {[]string{b(subsOff), b(subsOff), b("")}, 11},
				"both off, closed, and both on again": {[]string{a(subsOff), b(subsOff), "", a(""), b("")}, 11},
				"closed, the first panel first":       {[]string{"", a(""), b("")}, 11},
				"closed, the second panel first":      {[]string{"", b(""), a("")}, 11},
				"closed, the second one off, then on": {[]string{"", b(subsOff), b("")}, 0},
			} {
				t.Run(name+" "+where+", "+what, func(t *testing.T) {
					srv, st, owner := empty(t)
					bringWithV145(t, srv, a(""), "")
					bringWithV145(t, srv, b(""), "rename")
					for i, file := range c.files {
						if file == "" {
							owner.closeLinks()
							continue
						}
						prev, res := owner.bring(file, "")
						if got := figures(prev, "here", "clashes", "renamed") + " " + figures(res, "created", "linked"); got != "here=1 clashes=0 renamed=0 created=0 linked=1" {
							t.Errorf("file %d: %s", i+1, got)
						}
					}
					if a, b := opensFor(t, srv, "", idA), opensFor(t, srv, "", idB); a != c.aOpens || b != 21 {
						t.Errorf("the links open who has %d GB and who has %d, want %d and 21", a, b, c.aOpens)
					}
					if n := countUsers(t, st); n != 2 {
						t.Errorf("%d users, want 2", n)
					}
				})
			}
		}
	}
}

// v1.45 brought in the panel's ali beside the owner's own. Closing the links
// and giving the file again does not make them one.
func TestTheOwnersNamesakeAfterAnOldImport(t *testing.T) {
	const id = "k3v9x2m1q8w7e5r4"
	empty := oneServer(t)
	for _, answer := range []string{"", "rename"} {
		srv, st, owner := empty(t)
		own := srv.newUser("ali")
		own.DataLimit = 50 << 30
		if err := st.CreateUser(own); err != nil {
			t.Fatal(err)
		}
		file := xuiBackup(t, "trojan", "password", panelA, oldUser{"ali", id, passwordOf(11), 11})
		bringWithV145(t, srv, file, "rename")
		owner.closeLinks()
		prev, _ := owner.bring(file, answer)
		if got := figures(prev, "here", "clashes"); got != "here=1 clashes=0" || opensFor(t, srv, "", id) != 11 || countUsers(t, st) != 2 {
			t.Errorf("answer %q: the page says %s, the link opens who has %d GB, %d users", answer, got, opensFor(t, srv, "", id), countUsers(t, st))
		}
	}
}

// Closing the links in v1.45 itself left nothing of whose they were. When two of
// one name came in then, the file says nothing about which of them is meant, and
// the page must not propose either: an old link would open a stranger's account.
func TestNamesakesOfWhomNothingIsLeft(t *testing.T) {
	const idA, idB = "k3v9x2m1q8w7e5r4", "h1d4s7a2f5g8j3k6"
	empty := oneServer(t)
	for what, c := range map[string]struct {
		name      string
		own       bool   // the owner has a user of this name, too
		a, b, new string // the users here: the first panel's, the second's, and one more
		offered   string // the one the page can ask about
	}{
		"one as written, one in a note":  {"mina", false, "mina", "mina-2", "mina-3", "mina-2"},
		"both in a note":                 {"sara@shop", false, "sarashop", "sarashop-2", "sara_shop", "sarashop"},
		"the owner's own and two others": {"mina", true, "mina-2", "mina-3", "mina-4", "mina-2"},
	} {
		setup := func(t *testing.T) (*Server, *store.Store, *client) {
			srv, st, owner := empty(t)
			if c.own {
				if err := st.CreateUser(srv.newUser(c.name)); err != nil {
					t.Fatal(err)
				}
			}
			bringWithV145(t, srv, xuiBackup(t, "trojan", "password", panelA, oldUser{c.name, idA, passwordOf(11), 11}), "rename")
			bringWithV145(t, srv, xuiBackup(t, "trojan", "password", panelB, oldUser{c.name, idB, passwordOf(21), 21}), "rename")
			closeWithV145(t, srv)
			return srv, st, owner
		}
		a := xuiBackup(t, "trojan", "password", panelA, oldUser{c.name, idA, passwordOf(11), 11})
		b := xuiBackup(t, "trojan", "password", panelB, oldUser{c.name, idB, passwordOf(21), 21})
		t.Run(what+", without an answer", func(t *testing.T) {
			srv, st, owner := setup(t)
			people := countUsers(t, st)
			for file, id := range map[string]string{a: idA, b: idB} {
				prev, res := owner.bring(file, "")
				if got := figures(prev, "here", "clashes", "renamed") + " " + figures(res, "created", "linked"); got != "here=0 clashes=0 renamed=1 created=1 linked=0" {
					t.Errorf("%s", got)
				}
				if got := opens(t, srv, id); got == c.a || got == c.b {
					t.Errorf("the link opens %q, and may be another's", got)
				}
			}
			if n := countUsers(t, st); n != people+2 {
				t.Errorf("%d users, want %d", n, people+2)
			}
		})
		t.Run(what+", the owner knows", func(t *testing.T) {
			srv, st, owner := setup(t)
			people := countUsers(t, st)
			_, prev := owner.upload(a, "")
			if got, want := fmt.Sprint(prev["asked"]), fmt.Sprintf("[map[answer:rename as:%s before:false name:%s user:0]]", c.offered, c.name); got != want {
				t.Errorf("the page can ask about %s, want %s", got, want)
			}
			if got := prev["sample"].([]any)[0].(map[string]any)["as"]; got != c.new {
				t.Errorf("without an answer it is %v, want %s", got, c.new)
			}
			code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "answers": map[string]string{"0": "link"}})
			if code != 200 || figures(res, "created", "linked") != "created=0 linked=1" || opens(t, srv, idA) != c.offered {
				t.Errorf("%d %s, the link opens %q", code, figures(res, "created", "linked"), opens(t, srv, idA))
			}
			// so the other one is the other panel's
			owner.closeLinks()
			prev, _ = owner.bring(b, "")
			if got := figures(prev, "here", "clashes", "renamed"); c.offered == c.a && (got != "here=0 clashes=1 renamed=0" || opens(t, srv, idB) != c.b) {
				t.Errorf("then the second panel's: %s, the link opens %q", got, opens(t, srv, idB))
			}
			if n := countUsers(t, st); n != people {
				t.Errorf("%d users, want %d", n, people)
			}
		})
	}
}

// A link id typed in by hand may be somebody else's in another panel, so the
// owner is asked, also about people who have a new UUID.
func TestATypedLinkIDOfAnOldImport(t *testing.T) {
	empty := oneServer(t)
	for what, c := range map[string]struct {
		settings string
		closed   bool
	}{"the link is open": {panelA, false}, "the link is closed": {panelA, true}, "another port now": {panelA + otherPort, false}, "subscriptions off now": {panelA + subsOff, false}} {
		for _, protocol := range []string{"vless", "trojan"} {
			t.Run(protocol+", "+what, func(t *testing.T) {
				srv, st, owner := empty(t)
				file := func(settings string, n int) string {
					if protocol == "trojan" {
						return xuiBackup(t, protocol, "password", settings, oldUser{"علی", "ali1", passwordOf(n), 11})
					}
					return xuiBackup(t, protocol, "id", settings, oldUser{"علی", "ali1", uuidOf(n), 11})
				}
				bringWithV145(t, srv, file(panelA, 1), "")
				if c.closed {
					owner.closeLinks()
				}
				prev, res := owner.bring(file(c.settings, 2), "")
				if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != "here=0 clashes=1 created=0 linked=1" {
					t.Errorf("%s", got)
				}
				prev, res = owner.bring(file(panelA, 2), "")
				if got := figures(res, "created", "linked"); got != "created=0 linked=1" || opensFor(t, srv, "", "ali1") != 11 || countUsers(t, st) != 1 {
					t.Errorf("the same person again: %s %s, %d users", figures(prev, "here", "clashes"), got, countUsers(t, st))
				}
				// somebody else's customer who has this link id, and another name
				_, prev = owner.upload(xuiBackup(t, "trojan", "password", panelB, oldUser{"رضا", "ali1", passwordOf(3), 21}), "")
				if got := figures(prev, "here", "clashes", "renamed", "left.taken"); got != "here=0 clashes=0 renamed=1 left.taken=1" {
					t.Errorf("another panel's person with this link id: %s", got)
				}
			})
		}
	}
}

// Who has neither a UUID nor a link id is only known by the note. The user here
// may have the link of another panel's person of that name, whom v1.45 joined to
// them: the owner is asked all the same.
func TestPeopleWithoutALinkIDAfterAnOldImport(t *testing.T) {
	const id = "k3v9x2m1q8w7e5r4"
	srv, st, owner := oneServer(t)(t)
	without := xuiBackup(t, "trojan", "password", panelA, oldUser{"sara@shop", "", passwordOf(11), 11})
	bringWithV145(t, srv, without, "")
	bringWithV145(t, srv, xuiBackup(t, "trojan", "password", panelB, oldUser{"sara@shop", id, passwordOf(21), 21}), "")
	for _, when := range []string{"the first time", "the same file again", "the links closed"} {
		if when == "the links closed" {
			owner.closeLinks()
		}
		prev, res := owner.bring(without, "")
		if got := figures(prev, "here", "clashes", "renamed") + " " + figures(res, "created", "linked"); got != "here=0 clashes=1 renamed=0 created=0 linked=1" || countUsers(t, st) != 1 {
			t.Errorf("%s: %s, %d users", when, got, countUsers(t, st))
		}
	}
}

// People v1.45 brought in are who they are without anybody's answer, so "New
// name" for somebody else is not for them.
func TestAnAnswerIsNotForPeopleOfAnOldImport(t *testing.T) {
	const id = "k3v9x2m1q8w7e5r"
	people := []oldUser{{"علی", id + "1", passwordOf(1), 1}, {"مریم", id + "2", passwordOf(2), 2}, {"sara@shop", id + "3", passwordOf(3), 3}, {"plain", id + "4", passwordOf(4), 4}}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		settings string
		before   bool // the same file is given once before the links are closed
	}{
		"subscriptions off":                 {panelA + subsOff, true},
		"subscriptions off, the first time": {panelA + subsOff, false},
		"the links closed":                  {panelA, true},
		"the links closed, the first time":  {panelA, false},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			if err := st.CreateUser(srv.newUser("nima")); err != nil { // the owner's own
				t.Fatal(err)
			}
			bringWithV145(t, srv, xuiBackup(t, "trojan", "password", c.settings, people...), "")
			if c.before {
				owner.bring(xuiBackup(t, "trojan", "password", c.settings, people...), "")
			}
			owner.closeLinks()
			newer := append([]oldUser{{"nima", id + "5", passwordOf(5), 5}}, people...)
			prev, res := owner.bring(xuiBackup(t, "trojan", "password", c.settings, newer...), "rename")
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created"); got != "here=4 clashes=1 created=1" {
				t.Errorf("%s", got)
			}
			if n := countUsers(t, st); n != 6 {
				t.Errorf("%d users, want 6", n)
			}
		})
	}
}
