package store

import (
	"fmt"
	"maps"
	"testing"
)

// aliasBook is a store whose rows of old links are looked at by source.
func aliasBook(t *testing.T) (st *Store, bring func(source string, it Imported), check func(when string, want map[string]map[string]int64)) {
	st = openTest(t)
	bring = func(source string, it Imported) {
		t.Helper()
		if err := st.ImportUsers(source, []Imported{it}, nil); err != nil {
			t.Fatal(err)
		}
	}
	check = func(when string, want map[string]map[string]int64) {
		t.Helper()
		got, err := st.Aliases()
		if err != nil || !maps.EqualFunc(got, want, maps.Equal[map[string]int64, map[string]int64]) {
			t.Errorf("%s: %v, want %v (%v)", when, got, want, err)
		}
	}
	return st, bring, check
}

// What ties people from another panel to a user here only because the owner said
// so is kept apart, and gives way once they have a user of their own.
func TestMarksOfPeopleTheOwnerJoined(t *testing.T) {
	st, bring, check := aliasBook(t)
	type rows = map[string]map[string]int64
	ali, reza := &User{Name: "ali", UUID: "a", SubToken: "a"}, &User{Name: "reza", UUID: "r", SubToken: "r"}
	bring("src", Imported{User: ali, Marks: []string{"ali"}})
	bring("src", Imported{User: ali, Existing: true, Joined: true, Marks: []string{"reza", "reza's link"}})
	bring("", Imported{User: ali, Existing: true, Joined: true, Marks: []string{"reza"}})
	check("joined", rows{Marks: {"ali": ali.ID}, Joined + "src": {"reza": ali.ID, "reza's link": ali.ID}, Joined: {"reza": ali.ID}})

	bring("other", Imported{User: reza, Marks: []string{"reza"}})
	check("a user of his own", rows{Marks: {"ali": ali.ID, "reza": reza.ID}, Joined + "src": {"reza's link": ali.ID}})
	bring("src", Imported{User: ali, Existing: true, Joined: true, Marks: []string{"reza"}})
	check("joined to somebody else", rows{Marks: {"ali": ali.ID, "reza": reza.ID}, Joined + "src": {"reza's link": ali.ID}})

	if err := st.DeleteUser(ali.ID); err != nil {
		t.Fatal(err)
	}
	check("ali is deleted", rows{Marks: {"reza": reza.ID}})
}

// Closing old links keeps whose they were, by where they came in. Of a link that
// opened a user only because the owner said so nothing is kept, but the answer is.
func TestClosedLinksAreRemembered(t *testing.T) {
	st, bring, check := aliasBook(t)
	type rows = map[string]map[string]int64
	ali, mina := &User{Name: "ali", UUID: "a", SubToken: "a"}, &User{Name: "mina", UUID: "m", SubToken: "m"}
	bring("one", Imported{User: ali, Alias: "1", Marks: []string{"ali"}})
	bring("one", Imported{User: mina, Alias: "2", Marks: []string{"mina"}})
	join := func(source, link string) {
		t.Helper()
		bring(source, Imported{User: ali, Alias: link, Existing: true, Joined: true, Marks: []string{"another ali"}})
	}
	join("one", "1") // the other one has the same link: it was ali's before, and stays his
	join("one", "3")
	join("one", "3") // the same file again
	open := rows{Marks: {"ali": ali.ID, "mina": mina.ID}, "one": {"1": ali.ID, "2": mina.ID, "3": ali.ID},
		Lent + "one": {"3": ali.ID}, Joined + "one": {"another ali": ali.ID}}
	check("open", open)
	bring("two", Imported{User: mina, Alias: "2", Existing: true})
	open["two"] = map[string]int64{"2": mina.ID}

	shut := func(source, as string) {
		t.Helper()
		if err := st.CloseAliases(source, as); err != nil {
			t.Fatal(err)
		}
	}
	shut("one", "closed:here")
	closed := rows{Marks: open[Marks], "two": open["two"], "closed:here": {"1": ali.ID, "2": mina.ID}, Joined: {"another ali": ali.ID},
		fmt.Sprint(ended, ali.ID): {"3": ali.ID}} // for new keys to end it
	check("closed", closed)

	bring("three", Imported{User: mina, Alias: "1", Existing: true, Marks: []string{"mina"}})
	shut("three", "closed:here")
	closed["closed:here"]["1"] = mina.ID
	check("closed again: who had it last", closed)
	shut("three", "closed:here")
	check("closed twice", closed)

	// who is known by more than an answer has their link for good
	join("four", "3")
	bring("four", Imported{User: ali, Alias: "3", Existing: true, Marks: []string{"another ali"}})
	check("the link is his own", rows{Marks: {"ali": ali.ID, "mina": mina.ID, "another ali": ali.ID}, "two": open["two"], "closed:here": closed["closed:here"], "four": {"3": ali.ID},
		fmt.Sprint(ended, ali.ID): {"3": ali.ID}})
}
