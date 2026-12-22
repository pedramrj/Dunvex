package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Who in another panel's backup is already here, and who is new: the cases in
// which somebody came in twice, or was taken for somebody else.

// The settings of two 3X-UI panels, each with a secret of its own. Both have
// their links where every new panel has them, unless ownPath moves them.
const (
	panelA  = `('secret','mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm')`
	panelB  = `('secret','nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn')`
	ownPath = `,('subPath','/shop/')`
	subsOff = `,('subEnable','false')`
)

// passwordOf is a password as 3X-UI makes them.
func passwordOf(n int) string { return fmt.Sprintf("cGFzc3dvcmQ%03d", n) }

// xuiInbound is an inbound of a made-up 3X-UI panel.
type xuiInbound struct {
	remark, protocol string
	clients          []map[string]any
}

// xuiPanel is the backup of a 3X-UI panel with these inbounds; settings are
// rows for its settings table.
func xuiPanel(t *testing.T, settings string, inbounds ...xuiInbound) string {
	t.Helper()
	stmts := []string{
		`PRAGMA journal_mode=OFF`, `PRAGMA synchronous=OFF`, // a file for this test alone: no waiting for the disk
		`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
		`INSERT INTO settings(key,value) VALUES ` + settings,
		`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, remark TEXT, port INTEGER, protocol TEXT, settings TEXT, tag TEXT)`,
		`CREATE TABLE client_traffics (id INTEGER PRIMARY KEY, email TEXT, up INTEGER, down INTEGER)`,
	}
	for i, in := range inbounds {
		raw, _ := json.Marshal(map[string]any{"clients": in.clients})
		stmts = append(stmts, fmt.Sprintf(`INSERT INTO inbounds(remark,port,protocol,settings,tag) VALUES ('%s',%d,'%s','%s','in-%d')`,
			in.remark, 1001+i, in.protocol, raw, i+1))
	}
	file := filepath.Join(t.TempDir(), "x-ui.db")
	writeSQLite(t, file, stmts...)
	return file
}

// bring gives a file to the page and presses "Bring users": what the page
// said, and what came of it.
func (c *client) bring(file, onClash string) (prev, res map[string]any) {
	c.t.Helper()
	code, prev := c.upload(file, "")
	if code != 200 {
		c.t.Fatalf("the preview: %d %v", code, prev["error"])
	}
	code, res = c.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": onClash})
	if code != 200 {
		c.t.Fatalf("the import: %d %v", code, res["error"])
	}
	return prev, res
}

// closeLinks presses "Close the old links" of every old panel.
func (c *client) closeLinks() {
	c.t.Helper()
	_, all := c.do("GET", "/migrate", nil)
	for _, src := range all["sources"].([]any) {
		if code, res := c.do("DELETE", "/migrate/"+src.(map[string]any)["id"].(string), nil); code != 200 {
			c.t.Fatalf("closing the old links: %d %v", code, res["error"])
		}
	}
}

// oneServer is for a test with many cases: a server of its own for each would
// take minutes. It returns the same one again and again, empty each time.
func oneServer(t *testing.T) func(*testing.T) (*Server, *store.Store, *client) {
	srv, st, boss, _ := safetyServer(t)
	srv.dom.noKick = true
	t.Cleanup(srv.CloseOldLinks)
	return func(t *testing.T) (*Server, *store.Store, *client) {
		t.Helper()
		owner := *boss
		owner.t = t
		owner.closeLinks()
		for _, table := range []string{"users", "sub_aliases"} {
			if _, err := st.DB.Exec(`DELETE FROM ` + table); err != nil {
				t.Fatal(err)
			}
		}
		return srv, st, &owner
	}
}

// asV145 turns users who came in here into what v1.45 made of the same people:
// it kept no marks, and wrote the name they had into the note. users is the
// name here → the name and the note there.
func asV145(t *testing.T, st *store.Store, users map[string][2]string) {
	t.Helper()
	if _, err := st.DB.Exec(`DELETE FROM sub_aliases WHERE source='marks' OR source LIKE 'joined:%' OR source LIKE 'lent:%'`); err != nil {
		t.Fatal(err)
	}
	for name, was := range users {
		u, err := st.UserByName(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		u.Name, u.Note = was[0], was[1]
		if err := st.UpdateUser(u); err != nil {
			t.Fatal(err)
		}
	}
}

// countUsers says how many users are here.
func countUsers(t *testing.T, st *store.Store) int {
	t.Helper()
	all, err := st.Users()
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// The page proposes "Join them", which is wrong for two people who only have a
// name in common. Closing the old links and giving the file again must put it
// right: "New name" gives them accounts of their own.
func TestJoinThemCanBeTakenBack(t *testing.T) {
	const keyA, keyB = "aaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbb" // 16 characters with the number
	people := func(key string, n int, secret func(int) string) []oldUser {
		return []oldUser{{"ali", key + "1", secret(n + 1), n + 1}, {"mina", key + "2", secret(n + 2), n + 2}}
	}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		here string // the settings of the panel that ali and mina here came from ("" = made by hand)
		file func(t *testing.T) string
		keys [2]string // of the links in file
	}{
		"two panels with one address": {panelA, func(t *testing.T) string {
			return xuiBackup(t, "vless", "id", panelB, people(keyB, 20, uuidOf)...)
		}, [2]string{keyB + "1", keyB + "2"}},
		"each panel at its own address": {panelA, func(t *testing.T) string {
			return xuiBackup(t, "vless", "id", panelB+ownPath, people(keyB, 20, uuidOf)...)
		}, [2]string{keyB + "1", keyB + "2"}},
		"Trojan, with link ids typed by hand": {panelA, func(t *testing.T) string {
			return xuiBackup(t, "trojan", "password", panelB, people("", 20, passwordOf)...)
		}, [2]string{"1", "2"}},
		"VLESS, and users made by hand": {"", func(t *testing.T) string {
			return xuiBackup(t, "vless", "id", panelB, people(keyB, 20, uuidOf)...)
		}, [2]string{keyB + "1", keyB + "2"}},
		"Trojan, and users made by hand": {"", func(t *testing.T) string {
			return xuiBackup(t, "trojan", "password", panelB, people(keyB, 20, passwordOf)...)
		}, [2]string{keyB + "1", keyB + "2"}},
		"Hiddify, and users made by hand": {"", func(t *testing.T) string {
			return hiddifyFile(t, "203.0.113.7", oldUser{"ali", uuidOf(21), "", 21}, oldUser{"mina", uuidOf(22), "", 22})
		}, [2]string{uuidOf(21), uuidOf(22)}},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			first := ""
			if c.here != "" {
				first = xuiBackup(t, "vless", "id", c.here, people(keyA, 10, uuidOf)...)
				owner.bring(first, "")
			} else {
				for _, name := range []string{"ali", "mina"} {
					if err := st.CreateUser(srv.newUser(name)); err != nil {
						t.Fatal(err)
					}
				}
			}
			file := c.file(t)
			step := func(when, onClash, said, done string, opened [2]string, users int) {
				t.Helper()
				prev, res := owner.bring(file, onClash)
				if got := figures(prev, "here", "clashes"); got != said {
					t.Errorf("%s: the page says %s, want %s", when, got, said)
				}
				if got := figures(res, "created", "linked", "skipped"); got != done {
					t.Errorf("%s: %s, want %s", when, got, done)
				}
				for i, want := range opened {
					if got := opens(t, srv, c.keys[i]); got != want {
						t.Errorf("%s: link %s opens %q, want %q", when, c.keys[i], got, want)
					}
				}
				if n := countUsers(t, st); n != users {
					t.Errorf("%s: %d users, want %d", when, n, users)
				}
			}
			joined, own := [2]string{"ali", "mina"}, [2]string{"ali-2", "mina-2"}
			step("the first time", "", "here=0 clashes=2", "created=0 linked=2 skipped=0", joined, 2)
			step("the same file again", "", "here=2 clashes=0", "created=0 linked=2 skipped=0", joined, 2)
			step("New name, with the links open", "rename", "here=2 clashes=0", "created=0 linked=2 skipped=0", joined, 2)
			owner.closeLinks()
			step("the links closed, Join them", "", "here=0 clashes=2", "created=0 linked=2 skipped=0", joined, 2)
			owner.closeLinks()
			step("the links closed, New name", "rename", "here=0 clashes=2", "created=2 linked=0 skipped=0", own, 4)
			for i, name := range own {
				if u, err := st.UserByName(name); err != nil || u.DataLimit != int64(21+i)<<30 {
					t.Errorf("%s is not who was in the file: %+v %v", name, u, err)
				}
			}
			step("from then on", "", "here=2 clashes=0", "created=0 linked=2 skipped=0", own, 4)
			owner.closeLinks()
			step("also with the links closed", "", "here=2 clashes=0", "created=0 linked=2 skipped=0", own, 4)
			if first == "" {
				return
			}
			prev, res := owner.bring(first, "")
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != "here=2 clashes=0 created=0 linked=2" {
				t.Errorf("the first panel's file: %s", got)
			}
			if a, m := opens(t, srv, keyA+"1"), opens(t, srv, keyA+"2"); a != "ali" || m != "mina" {
				t.Errorf("the first panel's links open %q and %q", a, m)
			}
		})
	}
}

// As long as somebody's old link opens the account the owner said is theirs, a
// backup of their panel in which it is not to be found asks nothing: "New name"
// would leave the link where it is, with somebody else.
func TestAnAnswerHoldsWhileTheLinkIsOpen(t *testing.T) {
	empty := oneServer(t)
	for what, newer := range map[string]string{"its subscriptions are off now": panelB + subsOff, "its links are elsewhere now": panelB + ownPath} {
		for id, key := range map[string]string{"3X-UI's own link id": "bbbbbbbbbbbbbbb1", "one typed by hand": "1"} {
			t.Run(what+", "+id, func(t *testing.T) {
				srv, st, owner := empty(t)
				if err := st.CreateUser(srv.newUser("ali")); err != nil {
					t.Fatal(err)
				}
				people := []oldUser{{"ali", key, passwordOf(1), 1}}
				owner.bring(xuiBackup(t, "trojan", "password", panelB, people...), "")
				file := xuiBackup(t, "trojan", "password", newer, people...)
				if prev, res := owner.bring(file, "rename"); figures(prev, "here", "clashes") != "here=1 clashes=0" || figures(res, "created") != "created=0" || opens(t, srv, key) != "ali" {
					t.Errorf("the link is open: %s %s, it opens %q", figures(prev, "here", "clashes"), figures(res, "created"), opens(t, srv, key))
				}
				owner.closeLinks()
				if prev, res := owner.bring(file, "rename"); figures(prev, "here", "clashes") != "here=0 clashes=1" || figures(res, "created") != "created=1" {
					t.Errorf("the link is closed: %s %s", figures(prev, "here", "clashes"), figures(res, "created"))
				}
				owner.bring(xuiBackup(t, "trojan", "password", panelB, people...), "")
				if got := opens(t, srv, key); got != "ali-2" {
					t.Errorf("then the link opens %q, want ali-2", got)
				}
			})
		}
	}
}

// One answer goes to everybody the page asks about. Who was joined by an earlier
// one keeps it while somebody else is asked about: "New name" for the one would
// give all the others a second account.
func TestANewQuestionLeavesOldAnswersAlone(t *testing.T) {
	const id = "bbbbbbbbbbbbbbb" // 16 characters with the number
	xui := func(settings string) func(...oldUser) string {
		return func(users ...oldUser) string {
			for i := range users {
				users[i].key, users[i].uuid = id+strconv.Itoa(users[i].gb), passwordOf(users[i].gb)
			}
			return xuiBackup(t, "trojan", "password", settings, users...)
		}
	}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		file   func(...oldUser) string
		closed bool
		again  string // what the page says to the same file once more
	}{
		"3X-UI with subscriptions off": {xui(panelA + subsOff), false, "here=1 clashes=2"},
		"3X-UI, the links closed":      {xui(panelA), true, "here=3 clashes=0"},
		"Marzban, the links closed":    {func(users ...oldUser) string { return marzbanFile(t, users...) }, true, "here=3 clashes=0"},
		"Hiddify, the links closed": {func(users ...oldUser) string {
			for i := range users {
				users[i].key = uuidOf(users[i].gb)
			}
			return hiddifyFile(t, "203.0.113.7", users...)
		}, true, "here=3 clashes=0"},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			for _, name := range []string{"ali", "mina", "reza"} { // by hand, while the owner was moving
				if err := st.CreateUser(srv.newUser(name)); err != nil {
					t.Fatal(err)
				}
			}
			ali, mina, reza := oldUser{name: "ali", gb: 1}, oldUser{name: "mina", gb: 2}, oldUser{name: "reza", gb: 3}
			if prev, _ := owner.bring(c.file(ali, mina), ""); figures(prev, "clashes") != "clashes=2" {
				t.Fatal(figures(prev, "here", "clashes"))
			}
			if c.closed {
				owner.closeLinks()
			}
			prev, res := owner.bring(c.file(reza, ali, mina), "rename") // the new reza is somebody else
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != "here=2 clashes=1 created=1 linked=2" {
				t.Errorf("somebody new: %s", got)
			}
			prev, res = owner.bring(c.file(reza, ali, mina), "")
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != c.again+" created=0 linked=3" {
				t.Errorf("the same file again: %s", got)
			}
			if n := countUsers(t, st); n != 4 {
				t.Errorf("%d users, want 4", n)
			}
		})
	}
}

// Of three who were joined, one was somebody else. The page is told who they
// are, and may send an answer for each.
func TestOneOfSeveralAnswersIsTakenBack(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	t.Cleanup(srv.CloseOldLinks)
	for _, name := range []string{"ali", "mina", "reza", "sara"} {
		if err := st.CreateUser(srv.newUser(name)); err != nil {
			t.Fatal(err)
		}
	}
	people := []oldUser{{"ali", "bbbbbbbbbbbbbbb1", passwordOf(1), 1}, {"mina", "bbbbbbbbbbbbbbb2", passwordOf(2), 2}, {"reza", "bbbbbbbbbbbbbbb3", passwordOf(3), 3}}
	asked := func(prev map[string]any) (out []string) {
		rows, _ := prev["asked"].([]any)
		for _, row := range rows {
			q := row.(map[string]any)
			out = append(out, fmt.Sprintf("%v:%v>%v,%v,%v", q["user"], q["name"], q["as"], q["before"], q["answer"]))
		}
		return out
	}
	prev, _ := owner.bring(xuiBackup(t, "trojan", "password", panelA, people...), "")
	if got := asked(prev); !slices.Equal(got, []string{"0:ali>ali,false,link", "1:mina>mina,false,link", "2:reza>reza,false,link"}) {
		t.Errorf("the first time it asks about %v", got)
	}
	owner.closeLinks()
	people = append(people, oldUser{"sara", "bbbbbbbbbbbbbbb4", passwordOf(4), 4}) // a new one, who is the owner's sara
	_, prev = owner.upload(xuiBackup(t, "trojan", "password", panelA, people...), "")
	if got := asked(prev); !slices.Equal(got, []string{"0:ali>ali,true,link", "1:mina>mina,true,link", "2:reza>reza,true,link", "3:sara>sara,false,link"}) {
		t.Errorf("with the links closed it can ask about %v", got)
	}
	if got := figures(prev, "here", "clashes"); got != "here=3 clashes=1" {
		t.Errorf("the page says %s", got)
	}
	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": "link", "answers": map[string]string{"1": "rename"}})
	if got := figures(res, "created", "linked", "skipped"); code != 200 || got != "created=1 linked=3 skipped=0" {
		t.Errorf("%d %s (%v)", code, got, res["error"])
	}
	for i, want := range []string{"ali", "mina-2", "reza", "sara"} {
		if got := opens(t, srv, people[i].key); got != want {
			t.Errorf("the link of %s opens %q, want %q", people[i].name, got, want)
		}
	}
	// "skip" for one leaves the others as they are
	_, prev = owner.upload(xuiBackup(t, "trojan", "password", panelA+subsOff, append(people, oldUser{"ali", "bbbbbbbbbbbbbbb5", passwordOf(5), 5})...), "")
	if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "answers": map[string]string{"4": "skip"}}); code != 200 || figures(res, "created", "linked", "skipped") != "created=1 linked=4 skipped=0" {
		t.Errorf("%d %s", code, figures(res, "created", "linked", "skipped"))
	}
}

// Two panels gave out the same link ids, typed in by hand, and the second one's
// people were joined to the first one's of the same name. Closing the links and
// giving the files again puts it right, in either order, and the ids go back to
// who had them here first.
func TestTheSameLinkIDsAreTakenBack(t *testing.T) {
	people := func(n int) []oldUser {
		return []oldUser{{"ali", "ali", passwordOf(n + 1), n + 1}, {"mina", "mina", passwordOf(n + 2), n + 2}}
	}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		place  string // where the second panel's links are
		only   string // of which address the links are closed ("" = of both)
		first  bool   // whether the first panel's file comes first, then
		sub, b [2]int // whom the links open in the end, by the data limit: at the first panel's address, and at the second's
	}{
		"one address, the first panel first":          {"", "", true, [2]int{11, 12}, [2]int{11, 12}},
		"one address, the second panel first":         {"", "", false, [2]int{11, 12}, [2]int{11, 12}},
		"two addresses, the first panel first":        {ownPath, "", true, [2]int{11, 12}, [2]int{21, 22}},
		"two addresses, the second panel first":       {ownPath, "", false, [2]int{11, 12}, [2]int{21, 22}},
		"two addresses, only the second one's closed": {ownPath, "/shop/", false, [2]int{11, 12}, [2]int{21, 22}},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			a, b, at := xuiBackup(t, "trojan", "password", panelA, people(10)...), xuiBackup(t, "trojan", "password", panelB+c.place, people(20)...), "/sub/"
			if c.place != "" {
				at = "/shop/"
			}
			owner.bring(a, "")
			if prev, _ := owner.bring(b, ""); figures(prev, "clashes") != "clashes=2" {
				t.Fatal(figures(prev, "here", "clashes"))
			}
			taken := 0
			if c.place == "" {
				taken = 2
			}
			step := func(when string, first bool) {
				t.Helper()
				if first {
					if prev, res := owner.bring(a, ""); figures(prev, "here", "clashes", "left.taken")+" "+figures(res, "created") != "here=2 clashes=0 left.taken=0 created=0" {
						t.Errorf("%s, the first panel: %s %s", when, figures(prev, "here", "clashes", "left.taken"), figures(res, "created"))
					}
					return
				}
				prev, res := owner.bring(b, "rename")
				want := fmt.Sprintf("here=0 clashes=2 left.taken=%d created=2", taken)
				if when != "closed" {
					want = fmt.Sprintf("here=2 clashes=0 left.taken=%d created=0", taken)
				}
				if got := figures(prev, "here", "clashes") + " " + figures(res, "left.taken", "created"); got != want {
					t.Errorf("%s, the second panel: %s, want %s", when, got, want)
				}
			}
			for _, when := range []string{"closed", "closed once more"} {
				_, all := owner.do("GET", "/migrate", nil)
				for _, row := range all["sources"].([]any) {
					if src := row.(map[string]any); c.only == "" || src["routes"].([]any)[0].(map[string]any)["path"] == c.only {
						if code, _ := owner.do("DELETE", "/migrate/"+src["id"].(string), nil); code != 200 {
							t.Fatal(code)
						}
					}
				}
				step(when, c.first)
				step(when, !c.first)
				for i, key := range []string{"ali", "mina"} {
					if got := opensFor(t, srv, "/sub/", key); got != c.sub[i] {
						t.Errorf("%s: /sub/%s opens who has %d GB, want %d", when, key, got, c.sub[i])
					}
					if got := opensFor(t, srv, at, key); got != c.b[i] {
						t.Errorf("%s: %s%s opens who has %d GB, want %d", when, at, key, got, c.b[i])
					}
				}
			}
			if n := countUsers(t, st); n != 4 {
				t.Errorf("%d users, want 4", n)
			}
		})
	}
}

// v1.45 kept everybody's UUID and link id. Who has their own, and only a name
// in common with somebody it brought in, is somebody else.
func TestANameInAnOldNoteIsNotEnough(t *testing.T) {
	own := [2]string{"k3v9x2m1q8w7e5r4", "p7u2n5c8z1b6h4j9"} // the link ids in the first panel
	theirs := [2]string{"t6y3f8d1s5g2k7l4", "w9e4r7q2a6x1v5m3"}
	came := [2]string{"Ali", "Maryam"}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		protocol, secret, settings string
		ids                        func(int) string
		first, keys                [2]string // the link ids in the two panels
		opened                     [2]string // by the second one's
	}{
		"VLESS":                               {"vless", "id", panelB, uuidOf, own, theirs, came},
		"VLESS at its own address":            {"vless", "id", panelB + ownPath, uuidOf, own, theirs, came},
		"VLESS with subscriptions off":        {"vless", "id", panelB + subsOff, uuidOf, own, theirs, [2]string{}},
		"Trojan":                              {"trojan", "password", panelB, passwordOf, own, theirs, came},
		"Trojan with subscriptions off":       {"trojan", "password", panelB + subsOff, passwordOf, own, theirs, [2]string{}},
		"Trojan, with link ids typed by hand": {"trojan", "password", panelB, passwordOf, own, [2]string{"1", "2"}, came},
		"Trojan, with the same ones in both":  {"trojan", "password", panelB, passwordOf, [2]string{"1", "2"}, [2]string{"2", "1"}, [2]string{"user-2", "user-1"}},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			first := xuiBackup(t, "vless", "id", panelA, oldUser{"علی", c.first[0], uuidOf(11), 11}, oldUser{"مریم", c.first[1], uuidOf(12), 12})
			owner.bring(first, "")
			ali, maryam := importName("", c.first[0], 0), importName("", c.first[1], 1)
			asV145(t, st, map[string][2]string{"Ali": {ali, "3X-UI: علی"}, "Maryam": {maryam, "3X-UI: مریم"}})

			prev, res := owner.bring(xuiBackup(t, c.protocol, c.secret, c.settings,
				oldUser{"علی", c.keys[0], c.ids(21), 21}, oldUser{"مریم", c.keys[1], c.ids(22), 22}), "")
			if got := figures(prev, "here", "clashes", "renamed"); got != "here=0 clashes=0 renamed=2" {
				t.Errorf("the page says %s", got)
			}
			if got := figures(res, "created", "linked"); got != "created=2 linked=0" {
				t.Errorf("the import: %s", got)
			}
			for i, want := range c.opened {
				if got := opens(t, srv, c.keys[i]); got != want {
					t.Errorf("link %s opens %q, want %q", c.keys[i], got, want)
				}
			}
			for name, gb := range map[string]int64{"Ali": 21, "Maryam": 22, ali: 11, maryam: 12} {
				if u, err := st.UserByName(name); err != nil || u.DataLimit != gb<<30 {
					t.Errorf("%s: %+v %v", name, u, err)
				}
			}
			prev, res = owner.bring(first, "")
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != "here=2 clashes=0 created=0 linked=2" {
				t.Errorf("the first panel's file again: %s", got)
			}
			if a, m := opens(t, srv, c.first[0]), opens(t, srv, c.first[1]); a != ali || m != maryam {
				t.Errorf("the first panel's links open %q and %q", a, m)
			}
			if on, off := strings.CutSuffix(c.settings, subsOff); off { // and later they are on
				owner.bring(xuiBackup(t, c.protocol, c.secret, on, oldUser{"علی", c.keys[0], c.ids(21), 21}, oldUser{"مریم", c.keys[1], c.ids(22), 22}), "")
				if a, m := opens(t, srv, c.keys[0]), opens(t, srv, c.keys[1]); a != "Ali" || m != "Maryam" || countUsers(t, st) != 4 {
					t.Errorf("with subscriptions on the links open %q and %q, %d users", a, m, countUsers(t, st))
				}
			}
		})
	}
}

// For who had neither a UUID nor a link that opens, the note v1.45 wrote is all
// there is. The owner goes on writing in it, and may have given the user here
// another name.
func TestTheNotesOfAnOldImport(t *testing.T) {
	people := []oldUser{
		{"ali", "", passwordOf(1), 1}, // the owner has an ali of his own
		{"رضا", "", passwordOf(2), 2},
		{"مینا", "", passwordOf(3), 3},
		{"سارا", "", passwordOf(4), 4},
		{"کیان", "aaaaaaaaaaaaaaa5", passwordOf(5), 5}, {"کیان ۲", "aaaaaaaaaaaaaaa5", passwordOf(6), 6}, // one person on two inbounds
		{"علی", "", passwordOf(7), 7}, // called mohsen here
	}
	newer := append(slices.Clone(people), oldUser{"mohsen", "", passwordOf(8), 8}) // somebody else
	want := map[string]string{"ali": "ali-2", "رضا": "user-2", "مینا": "user-3", "سارا": "user-4", "کیان": "user-aaaaaaaa", "علی": "mohsen", "mohsen": "mohsen-2"}
	turned := slices.Clone(newer)
	slices.Reverse(turned)
	typed := func(list []oldUser) []oldUser { // with link ids typed by hand, which v1.45 kept
		list = slices.Clone(list)
		for i := range list {
			list[i].key = strconv.Itoa(list[i].gb)
		}
		list[5].key = list[4].key
		return list
	}
	empty := oneServer(t)
	for what, c := range map[string]struct {
		settings      string
		people, newer []oldUser
		taken         bool   // the links, by a second panel's people: v1.45 gave them to who came last
		again         string // what the page says to the same file once more
	}{
		"subscriptions off":                     {panelA + subsOff, people, newer, false, "here=1 clashes=6"},
		"subscriptions off, the last one first": {panelA + subsOff, people, turned, false, "here=1 clashes=6"},
		"link ids typed by hand":                {panelA, typed(people), typed(newer), false, "here=7 clashes=0"},
		"link ids that others have now":         {panelA, typed(people), typed(newer), true, "here=1 clashes=6"},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner := empty(t)
			ali := srv.newUser("ali")
			if err := st.CreateUser(ali); err != nil {
				t.Fatal(err)
			}
			if _, res := owner.bring(xuiBackup(t, "trojan", "password", c.settings, c.people...), "rename"); figures(res, "created") != "created=6" {
				t.Fatal(res)
			}
			asV145(t, st, map[string][2]string{
				"ali-2": {"ali-2", "3X-UI: ali"},
				"Reza":  {"user-2", "3X-UI: رضا · paid until March"},
				"Mina":  {"user-3", "3X-UI: مینا\nowes for two months"},
				"Sara":  {"user-4", "VIP · 3X-UI: سارا"},
				"Kian":  {"user-aaaaaaaa", "3X-UI: کیان, کیان ۲ · 3X-UI: کیان"},
				"Ali-3": {"mohsen", "3X-UI: علی"},
			})
			twice := srv.newUser("user-2-2") // the same file, given to v1.45 twice, made two of him
			twice.Note = "3X-UI: رضا"
			if err := st.CreateUser(twice); err != nil {
				t.Fatal(err)
			}
			if c.taken {
				for _, key := range []string{"1", "2", "3", "4", "5", "7"} {
					other := srv.newUser("other-" + key)
					if err := st.CreateUser(other); err != nil {
						t.Fatal(err)
					}
					if _, err := st.DB.Exec(`UPDATE sub_aliases SET user_id=? WHERE alias=?`, other.ID, key); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := countUsers(t, st)

			file := xuiBackup(t, "trojan", "password", c.settings, c.newer...)
			prev, res := owner.bring(file, "")
			if got := figures(prev, "users", "here", "clashes", "renamed"); got != "users=7 here=0 clashes=6 renamed=1" {
				t.Errorf("the page says %s", got)
			}
			for _, row := range prev["sample"].([]any) {
				if u := row.(map[string]any); u["as"] != want[u["name"].(string)] {
					t.Errorf("%v is shown as %v, want %s", u["name"], u["as"], want[u["name"].(string)])
				}
			}
			if got := figures(res, "created", "linked"); got != "created=1 linked=6" {
				t.Errorf("the import: %s", got)
			}
			if a := st.AliasesOf(ali.ID); len(a) != 0 {
				t.Errorf("the owner's own ali was taken for the old panel's: %v", a)
			}
			prev, res = owner.bring(file, "")
			if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != c.again+" created=0 linked=7" {
				t.Errorf("the same file again: %s", got)
			}
			if n := countUsers(t, st); n != before+1 {
				t.Errorf("%d users, want %d", n, before+1)
			}

			// what two people of the backup have, a name or a password, may be either one's
			_, prev = owner.upload(xuiBackup(t, "trojan", "password", c.settings, oldUser{"رضا", "11", passwordOf(2), 11}, oldUser{"رضا", "12", passwordOf(2), 12}), "")
			if got := figures(prev, "users", "here", "clashes"); got != "users=2 here=0 clashes=0" {
				t.Errorf("two people with one name: %s", got)
			}

			// the old panel's subscriptions are on in a later backup
			prev, _ = owner.bring(xuiBackup(t, "trojan", "password", panelA, oldUser{"ali", "bbbbbbbbbbbbbbb1", passwordOf(1), 1}), "")
			if got := opens(t, srv, "bbbbbbbbbbbbbbb1"); got != "ali-2" {
				t.Errorf("ali's link opens %q (the page said %s)", got, figures(prev, "here", "clashes"))
			}
		})
	}
}

// With its subscriptions off 3X-UI still keeps everybody's link id, so a newer
// backup finds who got a new UUID or password since.
func TestNewSecretsWithSubscriptionsOff(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	file := func(n int) string {
		return xuiPanel(t, panelA+subsOff,
			xuiInbound{"v", "vless", []map[string]any{
				{"id": uuidOf(n + 1), "email": "علی", "subId": "aaaaaaaaaaaaaaa1", "enable": true},
				{"id": uuidOf(n + 2), "email": "plain", "subId": "aaaaaaaaaaaaaaa2", "enable": true}}},
			xuiInbound{"t", "trojan", []map[string]any{{"password": passwordOf(n + 3), "email": "رضا", "subId": "aaaaaaaaaaaaaaa3", "enable": true}}})
	}
	if _, res := owner.bring(file(0), ""); figures(res, "created") != "created=3" {
		t.Fatal(res)
	}
	for _, n := range []int{10, 20} {
		prev, res := owner.bring(file(n), "")
		if got := figures(prev, "here", "clashes", "renamed"); got != "here=3 clashes=0 renamed=0" {
			t.Errorf("new secrets: the page says %s", got)
		}
		if got := figures(res, "created", "linked"); got != "created=0 linked=3" {
			t.Errorf("new secrets: %s", got)
		}
	}
	if n := countUsers(t, st); n != 3 {
		t.Errorf("%d users, want 3", n)
	}
}

// A panel that began as x-ui has an inbound for every customer: the client has
// a password and no email, and is named by the inbound and its place in the
// file.
func TestTrojanClientsWithoutAnEmail(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	t.Cleanup(srv.CloseOldLinks)
	customer := func(remark, password string) xuiInbound {
		return xuiInbound{remark, "trojan", []map[string]any{{"password": password, "flow": ""}}}
	}
	ali, reza, plain := customer("علی", passwordOf(1)), customer("رضا خیابان ۲", passwordOf(2)), customer("plain", passwordOf(3))
	if _, res := owner.bring(xuiPanel(t, panelA, ali, reza, plain), ""); figures(res, "created") != "created=3" {
		t.Fatal(res)
	}
	for _, c := range []struct {
		what, said, done string
		file             string
	}{
		{"the same file", "here=3 clashes=0 renamed=0", "created=0 linked=3", xuiPanel(t, panelA, ali, reza, plain)},
		{"once more", "here=3 clashes=0 renamed=0", "created=0 linked=3", xuiPanel(t, panelA, ali, reza, plain)},
		{"without the first, so the others have another place", "here=2 clashes=0 renamed=0", "created=0 linked=2", xuiPanel(t, panelA, reza, plain)},
	} {
		prev, res := owner.bring(c.file, "")
		if got := figures(prev, "here", "clashes", "renamed"); got != c.said {
			t.Errorf("%s: the page says %s, want %s", c.what, got, c.said)
		}
		if got := figures(res, "created", "linked"); got != c.done {
			t.Errorf("%s: %s, want %s", c.what, got, c.done)
		}
	}
	if n := countUsers(t, st); n != 3 {
		t.Errorf("%d users, want 3", n)
	}

	// a password that two clients have says nothing: the one who is left in a
	// newer backup may be either of them
	mina, sara := customer("مینا", "same-for-both"), customer("سارا", "same-for-both")
	named := xuiInbound{"t", "trojan", []map[string]any{{"password": passwordOf(4), "email": "named"}}}
	owner.bring(xuiPanel(t, panelA, mina, sara, named), "")
	named.clients[0]["password"] = "same-for-both"
	for what, file := range map[string]string{"one of two": xuiPanel(t, panelA, sara), "a client with an email has it, too": xuiPanel(t, panelA, named, sara)} {
		_, prev := owner.upload(file, "")
		for _, row := range prev["sample"].([]any) {
			if u := row.(map[string]any); u["here"] == true {
				t.Errorf("%s: %v is taken for %v", what, u["name"], u["as"])
			}
		}
	}
}

// "With an old link" are the people whose link goes on working, and no others.
func TestOnlyLinksThatOpenAreCounted(t *testing.T) {
	xui := func(settings string) string {
		return xuiBackup(t, "vless", "id", settings, oldUser{"ali", "aaaaaaaaaaaaaaa1", uuidOf(1), 1}, oldUser{"mina", "aaaaaaaaaaaaaaa2", uuidOf(2), 2}, oldUser{"no link", "", uuidOf(3), 3})
	}
	hiddify := func(configs string) string {
		file := filepath.Join(t.TempDir(), "hiddify.json")
		doc := fmt.Sprintf(`{"domains":[{"domain":"203.0.113.7","mode":"direct"}],"hconfigs":[%s],"users":[{"name":"ali","uuid":"%s"},{"name":"mina","uuid":"%s"}]}`, configs, uuidOf(1), uuidOf(2))
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	marzban := func(more ...string) string {
		file := filepath.Join(t.TempDir(), "db.sqlite3")
		writeSQLite(t, file, append([]string{
			`CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34), status VARCHAR(8), used_traffic BIGINT, data_limit BIGINT)`,
			`INSERT INTO users VALUES (1,'ali','active',0,NULL),(2,'mina','active',0,NULL)`,
			`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
			`INSERT INTO proxies VALUES (1,1,'Trojan','{"password":"x"}')`}, more...)...)
		return file
	}
	empty := oneServer(t)
	for _, c := range []struct {
		what, file, links string
		want              int
	}{
		{"3X-UI", xui(panelA), "", 2},
		{"3X-UI with subscriptions off", xui(panelA + subsOff), "", 0},
		{"3X-UI with subscriptions off, and a link that was given", xui(panelA + subsOff), "https://203.0.113.7:2096/sub/aaaaaaaaaaaaaaa1", 2},
		{"Hiddify", hiddify(`{"key":"proxy_path_client","value":"oldpath"}`), "", 2},
		{"Hiddify without its path", hiddify(``), "", 0},
		{"Marzban", marzban(`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`, `INSERT INTO jwt VALUES (1,'`+oldSecret+`')`), "", 2},
		{"Marzban without its signing key", marzban(), "", 0},
	} {
		t.Run(c.what, func(t *testing.T) {
			_, _, owner := empty(t)
			code, prev := owner.upload(c.file, c.links)
			if code != 200 {
				t.Fatalf("%d %v", code, prev["error"])
			}
			shown := 0
			for _, row := range prev["sample"].([]any) {
				if row.(map[string]any)["link"] == true {
					shown++
				}
			}
			if got := figures(prev, "withLink", "left.taken"); got != fmt.Sprintf("withLink=%d left.taken=0", c.want) || shown != c.want {
				t.Errorf("the page counts %s and marks %d, want %d", got, shown, c.want)
			}
			if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 {
				t.Fatalf("%d %v", code, res["error"])
			}
			kept := 0
			_, all := owner.do("GET", "/migrate", nil)
			for _, src := range all["sources"].([]any) {
				kept += int(src.(map[string]any)["links"].(float64))
			}
			if kept != c.want {
				t.Errorf("%d old links are kept, want %d", kept, c.want)
			}
		})
	}
}
