package store

import (
	"maps"
	"testing"
)

// What ties people from another panel to a user here only because the owner said
// so is kept apart, and gives way once they have a user of their own.
func TestMarksOfPeopleTheOwnerJoined(t *testing.T) {
	st := openTest(t)
	bring := func(it Imported) {
		t.Helper()
		if err := st.ImportUsers("src", []Imported{it}, nil); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, known, joined map[string]int64) {
		t.Helper()
		for source, want := range map[string]map[string]int64{Marks: known, Joined: joined} {
			if got, err := st.SourceAliases(source); err != nil || !maps.Equal(got, want) {
				t.Errorf("%s: %s are %v, want %v (%v)", when, source, got, want, err)
			}
		}
	}
	ali, reza := &User{Name: "ali", UUID: "a", SubToken: "a"}, &User{Name: "reza", UUID: "r", SubToken: "r"}
	bring(Imported{User: ali, Marks: []string{"ali"}})
	bring(Imported{User: ali, Existing: true, Joined: true, Marks: []string{"reza", "reza's link"}})
	check("joined", map[string]int64{"ali": ali.ID}, map[string]int64{"reza": ali.ID, "reza's link": ali.ID})

	bring(Imported{User: reza, Marks: []string{"reza"}})
	check("a user of his own", map[string]int64{"ali": ali.ID, "reza": reza.ID}, map[string]int64{"reza's link": ali.ID})
	bring(Imported{User: ali, Existing: true, Joined: true, Marks: []string{"reza"}})
	check("joined to somebody else", map[string]int64{"ali": ali.ID, "reza": reza.ID}, map[string]int64{"reza's link": ali.ID})

	if err := st.DeleteUser(ali.ID); err != nil {
		t.Fatal(err)
	}
	check("ali is deleted", map[string]int64{"reza": reza.ID}, map[string]int64{})
}
