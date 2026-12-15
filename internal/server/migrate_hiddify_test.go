package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/domains"
	"github.com/pedramrj/dunvex/internal/store"
)

const hiddifyFixture = "../migrate/testdata/hiddify-full.json"

// hiddifyKeys are the fixture's users who were not deleted: name → UUID, in
// the order of the file. (Two are called رضا.)
func hiddifyKeys(t *testing.T) (names, keys []string) {
	t.Helper()
	raw, err := os.ReadFile(hiddifyFixture)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Users []struct {
			UUID, Name string
			Deleted    bool
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, u := range doc.Users {
		if !u.Deleted {
			names, keys = append(names, u.Name), append(keys, u.UUID)
		}
	}
	return names, keys
}

// The users of a whole Hiddify backup come in readable, with what they had,
// and nobody's old link ever opens somebody else's account.
func TestHiddifyUsersComeIn(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	names, keys := hiddifyKeys(t)
	at := func(name string) int {
		for i, n := range names {
			if n == name {
				return i
			}
		}
		t.Fatalf("the fixture has no %q", name)
		return -1
	}

	// already in Dunvex: a user with the very same name, one whose name only
	// looks like what بهرام کاوه is written as, and one who is the same person
	// (the same UUID) under another name
	laptop, other, guest := srv.newUser("office-laptop"), srv.newUser("Bahram_Kaveh"), srv.newUser("guest")
	guest.UUID = keys[at("20260001")]
	for _, u := range []*store.User{laptop, other, guest} {
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}

	code, prev := owner.upload(hiddifyFixture, "")
	num := func(m map[string]any, k string) int { f, _ := m[k].(float64); return int(f) }
	if code != 200 || num(prev, "users") != 12 || num(prev, "skipped") != 2 || num(prev, "here") != 1 || num(prev, "clashes") != 1 || num(prev, "renamed") != 9 {
		t.Fatalf("preview: %d users %v, skipped %v, here %v, clashes %v, renamed %v (%v)", code, prev["users"], prev["skipped"], prev["here"], prev["clashes"], prev["renamed"], prev["error"])
	}
	first := prev["sample"].([]any)[0].(map[string]any)
	if first["name"] != "بهرام کاوه" || first["as"] != "Bahram_Kaveh-2" || first["clash"] != false {
		t.Errorf("the first user in the preview: %v", first)
	}
	left := map[string]int{}
	for _, l := range prev["left"].([]any) {
		left[l.(map[string]any)["code"].(string)] = num(l.(map[string]any), "n")
	}
	if left["admins"] != 2 || left["names"] != 4 || left["settings"] != 23 {
		t.Errorf("what stays behind: %v", left)
	}

	code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "domains": true})
	if code != 200 || num(res, "created") != 10 || num(res, "linked") != 2 || num(res, "skipped") != 0 || num(res, "renamed") != 9 {
		t.Fatalf("import: %d %v", code, res)
	}
	const gb = int64(1 << 30)
	want := []struct {
		name, note string
		limit      int64
	}{
		{"Bahram_Kaveh-2", "بهرام کاوه", 50 * gb},
		{"Maryam_2", "مریم ۲ · تمدید شده", 30 * gb},
		{"office-laptop", "", 0}, // joined to the one here, which keeps everything
		{"Reza_Karimi", "Reza Karimi", 20 * gb},
		{"guest", "", 0},
		{"Sara", "🌟 سارا", 15 * gb},
		{"Reza", "رضا", 40 * gb},
		{"Reza-2", "رضا", 40 * gb},
		{"user-" + keys[8][:8], "💎", 25 * gb},
		{"", "مشتری خیلی خیلی قدیمی با یک نام بسیار بلند برای آزمایش کوتاه شدن نام کاربر", 60 * gb},
		{"Kianmehr_3", "كيان\u200cمهر ٣", 35 * gb},
		{"sleeping", "", 5 * gb},
	}
	srcs := srv.oldSources()
	if len(srcs) != 1 {
		t.Fatalf("sources: %d", len(srcs))
	}
	check := func(when string) {
		t.Helper()
		for i, w := range want {
			u, _, err := st.UserByAlias(srcs[0].ID, keys[i])
			if err != nil {
				t.Errorf("%s: %s's old link opens nobody: %v", when, names[i], err)
				continue
			}
			if w.name != "" && u.Name != w.name || w.name == "" && (!strings.HasPrefix(u.Name, "Moshtari_") || len(u.Name) > 48) || u.Note != w.note || u.DataLimit != w.limit {
				t.Errorf("%s: %s is %q, note %q, limit %d; want %q, %q, %d", when, names[i], u.Name, u.Note, u.DataLimit, w.name, w.note, w.limit)
			}
			if u.ID != laptop.ID && u.UUID != keys[i] {
				t.Errorf("%s: %s's old link opens somebody else", when, names[i])
			}
		}
		if all, _ := st.Users(); len(all) != 13 {
			t.Errorf("%s: %d users, want 13", when, len(all))
		}
		if a := st.AliasesOf(other.ID); len(a) != 0 {
			t.Errorf("%s: an old link opens the Bahram_Kaveh who was here: %v", when, a)
		}
		_, kept := owner.do("GET", "/migrate", nil)
		if old := kept["sources"].([]any)[0].(map[string]any); num(old, "users") != 12 || num(old, "links") != 12 {
			t.Errorf("%s: the old panel is listed with %v users and %v links, want 12 and 12", when, old["users"], old["links"])
		}
	}
	check("after the import")

	maryam, _ := st.UserByName("Maryam_2")
	day := func(y int, m time.Month, d int) int64 { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() }
	if maryam.ResetPeriod != "monthly" || maryam.LastResetAt != day(2026, 11, 1) || maryam.ExpireAt != day(2028, 2, 11) || maryam.Used() != 13*gb/4 || !maryam.HasTag("Hiddify") {
		t.Errorf("Maryam: %+v", maryam)
	}
	if sl, _ := st.UserByName("sleeping"); sl.Enabled {
		t.Error("a user turned off in Hiddify came in turned on")
	}

	// only the server's own names ask for a certificate
	var kept []string
	for _, d := range domains.Load(st).Domains {
		if d.Old {
			kept = append(kept, d.Name)
		}
	}
	if got := strings.Join(kept, " "); got != "panel.example.com sub.example.com cdn.example.net" {
		t.Errorf("old names on the Domains page: %q", got)
	}

	// the same file once more, after the owner renamed somebody: everyone is
	// known by their link, nobody comes twice
	maryam.Name = "maryam"
	if err := st.UpdateUser(maryam); err != nil {
		t.Fatal(err)
	}
	want[1].name = "maryam"
	_, prev = owner.upload(hiddifyFixture, "")
	if num(prev, "here") != 12 || num(prev, "clashes") != 0 || num(prev, "renamed") != 0 {
		t.Errorf("the same file again: here %v, clashes %v, renamed %v", prev["here"], prev["clashes"], prev["renamed"])
	}
	code, res = owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": "rename"})
	if code != 200 || num(res, "created") != 0 || num(res, "linked") != 12 || num(res, "renamed") != 0 {
		t.Errorf("importing it again: %d %v", code, res)
	}
	check("after the second import")

	// and once more after a user was deleted here: they come back, still one of 12
	sara, _ := st.UserByName("Sara")
	if err := st.DeleteUser(sara.ID); err != nil {
		t.Fatal(err)
	}
	_, prev = owner.upload(hiddifyFixture, "")
	code, res = owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"]})
	if code != 200 || num(res, "created") != 1 || num(res, "linked") != 11 {
		t.Errorf("importing it after a deletion: %d %v", code, res)
	}
	check("after the third import")
}

// With the very same name in both panels the owner decides.
func TestSameNameIsTheOwnersChoice(t *testing.T) {
	for choice, want := range map[string][4]int{ // created, linked, skipped, renamed
		"":       {11, 1, 0, 9},
		"link":   {11, 1, 0, 9},
		"rename": {12, 0, 0, 10},
		"skip":   {11, 0, 1, 9},
	} {
		srv, st, owner, _ := safetyServer(t)
		srv.dom.noKick = true
		if err := st.CreateUser(srv.newUser("Office-Laptop")); err != nil { // names are one in any case
			t.Fatal(err)
		}
		_, prev := owner.upload(hiddifyFixture, "")
		code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": choice})
		got := [4]int{}
		for i, k := range []string{"created", "linked", "skipped", "renamed"} {
			f, _ := res[k].(float64)
			got[i] = int(f)
		}
		if code != 200 || got != want {
			t.Errorf("%q: %d, created/linked/skipped/renamed %v, want %v", choice, code, got, want)
		}
		if _, err := st.UserByName("office-laptop-2"); (err == nil) != (choice == "rename") {
			t.Errorf("%q: office-laptop-2: %v", choice, err)
		}
	}
}

// A backup with many names: every name is looked up on its own, and the results
// are put together one at a time. (They once were not, and Go ends the whole
// panel over that: "concurrent map writes".)
func TestManyOldNamesAreCheckedSafely(t *testing.T) {
	srv, _, _, _ := safetyServer(t)
	var names []string
	for i := range 200 { // addresses need no lookup, so the answers come at once
		ip := fmt.Sprintf("203.0.113.%d", i)
		names = append(names, ip, ip)
	}
	for range 20 {
		checks := srv.checkHosts(t.Context(), names)
		if len(checks) != 200 {
			t.Fatalf("%d names checked", len(checks))
		}
		for n, c := range checks {
			if c.Name != n || c.DNS != "none" || len(c.Addrs) != 1 {
				t.Fatalf("%s: %+v", n, c)
			}
		}
	}
}
