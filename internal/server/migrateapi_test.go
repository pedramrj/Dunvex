package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// An old link must never open somebody else's account. These are the cases
// where two people look like one.

// oldUser is a user of a backup made here: key is the old link's (Hiddify's
// UUID, 3X-UI's subscription id), gb the data limit.
type oldUser struct {
	name, key, uuid string
	gb              int
}

func uuidOf(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// hiddifyFile is a small Hiddify backup whose links were on host.
func hiddifyFile(t *testing.T, host string, users ...oldUser) string {
	t.Helper()
	doc := map[string]any{
		"domains":  []map[string]any{{"domain": host, "mode": "direct"}},
		"hconfigs": []map[string]any{{"key": "proxy_path_client", "value": "oldpath"}},
	}
	var list []map[string]any
	for _, u := range users {
		list = append(list, map[string]any{"name": u.name, "uuid": u.key, "usage_limit_GB": u.gb, "enable": true, "mode": "no_reset"})
	}
	doc["users"] = list
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "hiddify.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// xuiFile is a small 3X-UI backup with its links where 3X-UI puts them when
// nobody changes it (every such panel has the same port and path).
func xuiFile(t *testing.T, users ...oldUser) string {
	return xuiBackup(t, "vless", "id", "", users...)
}

// xuiBackup is a 3X-UI backup whose clients have their uuid under the name
// secret ("password" for Trojan); settings are rows for its settings table.
func xuiBackup(t *testing.T, protocol, secret, settings string, users ...oldUser) string {
	t.Helper()
	var clients []map[string]any
	for _, u := range users {
		clients = append(clients, map[string]any{secret: u.uuid, "email": u.name, "subId": u.key, "totalGB": u.gb << 30, "enable": true})
	}
	raw, _ := json.Marshal(map[string]any{"clients": clients})
	file := filepath.Join(t.TempDir(), "x-ui.db")
	stmts := []string{
		`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT, value TEXT)`,
		`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, remark TEXT, port INTEGER, protocol TEXT, settings TEXT, tag TEXT)`,
		`INSERT INTO inbounds(remark,port,protocol,settings,tag) VALUES ('v',443,'` + protocol + `','` + string(raw) + `','in-1')`,
		`CREATE TABLE client_traffics (id INTEGER PRIMARY KEY, email TEXT, up INTEGER, down INTEGER)`,
	}
	if settings != "" {
		stmts = append(stmts, `INSERT INTO settings(key,value) VALUES `+settings)
	}
	writeSQLite(t, file, stmts...)
	return file
}

// figures picks numbers out of an answer: "created=2 linked=1", and those of
// what stays behind as "left.taken=1".
func figures(m map[string]any, keys ...string) string {
	var out []string
	for _, k := range keys {
		v, _ := m[k].(float64)
		if code, ok := strings.CutPrefix(k, "left."); ok {
			list, _ := m["left"].([]any)
			for _, l := range list {
				if l := l.(map[string]any); l["code"] == code {
					v = l["n"].(float64)
				}
			}
		}
		out = append(out, fmt.Sprintf("%s=%v", k, v))
	}
	return strings.Join(out, " ")
}

// opens is the name of the user an old link opens ("" = nobody). None of these
// links says when it was made, so one that ended at any time opens nobody.
func opens(t *testing.T, srv *Server, key string) string {
	t.Helper()
	for _, src := range srv.oldSources() {
		if u, ended, err := srv.St.UserByAlias(src.ID, key); err == nil && ended == 0 {
			return u.Name
		}
	}
	return ""
}

func TestTwoPeopleWithOneName(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	ali, sara := srv.newUser("ali"), srv.newUser("sara")
	sara.UUID = uuidOf(3)
	for _, u := range []*store.User{ali, sara} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	// two called Ali, and nothing says which of them is the one here; and two
	// called Sara, of whom one is known here by her UUID, so the other is not
	_, prev := owner.upload(hiddifyFile(t, "old.example.com",
		oldUser{"Ali", uuidOf(1), "", 11}, oldUser{"ali", uuidOf(2), "", 12},
		oldUser{"Sara", uuidOf(4), "", 14}, oldUser{"sara", uuidOf(3), "", 13}), "")
	if got := figures(prev, "users", "here", "clashes", "renamed"); got != "users=4 here=1 clashes=0 renamed=3" {
		t.Errorf("the preview: %s", got)
	}
	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
	if got := figures(res, "created", "linked"); code != 200 || got != "created=3 linked=1" {
		t.Errorf("the import: %d %s (%v)", code, got, res["error"])
	}
	if a := st.AliasesOf(ali.ID); len(a) != 0 {
		t.Errorf("an old link opens the ali who was here: %v", a)
	}
	for n, want := range map[int]string{1: "Ali-2", 2: "ali-3", 3: "sara", 4: "Sara-2"} {
		if got := opens(t, srv, uuidOf(n)); got != want {
			t.Errorf("link %d opens %q, want %q", n, got, want)
		}
	}
	for name, gb := range map[string]int64{"Ali-2": 11, "ali-3": 12, "Sara-2": 14} {
		if u, err := st.UserByName(name); err != nil || u.DataLimit != gb<<30 {
			t.Errorf("%s: %+v %v", name, u, err)
		}
	}
}

// Two 3X-UI panels that kept its port and path look like one. Their links do
// not clash, but for ids the owner typed in by hand.
func TestTwoPanelsWithTheSameLinkIDs(t *testing.T) {
	const random = "k3v9x2m1q8w7e5r4"
	first := []oldUser{{"ali", "1", uuidOf(1), 5}, {"mina", "2", uuidOf(2), 6}, {"kian", random, uuidOf(3), 7}}
	second := []oldUser{{"reza", "1", uuidOf(11), 8}, {"mina", "2", uuidOf(12), 9}, {"omid", "3", uuidOf(13), 10}}
	for choice, want := range map[string]struct {
		done, left string
		opens      map[string]string
	}{
		"link":   {"created=2 linked=1 skipped=0", "left.taken=1", map[string]string{"1": "ali", "2": "mina", "3": "omid", random: ""}},
		"rename": {"created=3 linked=0 skipped=0", "left.taken=2", map[string]string{"1": "ali", "2": "mina", "3": "omid", random: ""}},
		"skip":   {"created=2 linked=0 skipped=1", "left.taken=1", map[string]string{"1": "ali", "2": "mina", "3": "omid", random: ""}},
	} {
		srv, st, owner, _ := safetyServer(t)
		srv.dom.noKick = true
		t.Cleanup(srv.CloseOldLinks)
		_, prev := owner.upload(xuiFile(t, first...), "")
		if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 || figures(res, "created", "left.taken") != "created=3 left.taken=0" {
			t.Fatalf("the first panel: %d %v", code, res)
		}

		if got := opens(t, srv, random); got != "kian" {
			t.Errorf("kian's link opens %q", got)
		}

		// its own backup once more: everyone is known, also who has another
		// name and new keys here now, which ended their old link
		kian, _ := st.UserByName("kian")
		if err := st.NewKeys(kian); err != nil {
			t.Fatal(err)
		}
		kian.Name = "kian-tehran"
		if err := st.UpdateUser(kian); err != nil {
			t.Fatal(err)
		}
		_, prev = owner.upload(xuiFile(t, first...), "")
		if got := figures(prev, "here", "clashes", "left.taken"); got != "here=3 clashes=0 left.taken=0" {
			t.Errorf("the first panel again: %s", got)
		}
		kian.Name = "kian"
		st.UpdateUser(kian)

		// another panel: reza is not ali, and the owner says who mina is
		_, prev = owner.upload(xuiFile(t, second...), "")
		if got := figures(prev, "here", "clashes", "left.taken", "withLink"); got != "here=0 clashes=1 left.taken=1 withLink=2" {
			t.Errorf("the second panel's preview: %s", got)
		}
		code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": choice})
		if got := figures(res, "created", "linked", "skipped"); code != 200 || got != want.done {
			t.Errorf("%s: %d %s, want %s (%v)", choice, code, got, want.done, res["error"])
		}
		if got := figures(res, "left.taken"); got != want.left {
			t.Errorf("%s: %s, want %s", choice, got, want.left)
		}
		for key, name := range want.opens {
			if got := opens(t, srv, key); got != name {
				t.Errorf("%s: link %s opens %q, want %q", choice, key, got, name)
			}
		}
		if reza, err := st.UserByName("reza"); err != nil || reza.DataLimit != 8<<30 || reza.UUID != uuidOf(11) {
			t.Errorf("%s: reza: %+v %v", choice, reza, err)
		}
	}
}

// The preview changes nothing, the old links that are open included.
func TestThePreviewLeavesTheOldLinksAlone(t *testing.T) {
	srv, _, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	_, prev := owner.upload(hiddifyFile(t, "one.example.com", oldUser{"ali", uuidOf(1), "", 5}), "")
	if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 {
		t.Fatal(res)
	}
	hosts := func() string { return strings.Join(srv.oldSources()[0].Routes[0].Hosts, " ") }
	_, prev = owner.upload(hiddifyFile(t, "two.example.com", oldUser{"ali", uuidOf(1), "", 5}), "")
	if got := hosts(); got != "one.example.com" {
		t.Errorf("after a preview: %s", got)
	}
	if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 {
		t.Fatal(res)
	}
	if got := hosts(); got != "one.example.com two.example.com" {
		t.Errorf("after the import: %s", got)
	}
}

// PostgreSQL keeps no NUL in a text: one in somebody's name or comment must
// not stop everybody.
func TestOddBytesDoNotStopAnImport(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	_, prev := owner.upload(hiddifyFile(t, "old.example.com", oldUser{"ali\x00", uuidOf(1), "", 5}, oldUser{"رضا\x00", uuidOf(2), "", 6}), "")
	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
	if code != 200 || figures(res, "created") != "created=2" {
		t.Fatalf("%d %v", code, res)
	}
	if u, err := st.UserByName("Reza"); err != nil || u.Note != "رضا" {
		t.Errorf("%+v %v", u, err)
	}
	if got := opens(t, srv, uuidOf(1)); got != "ali" {
		t.Errorf("ali's link opens %q", got)
	}
}

// The users and the old links' address are saved together: when either cannot
// be, the panel stays as it was and the owner can try again.
func TestAnImportIsAllOrNothing(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	_, prev := owner.upload(hiddifyFile(t, "old.example.com", oldUser{"ali", uuidOf(1), "", 5}, oldUser{"mina", uuidOf(2), "", 6}), "")
	if _, err := st.DB.Exec(`ALTER TABLE settings ADD CONSTRAINT no_links CHECK (key <> 'old_links')`); err != nil {
		t.Fatal(err)
	}
	if code, _ := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 500 {
		t.Errorf("the address cannot be saved: %d", code)
	}
	if all, _ := st.Users(); len(all) != 0 {
		t.Errorf("%d users came in all the same", len(all))
	}
	if n := len(srv.oldSources()); n != 0 {
		t.Errorf("%d old panels are listed", n)
	}
	if _, err := st.DB.Exec(`ALTER TABLE settings DROP CONSTRAINT no_links`); err != nil {
		t.Fatal(err)
	}
	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
	if code != 200 || figures(res, "created") != "created=2" {
		t.Fatalf("again: %d %v", code, res)
	}
	var names []string
	all, _ := st.Users()
	for _, u := range all {
		names = append(names, u.Name)
	}
	if slices.Sort(names); strings.Join(names, " ") != "ali mina" || opens(t, srv, uuidOf(2)) != "mina" {
		t.Errorf("after the second try: %v, mina's link opens %q", names, opens(t, srv, uuidOf(2)))
	}
}

// Trojan and Shadowsocks clients of 3X-UI have no UUID. They are known again by
// the name and password they had there, whatever their link and their name here
// say; somebody else's client of the same name is not.
func TestTheSameFileAgainAddsNobody(t *testing.T) {
	const on, off = `('secret','mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm')`, `('secret','mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm'),('subEnable','false')`
	const other = `('secret','nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn')`
	for what, c := range map[string]struct {
		settings  string
		keys, pws [3]string
	}{
		"no link":                 {on, [3]string{}, [3]string{"dGhlIGZpcnN0", "dGhlIHNlY29uZA", "dGhlIHRoaXJk"}},
		"a link id typed by hand": {on, [3]string{"77", "78", "79"}, [3]string{"dGhlIGZpcnN0", "dGhlIHNlY29uZA", "dGhlIHRoaXJk"}},
		"a password as well":      {on, [3]string{"77", "78", "79"}, [3]string{"1", "2", "3"}},
		"subscriptions off":       {off, [3]string{"aaaaaaaaaaaaaaa1", "aaaaaaaaaaaaaaa2", "aaaaaaaaaaaaaaa3"}, [3]string{"dGhlIGZpcnN0", "dGhlIHNlY29uZA", "dGhlIHRoaXJk"}},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner, _ := safetyServer(t)
			srv.dom.noKick = true
			t.Cleanup(srv.CloseOldLinks)
			people := func(pws [3]string) []oldUser {
				return []oldUser{{"علی", c.keys[0], pws[0], 1}, {"sara@shop", c.keys[1], pws[1], 2}, {"plain", c.keys[2], pws[2], 3}}
			}
			bring := func(file string) (preview, result string) {
				t.Helper()
				_, prev := owner.upload(file, "")
				code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
				if code != 200 {
					t.Fatalf("import: %d %v", code, res)
				}
				return figures(prev, "here", "clashes", "renamed", "left.taken"), figures(res, "created", "linked", "left.taken")
			}
			file := xuiBackup(t, "trojan", "password", c.settings, people(c.pws)...)
			if prev, res := bring(file); prev != "here=0 clashes=0 renamed=2 left.taken=0" || res != "created=3 linked=0 left.taken=0" {
				t.Fatalf("the first time: %s; %s", prev, res)
			}
			for _, again := range []string{"second", "third"} {
				if prev, res := bring(file); prev != "here=3 clashes=0 renamed=0 left.taken=0" || res != "created=0 linked=3 left.taken=0" {
					t.Errorf("the %s time: %s; %s", again, prev, res)
				}
			}
			if all, _ := st.Users(); len(all) != 3 {
				t.Errorf("%d users, want 3", len(all))
			}

			// one who was deleted here comes back, once
			ali, err := st.UserByName("Ali")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.DeleteUser(ali.ID); err != nil {
				t.Fatal(err)
			}
			if prev, res := bring(file); prev != "here=2 clashes=0 renamed=1 left.taken=0" || res != "created=1 linked=2 left.taken=0" {
				t.Errorf("after a deletion: %s; %s", prev, res)
			}

			// three people with the same names in somebody else's panel
			pws := [3]string{"b3RoZXIgb25l", "b3RoZXIgdHdv", "b3RoZXIgdGhyZWU"}
			if len(c.pws[0]) < 10 {
				pws = c.pws // "1", "2" and "3" there, too
			}
			_, prev := owner.upload(xuiBackup(t, "trojan", "password", strings.Replace(c.settings, on, other, 1), people(pws)...), "")
			if got := figures(prev, "here", "clashes", "renamed"); got != "here=0 clashes=1 renamed=2" {
				t.Errorf("another panel's people: %s", got)
			}
		})
	}
}

// Up to v1.45 an import kept no marks; it wrote the name people had in the old
// panel into their note. The owner is asked whether they are the same, so their
// file adds nobody twice either.
func TestTheSameFileAfterAnOldImport(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	t.Cleanup(srv.CloseOldLinks)
	people := []oldUser{{"علی", "", "dGhlIGZpcnN0", 1}, {"sara@shop", "", "dGhlIHNlY29uZA", 2}, {"plain", "", "dGhlIHRoaXJk", 3}, {"رضا", "", "dGhlIGZvdXJ0aA", 4}}
	file := xuiBackup(t, "trojan", "password", `('secret','mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm')`, people...)
	bring := func(onClash string) (preview, result string) {
		t.Helper()
		_, prev := owner.upload(file, "")
		code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": onClash})
		if code != 200 {
			t.Fatalf("import: %d %v", code, res)
		}
		return figures(prev, "here", "clashes", "renamed"), figures(res, "created", "linked", "skipped")
	}
	if _, res := bring(""); res != "created=4 linked=0 skipped=0" {
		t.Fatal(res)
	}
	// as v1.45.1 left them; the note of رضا was changed since, so nothing says
	// who that was
	asBefore := func() {
		t.Helper()
		if _, err := st.DB.Exec(`DELETE FROM sub_aliases`); err != nil {
			t.Fatal(err)
		}
		notes, set := map[string]string{"علی": "3X-UI: علی", "sara@shop": "pays in cash · 3X-UI: sara@shop", "رضا": "a new note"}, 0
		all, _ := st.Users()
		for _, u := range all {
			for was, note := range notes {
				if strings.HasSuffix(u.Note, was) {
					u.Note = note
					if err := st.UpdateUser(u); err != nil {
						t.Fatal(err)
					}
					set++
				}
			}
		}
		if set < 2 {
			t.Fatalf("%d notes", set)
		}
	}
	asBefore()
	if prev, res := bring("skip"); prev != "here=0 clashes=3 renamed=1" || res != "created=1 linked=0 skipped=3" {
		t.Errorf("left out: %s; %s", prev, res)
	}
	asBefore()
	if prev, res := bring(""); !strings.HasPrefix(prev, "here=0 clashes=3") || !strings.Contains(res, "linked=3 skipped=0") {
		t.Errorf("joined: %s; %s", prev, res)
	}
	// from now on it asks about those three by the answer, and joins them again
	if prev, res := bring(""); prev != "here=1 clashes=3 renamed=0" || res != "created=0 linked=4 skipped=0" {
		t.Errorf("once more: %s; %s", prev, res)
	}
}

// A reset period goes on from where it was in Hiddify: what was used in it is
// not cleared before it ends.
func TestHiddifyPeriodsGoOn(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.DateOnly) }
	user := func(name string, n int, mode string, start, reset int) map[string]any {
		return map[string]any{"name": name, "uuid": uuidOf(n), "mode": mode, "enable": true, "usage_limit_GB": 30, "current_usage_GB": 29,
			"package_days": 365, "start_date": ago(start), "last_reset_time": ago(reset), "last_online": ago(0) + " 00:00:00"}
	}
	raw, _ := json.Marshal(map[string]any{
		"domains":  []map[string]any{},
		"hconfigs": []map[string]any{{"key": "proxy_path_client", "value": "oldpath"}},
		"users":    []map[string]any{user("late", 1, "monthly", 12, 40), user("week", 2, "weekly", 3, 9), user("renewed", 3, "monthly", 1, 200)},
	})
	file := filepath.Join(t.TempDir(), "hiddify.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, prev := owner.upload(file, "")
	if code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]}); code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	for name, days := range map[string]int{"late": 12, "week": 3, "renewed": 1} {
		u, err := st.UserByName(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := time.Unix(u.LastResetAt, 0).UTC().Format(time.DateOnly); got != ago(days) || u.Used() != 29<<30 {
			t.Errorf("%s: the period began on %s with %d bytes used, want %s", name, got, u.Used(), ago(days))
		}
	}
}
