package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// New keys change all that lets a user in, and nothing else. A field that comes to User later
// has to be put on one of the two sides here.
func TestNewKeysChangeEveryKey(t *testing.T) {
	keys := []string{"UUID", "Password", "SubToken", "WGPrivate", "WGPublic", "UserKey"}
	others := strings.Fields(`ID Name Enabled DataLimit UsedUp UsedDown LifetimeUsed ExpireAt DurationDays FirstUseAt ResetPeriod
		LastResetAt InboundIDs Note WGIndex CreatedAt LastOnlineAt IPLimit PausedUntil OwnerID TGChat Notified Tags Region
		RegionSeen Lang TZ ResetUsage`)
	st := openTest(t)
	u := &User{Name: "sara", Enabled: true, DataLimit: 1 << 30, ExpireAt: 2e9, DurationDays: 30, Note: "a note", IPLimit: 2, Tags: []string{"vip"}, UserKey: "a key"}
	u.GiveKeys()
	if err := st.CreateUser(u); err != nil {
		t.Fatal(err)
	}
	before, err := st.UserByID(u.ID)
	if err == nil {
		err = st.NewKeys(u)
	}
	after, e := st.UserByID(u.ID)
	if err = errors.Join(err, e); err != nil {
		t.Fatal(err)
	}
	was, is := reflect.ValueOf(*before), reflect.ValueOf(*after)
	for i := range was.NumField() {
		name := was.Type().Field(i).Name
		key := slices.Contains(keys, name)
		if key == slices.Contains(others, name) {
			t.Errorf("%s: does it let the user in? New keys have to change it then", name)
		}
		if same := reflect.DeepEqual(was.Field(i).Interface(), is.Field(i).Interface()); same == key {
			t.Errorf("%s: the same as before: %v", name, same)
		}
	}
}

// New keys ended a link that opened the user only because the owner had said so. Once the links
// of that panel are closed nothing says any more whose it was, but it stays ended: the same
// answer to the same backup does not have it open the user again.
func TestAnEndedLinkStaysEndedOverAClosing(t *testing.T) {
	for _, first := range []string{"new keys, then the closing", "the closing, then new keys"} {
		st, bring, _ := aliasBook(t)
		ali := &User{Name: "ali", UUID: "a", SubToken: "a"}
		bring("one", Imported{User: ali, Marks: []string{"ali"}})
		join := func(link string) {
			bring("one", Imported{User: ali, Alias: link, Existing: true, Joined: true, Marks: []string{"another ali", "of " + link}, KeyMark: "of " + link})
		}
		closed := func() {
			if err := st.CloseAliases("one", "closed:here"); err != nil {
				t.Fatal(err)
			}
		}
		join("old")
		if strings.HasPrefix(first, "the closing") {
			closed()
		}
		if err := st.NewKeys(ali); err != nil {
			t.Fatal(err)
		}
		join("newer") // this one came in after the new keys
		closed()
		if _, _, err := st.UserByAlias("closed:here", "old"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: whose it was is still known: %v", first, err)
		}
		join("old")
		join("newer")
		for link, ended := range map[string]bool{"old": true, "newer": false} {
			if _, since, err := st.UserByAlias("one", link); err != nil || since > 0 != ended {
				t.Errorf("%s: %s ended at %d, want ended: %v (%v)", first, link, since, ended, err)
			}
		}
	}
}

// New keys come while somebody opens an old link: it leads to the keys from before, or to
// nobody, and never to the new ones.
func TestAnOldLinkWhileTheKeysChange(t *testing.T) {
	st, bring, _ := aliasBook(t)
	ali := &User{Name: "ali", UUID: "a", SubToken: "a"}
	bring("one", Imported{User: ali, Alias: "old", Marks: []string{"ali"}})
	tx, err := st.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`LOCK TABLE users IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	type found struct {
		u     *User
		since int64
		err   error
	}
	link := make(chan found, 1)
	go func() {
		u, since, err := st.UserByAlias("one", "old")
		link <- found{u, since, err}
	}()
	for n, i := 0, 0; n == 0; i++ { // until it wants to read the user
		if time.Sleep(20 * time.Millisecond); i > 500 {
			t.Fatal("it does not come to the user")
		}
		st.DB.QueryRow(`SELECT count(*) FROM pg_locks WHERE NOT granted AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`).Scan(&n)
	}
	for _, q := range []string{`UPDATE users SET uuid='new' WHERE id=?`, `UPDATE sub_aliases SET since=1000, renewed=1000 WHERE user_id=?`} {
		if _, err := tx.Exec(q, ali.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := <-link; got.err != nil || got.u.UUID == "new" != (got.since == 1000) {
		t.Errorf("the link leads to the keys %q, and is ended at %d (%v)", got.u.UUID, got.since, got.err)
	}
}

// The clock of the old panel was ahead when it ended a link, or that of this server was once:
// new keys do not open it again. And who was deleted meanwhile gets none.
func TestNewKeysOpenNothing(t *testing.T) {
	st, bring, _ := aliasBook(t)
	ahead := time.Now().Add(24 * time.Hour).UnixMilli()
	ali := &User{Name: "ali", UUID: "a", SubToken: "a"}
	bring("one", Imported{User: ali, Alias: "old", Since: ahead, Marks: []string{"ali"}})
	if err := st.NewKeys(ali); err != nil {
		t.Fatal(err)
	}
	if _, since, err := st.UserByAlias("one", "old"); err != nil || since != ahead {
		t.Errorf("links from before %d open him, want %d (%v)", since, ahead, err)
	}
	if err := st.DeleteUser(ali.ID); err != nil {
		t.Fatal(err)
	}
	if was := *ali; !errors.Is(st.NewKeys(ali), ErrNotFound) || !reflect.DeepEqual(was, *ali) {
		t.Errorf("he is deleted, and has new keys: %+v", ali)
	}
}

// Somebody comes in without their link (it was not open there), or v1.46 closed it. New keys end it
// all the same: it is known by its mark when it comes in later. Another link of theirs opens.
func TestALinkThatComesAfterNewKeys(t *testing.T) {
	st, bring, _ := aliasBook(t)
	ali := &User{Name: "ali", UUID: "a", SubToken: "a"}
	bring("one", Imported{User: ali, Marks: []string{"ali", "his link"}})
	if err := st.NewKeys(ali); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the same backup twice
		bring("one", Imported{User: ali, Existing: true, Marks: []string{"ali", "his link"}, Alias: "k3v9", KeyMark: "his link"})
		if _, since, err := st.UserByAlias("one", "k3v9"); err != nil || since == 0 {
			t.Errorf("his old link opens him with the new keys (%v)", err)
		}
	}
	bring("one", Imported{User: ali, Existing: true, Marks: []string{"ali", "his other link"}, Alias: "m1q8", KeyMark: "his other link"})
	if _, since, err := st.UserByAlias("one", "m1q8"); err != nil || since != 0 {
		t.Errorf("the link that he got there later is ended at %d (%v)", since, err)
	}
	// of a link that has no mark of its own nothing says that it is a later one: it is ended, too
	bring("one", Imported{User: ali, Existing: true, Marks: []string{"ali"}, Alias: "short"})
	if _, since, err := st.UserByAlias("one", "short"); err != nil || since == 0 {
		t.Errorf("a link that nothing is known of opens him with the new keys (%v)", err)
	}
	// the link of somebody else is not his
	mina := &User{Name: "mina", UUID: "m", SubToken: "m"}
	bring("two", Imported{User: mina, Alias: "k3v9", Marks: []string{"his link"}, KeyMark: "his link"})
	if _, since, err := st.UserByAlias("two", "k3v9"); err != nil || since != 0 {
		t.Errorf("mina's link is ended at %d (%v)", since, err)
	}
}
