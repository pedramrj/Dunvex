package server

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// "New keys" is for a link or a config that got into the wrong hands: nothing
// the user had before may let anybody in afterwards.

// newKeys presses the button for a user and returns them as they were and are.
func newKeys(t *testing.T, st *store.Store, owner *client, id int64) (before, after *store.User) {
	t.Helper()
	before, err := st.UserByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if code, res := owner.do("POST", fmt.Sprintf("/users/%d/regenerate", id), nil); code != 200 {
		t.Fatalf("new keys: %d %v", code, res)
	}
	if after, err = st.UserByID(id); err != nil {
		t.Fatal(err)
	}
	return before, after
}

func TestNewKeysReplaceAllThatLetsAUserIn(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	abroad := &store.Node{Name: "abroad", Address: "203.0.113.20", Enabled: true}
	if err := st.CreateNode(abroad); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateInbound(&store.Inbound{NodeID: abroad.ID, Preset: "amneziawg", Port: 51821, Enabled: true, Params: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	ali := srv.newUser("ali")
	ali.UserKey, ali.DataLimit = util.SSKey(32), 5<<30
	if err := st.CreateUser(ali); err != nil {
		t.Fatal(err)
	}

	before, after := newKeys(t, st, owner, ali.ID)
	for what, keys := range map[string][2]string{
		"UUID":                  {before.UUID, after.UUID},
		"password":              {before.Password, after.Password},
		"subscription link":     {before.SubToken, after.SubToken},
		"private WireGuard key": {before.WGPrivate, after.WGPrivate},
		"public WireGuard key":  {before.WGPublic, after.WGPublic},
		"Velox key":             {before.UserKey, after.UserKey},
	} {
		if keys[1] == "" || len(keys[1]) != len(keys[0]) || keys[1] == keys[0] {
			t.Errorf("the %s was %q and is %q", what, keys[0], keys[1])
		}
	}
	if pub, err := util.WireGuardPublic(after.WGPrivate); err != nil || pub != after.WGPublic {
		t.Errorf("the new WireGuard keys are no pair: %q, want %q (%v)", after.WGPublic, pub, err)
	}
	if after.Name != "ali" || after.DataLimit != 5<<30 || after.WGIndex != before.WGIndex || !after.Enabled {
		t.Errorf("more than the keys changed: %+v", after)
	}

	sent := srv.desired(abroad).Users
	if len(sent) != 1 || sent[0].WGPublic != after.WGPublic || sent[0].WGPrivate != after.WGPrivate || sent[0].UUID != after.UUID || sent[0].Password != after.Password {
		t.Errorf("the server abroad is sent %+v", sent)
	}
}

// Whoever has read a user before the keys changed and saves them afterwards (the
// bot between two messages, the count of the traffic) saves the rest of it only.
func TestASaveDoesNotBringOldKeysBack(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	ali := srv.newUser("ali")
	if err := st.CreateUser(ali); err != nil {
		t.Fatal(err)
	}
	early, err := st.UserByID(ali.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, after := newKeys(t, st, owner, ali.ID)

	early.Note = "paid until March"
	if err := st.UpdateUser(early); err != nil {
		t.Fatal(err)
	}
	now, err := st.UserByID(ali.ID)
	if err != nil {
		t.Fatal(err)
	}
	if now.Note != "paid until March" {
		t.Errorf("the note is %q", now.Note)
	}
	if now.UUID != after.UUID || now.Password != after.Password || now.SubToken != after.SubToken || now.WGPublic != after.WGPublic || now.WGPrivate != after.WGPrivate {
		t.Errorf("old keys are back: %+v, want %+v", now, after)
	}
}

// When they cannot be saved the owner is told, and nothing is half changed.
func TestNewKeysThatCannotBeSaved(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	ali := srv.newUser("ali")
	if err := st.CreateUser(ali); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"users", "sub_aliases"} {
		if _, err := st.DB.Exec(`INSERT INTO sub_aliases(source,alias,user_id) VALUES('src-1','a',?) ON CONFLICT DO NOTHING`, ali.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB.Exec(`CREATE OR REPLACE FUNCTION refuse() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'no room'; END $$ LANGUAGE plpgsql`); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB.Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION refuse()`); err != nil {
			t.Fatal(err)
		}
		code, res := owner.do("POST", fmt.Sprintf("/users/%d/regenerate", ali.ID), nil)
		if code != 500 {
			t.Errorf("%s cannot be written: %d %v", table, code, res)
		}
		if now, err := st.UserByID(ali.ID); err != nil || now.UUID != ali.UUID || now.SubToken != ali.SubToken || now.WGPublic != ali.WGPublic {
			t.Errorf("%s cannot be written, and the keys are %+v (%v)", table, now, err)
		}
		if _, err := st.DB.Exec(`DROP TRIGGER refuse ON ` + table); err != nil {
			t.Fatal(err)
		}
	}
}

// answers opens an old panel's link as an app would and says whether it got a
// subscription.
func answers(srv *Server, port int, path string) bool {
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("User-Agent", "v2rayNG/1.10.2")
	w := httptest.NewRecorder()
	srv.serveOldPort(w, r, port)
	return w.Code == 200 && w.Header().Get("Subscription-Userinfo") != ""
}

// The link another panel gave a user opens their configs here. After new keys it
// opens nothing, and stays so when that panel's links are closed, and when its
// backup is given again: the user is known by it all the same.
func TestNewKeysEndTheLinkOfTheOldPanel(t *testing.T) {
	const random = "k3v9x2m1q8w7e5r4"
	for what, c := range map[string]struct {
		file func(t *testing.T) string
		link string
	}{
		"Hiddify": {func(t *testing.T) string {
			return hiddifyFile(t, "old.example.com", oldUser{"ali", uuidOf(1), "", 5}, oldUser{"mina", uuidOf(2), "", 6})
		}, "/oldpath/" + uuidOf(1) + "/"},
		"3X-UI": {func(t *testing.T) string {
			return xuiFile(t, oldUser{"ali", random, uuidOf(1), 5}, oldUser{"mina", "m" + random[1:], uuidOf(2), 6})
		}, "/sub/" + random},
	} {
		t.Run(what, func(t *testing.T) {
			srv, st, owner, _ := safetyServer(t)
			srv.dom.noKick = true
			t.Cleanup(srv.CloseOldLinks)
			file := c.file(t)
			hers := strings.NewReplacer(uuidOf(1), uuidOf(2), random, "m"+random[1:]).Replace(c.link)
			look := func(when string, his, her bool) {
				t.Helper()
				port := srv.oldSources()[0].Routes[0].Port
				if got := answers(srv, port, c.link); got != his {
					t.Errorf("%s: ali's old link opens: %v", when, got)
				}
				if got := answers(srv, port, hers); got != her {
					t.Errorf("%s: mina's old link opens: %v", when, got)
				}
			}
			again := func(when string) {
				t.Helper()
				prev, res := owner.bring(file, "")
				if got := figures(prev, "here", "clashes") + " " + figures(res, "created", "linked"); got != "here=2 clashes=0 created=0 linked=2" {
					t.Errorf("%s: %s", when, got)
				}
			}

			owner.bring(file, "")
			look("after the import", true, true)
			ali, err := st.UserByName("ali")
			if err != nil {
				t.Fatal(err)
			}
			newKeys(t, st, owner, ali.ID)
			look("after new keys", false, true)
			again("the backup again")
			look("after the backup again", false, true)
			owner.closeLinks()
			again("the backup after the links were closed")
			look("after the links were closed and the backup came again", false, true)
		})
	}
}

// The owner said that somebody of the old panel is his ali. New keys end that old link as well, also when
// its panel's links were closed before (v1.46 kept nothing of one that opened him by that answer only), and
// when it only comes in after them: those subscriptions were off in the first backup. Its id may be 3X-UI's
// own, or a short one typed there by hand.
func TestNewKeysEndAnOldLinkThatIsNotOpen(t *testing.T) {
	type how struct {
		here, closed, v146 bool // ali was here before the backup, its links were closed then, by v1.46
	}
	empty := oneServer(t)
	for what, c := range map[string]how{
		"closed before":          {here: true, closed: true},
		"closed before by v1.46": {here: true, closed: true, v146: true},
		"off in the backup":      {},
	} {
		for _, link := range []string{"k3v9x2m1q8w7e5r4", "ali-1403"} {
			t.Run(what+", "+link, func(t *testing.T) {
				srv, st, owner := empty(t)
				who := oldUser{"ali", link, uuidOf(1), 5}
				if c.here {
					if err := st.CreateUser(srv.newUser("ali")); err != nil {
						t.Fatal(err)
					}
				}
				on := xuiBackup(t, "vless", "id", panelA, who)
				if c.closed {
					owner.bring(on, "")
					owner.closeLinks()
				} else {
					owner.bring(xuiBackup(t, "vless", "id", panelA+subsOff, who), "")
				}
				if c.v146 {
					if _, err := st.DB.Exec(`DELETE FROM sub_aliases WHERE source LIKE 'ended:%'`); err != nil {
						t.Fatal(err)
					}
				}
				ali, err := st.UserByName("ali")
				if err != nil {
					t.Fatal(err)
				}
				newKeys(t, st, owner, ali.ID)
				owner.bring(on, "")
				if srcs := srv.oldSources(); len(srcs) != 1 || st.AliasUser(srcs[0].ID, link) != ali.ID {
					t.Fatalf("the link did not come in for ali: %+v", srcs)
				}
				if answers(srv, srv.oldSources()[0].Routes[0].Port, "/sub/"+link) {
					t.Error("the old link opens ali with the new keys")
				}
			})
		}
	}
}

// Marzban says from when on a user's links are good. That is about its own links: another panel, where
// somebody of the same name is the same person here, has links of its own, and those go on opening them.
// Only new keys end all of them.
func TestATimeOfOnePanelEndsNoLinkOfAnother(t *testing.T) {
	const first = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff" // the first panel's key: not oldSecret
	marzban := func(secret, created string, id int) string {
		file := filepath.Join(t.TempDir(), "db.sqlite3")
		writeSQLite(t, file,
			`CREATE TABLE jwt (id INTEGER PRIMARY KEY, secret_key VARCHAR(64))`, `INSERT INTO jwt VALUES (1,'`+secret+`')`,
			`CREATE TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(34), status VARCHAR(8), used_traffic BIGINT, data_limit BIGINT, created_at DATETIME)`,
			`CREATE TABLE proxies (id INTEGER PRIMARY KEY, user_id INTEGER, type VARCHAR(11), settings JSON)`,
			`INSERT INTO users VALUES (1,'ali_reza','active',0,0,'`+created+`')`, fmt.Sprintf(`INSERT INTO proxies VALUES (1,1,'VLESS','{"id":"%s"}')`, uuidOf(id)))
		return file
	}
	empty := oneServer(t)
	for _, second := range []struct {
		what, link string
		file       func(id int) string
	}{
		{"another Marzban", oldTokAli, func(id int) string { return marzban(oldSecret, "2023-01-01 10:00:00", id) }}, // the link is of November 2023
		{"a 3X-UI", "ali_reza", func(id int) string {
			return xuiBackup(t, "vless", "id", panelA, oldUser{"ali_reza", "ali_reza", uuidOf(id), 5})
		}},
	} {
		for what, c := range map[string]struct {
			here, closed bool // ali_reza was here before both; the first panel's links were closed before the second came
			id           int  // 1: the same person by his UUID, 2: because the owner said so
			keys         bool // new keys in between
		}{
			"by the UUID":                 {id: 1},
			"by the answer":               {id: 2},
			"by the answer, twice":        {here: true, id: 2},
			"the first closed":            {closed: true, id: 1},
			"the first closed, by answer": {here: true, closed: true, id: 2},
			"new keys":                    {id: 1, keys: true},
			"new keys, the first closed":  {here: true, closed: true, id: 2, keys: true},
		} {
			t.Run(second.what+", "+what, func(t *testing.T) {
				srv, st, owner := empty(t)
				if c.here {
					if err := st.CreateUser(srv.newUser("ali_reza")); err != nil {
						t.Fatal(err)
					}
				}
				owner.bring(marzban(first, "2025-02-01 10:00:00", 1), "")
				if c.closed {
					owner.closeLinks()
				}
				ali, err := st.UserByName("ali_reza")
				if err != nil {
					t.Fatal(err)
				}
				for i := range 2 { // the same backup twice
					owner.bring(second.file(c.id), "")
					for _, src := range srv.oldSources() {
						if src.Secret == first {
							continue
						}
						if st.AliasUser(src.ID, "ali_reza") != ali.ID {
							t.Fatal("the link did not come in for ali_reza")
						}
						if got := answers(srv, src.Routes[0].Port, src.Routes[0].Path+second.link); got == (c.keys && i > 0) {
							t.Errorf("round %d: his link of the second panel opens: %v", i, got)
						}
					}
					if c.keys {
						newKeys(t, st, owner, ali.ID)
					}
				}
			})
		}
	}
}

// Marzban's links say when they were made: new keys end those made before, as
// "revoke subscription" does there.
func TestNewKeysEndMarzbansOlderLinks(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	srv.dom.noKick = true
	t.Cleanup(srv.CloseOldLinks)
	prev, _ := owner.bring(marzbanFile(t, oldUser{"ali_reza", "", "", 5}), "")
	if len(srv.oldSources()) != 1 || len(srv.oldSources()[0].Routes) == 0 {
		t.Fatalf("where the links came in is not known: %v", prev)
	}
	port, path := srv.oldSources()[0].Routes[0].Port, srv.oldSources()[0].Routes[0].Path
	if !answers(srv, port, path+oldTokAli) {
		t.Fatal("ali's old link opens nothing")
	}
	ali, err := st.UserByName("ali_reza")
	if err != nil {
		t.Fatal(err)
	}
	newKeys(t, st, owner, ali.ID)
	if answers(srv, port, path+oldTokAli) {
		t.Error("the link made before the new keys still opens ali")
	}
}
