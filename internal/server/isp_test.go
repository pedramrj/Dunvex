package server

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// A week of one operator's days becomes each path's rank: one that carries
// megabytes a day for its users is good, one where a few users barely move
// anything is weak, a little data says nothing; and the configs are ordered
// good (best first), then unknown (as they were), then weak.
func TestRankAndOrder(t *testing.T) {
	today := int64(20000)
	days := []store.ISPDay{
		{Day: today, Inbound: 1, Via: 0, Who: 2, Bytes: 40 << 20},     // 20 MB per user: good
		{Day: today - 1, Inbound: 2, Via: 7, Who: 3, Bytes: 12 << 20}, // through relay 7: good
		{Day: today, Inbound: 3, Via: 0, Who: 2, Bytes: 100 << 10},    // 50 KB per user…
		{Day: today - 1, Inbound: 3, Via: 0, Who: 2, Bytes: 60 << 10}, // …over 4 user-days: weak
		{Day: today, Inbound: 4, Via: 0, Who: 1, Bytes: 300 << 10},    // too little to say
	}
	r := rankDays(days, today)
	want := map[pathKey]string{{1, 0}: "good", {2, 7}: "good", {3, 0}: "weak", {4, 0}: ""}
	for p, c := range want {
		if r[p].Class != c {
			t.Fatalf("%v: %q (%+v), want %q", p, r[p].Class, r[p], c)
		}
	}
	if r[pathKey{1, 0}].PerDay <= r[pathKey{2, 7}].PerDay {
		t.Fatalf("the 20 MB path should rank above the 4 MB one: %+v %+v", r[pathKey{1, 0}], r[pathKey{2, 7}])
	}

	// configs as the panel lists them: 3 (weak), 9 (unknown), 2 via 7, 2 straight (unknown), 1
	list := []pathKey{{3, 0}, {9, 0}, {2, 7}, {2, 0}, {1, 0}}
	idx := ispOrder(len(list), func(i int) pathKey { return list[i] }, r)
	var got []pathKey
	for _, i := range idx {
		got = append(got, list[i])
	}
	exp := []pathKey{{1, 0}, {2, 7}, {9, 0}, {2, 0}, {3, 0}}
	for i := range exp {
		if got[i] != exp[i] {
			t.Fatalf("order %v, want %v", got, exp)
		}
	}
	// nothing known: the panel's order stays
	if idx := ispOrder(3, func(i int) pathKey { return pathKey{int64(i), 0} }, nil); idx[0] != 0 || idx[2] != 2 {
		t.Fatalf("order without data %v", idx)
	}
}
