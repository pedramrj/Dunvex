package server

import (
	"strconv"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// With wallets on, a reseller with an empty wallet gets no more service
// through any free path (the editor, the reset button, bulk actions); harmless
// edits stay free, and the owner can allow a reseller free changes.
func TestResellerWalletPolicy(t *testing.T) {
	_, st, owner, base := safetyServer(t)
	if err := billing.SaveSettings(st, billing.Settings{Wallet: true, OrderHours: 24}); err != nil {
		t.Fatal(err)
	}
	code, out := owner.do("POST", "/admins", map[string]any{"username": "rs", "password": "reseller-1", "role": "reseller", "maxUsers": 10, "maxData": 100 << 30})
	if code != 200 {
		t.Fatalf("create reseller: %d %v", code, out)
	}
	rsID := int64(out["id"].(float64))
	u := &store.User{Name: "cust", UUID: util.UUID(), Password: util.RandomString(16), SubToken: util.RandomString(20), Enabled: true,
		DataLimit: 10 << 30, ExpireAt: time.Now().Unix() + 5*86400, OwnerID: rsID, ResetPeriod: "none"}
	st.CreateUser(u)
	id := strconv.FormatInt(u.ID, 10)
	rs := newClient(t, base)
	if code, _ := rs.do("POST", "/login", map[string]string{"username": "rs", "password": "reseller-1"}); code != 200 {
		t.Fatal("reseller login")
	}
	refused := map[string]func() int{
		"more data":     func() int { c, _ := rs.do("PUT", "/users/"+id, map[string]any{"dataLimit": 20 << 30}); return c },
		"no data limit": func() int { c, _ := rs.do("PUT", "/users/"+id, map[string]any{"dataLimit": 0}); return c },
		"later expiry": func() int {
			c, _ := rs.do("PUT", "/users/"+id, map[string]any{"expireAt": time.Now().Unix() + 60*86400})
			return c
		},
		"reset usage": func() int { c, _ := rs.do("POST", "/users/"+id+"/reset", nil); return c },
		"bulk extend": func() int {
			c, _ := rs.do("POST", "/users/bulk", map[string]any{"ids": []int64{u.ID}, "action": "extend", "days": 30})
			return c
		},
		"bulk reset": func() int {
			c, _ := rs.do("POST", "/users/bulk", map[string]any{"ids": []int64{u.ID}, "action": "reset"})
			return c
		},
	}
	for name, try := range refused {
		if c := try(); c != 402 {
			t.Errorf("%s: %d, want 402", name, c)
		}
	}
	if cur, _ := st.UserByID(u.ID); cur.DataLimit != 10<<30 || cur.ExpireAt != u.ExpireAt {
		t.Fatalf("a refused change was saved: %+v", cur)
	}
	// harmless edits stay free
	if c, _ := rs.do("PUT", "/users/"+id, map[string]any{"note": "called on Monday", "dataLimit": 5 << 30}); c != 200 {
		t.Errorf("a note and a lower limit: %d", c)
	}
	// the owner allows this reseller free changes
	if c, _ := owner.do("PUT", "/admins/"+strconv.FormatInt(rsID, 10), map[string]any{"freeChanges": true}); c != 200 {
		t.Fatalf("allow free changes: %d", c)
	}
	if c, _ := rs.do("PUT", "/users/"+id, map[string]any{"dataLimit": 20 << 30}); c != 200 {
		t.Errorf("with free changes allowed: %d", c)
	}
	// owners are never held to it
	if c, _ := owner.do("POST", "/users/"+id+"/reset", nil); c != 200 {
		t.Errorf("owner reset: %d", c)
	}
}
