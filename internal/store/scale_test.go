package store

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestScaleCost times what a big panel does most: DUNVEX_TEST_SCALE=20000 go
// test -run TestScaleCost -v ./internal/store. It checks only that the work is
// done; the times are for reading.
func TestScaleCost(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("DUNVEX_TEST_SCALE"))
	if n <= 0 {
		t.Skip("set DUNVEX_TEST_SCALE=<users> to time the collector, a full user read and a backup")
	}
	st := openTest(t)
	start := time.Now()
	for i := 0; i < n; i++ {
		u := &User{Name: fmt.Sprintf("user-%06d", i), UUID: fmt.Sprintf("uuid-%d", i), SubToken: fmt.Sprintf("tok-%d", i),
			Enabled: true, Tags: []string{"vip"}, InboundIDs: []int64{1, 2}}
		if err := st.CreateUser(u); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d users created one by one in %v", n, time.Since(start).Round(time.Millisecond))
	traffic := map[int64]Traffic{}
	for id := int64(1); id <= int64(n); id++ {
		traffic[id] = Traffic{Up: 1000, Down: 5000}
	}
	for tick := 0; tick < 3; tick++ {
		start = time.Now()
		if err := st.AddTraffic(time.Now(), traffic, map[int64]Traffic{1: {Up: 1}}); err != nil {
			t.Fatal(err)
		}
		t.Logf("one collector tick, all %d users with traffic: %v", n, time.Since(start).Round(time.Millisecond))
	}
	start = time.Now()
	users, err := st.Users()
	if err != nil || len(users) != n {
		t.Fatalf("users: %d %v", len(users), err)
	}
	t.Logf("Users() read all %d in %v", n, time.Since(start).Round(time.Millisecond))
	if st.CheckTools() == nil {
		start = time.Now()
		file := t.TempDir() + "/scale.dump"
		if err := st.Backup(file); err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(file)
		t.Logf("pg_dump backup: %v, %d KB", time.Since(start).Round(time.Millisecond), fi.Size()>>10)
	}
}
