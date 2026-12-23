package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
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
	st, bring, _ := aliasBook(t)
	ali := &User{Name: "ali", UUID: "a", SubToken: "a"}
	bring("one", Imported{User: ali, Marks: []string{"ali"}})
	join := func(link string) {
		bring("one", Imported{User: ali, Alias: link, Existing: true, Joined: true, Marks: []string{"another ali"}})
	}
	join("old")
	if err := st.NewKeys(ali); err != nil {
		t.Fatal(err)
	}
	join("newer") // this one came in after the new keys
	if err := st.CloseAliases("one", "closed:here"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UserByAlias("closed:here", "old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("whose it was is still known: %v", err)
	}
	join("old")
	join("newer")
	for link, ended := range map[string]bool{"old": true, "newer": false} {
		if _, since, err := st.UserByAlias("one", link); err != nil || since > 0 != ended {
			t.Errorf("%s: ended at %d, want ended: %v (%v)", link, since, ended, err)
		}
	}
}
