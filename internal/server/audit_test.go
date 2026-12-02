package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// Every change is in the audit trail with who did it and what changed;
// refused attempts are too; no secret is ever written down.
func TestAuditTrail(t *testing.T) {
	_, st, owner, base := safetyServer(t)
	code, out := owner.do("POST", "/users", map[string]any{"name": "ali", "dataLimit": 10 << 30, "password": "user-secret-pw"})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	u, err := st.UserByName("ali")
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(u.ID, 10)
	if code, _ := owner.do("PUT", "/users/"+id, map[string]any{"dataLimit": 20 << 30, "note": "upgraded"}); code != 200 {
		t.Fatal("update")
	}
	if code, _ := owner.do("PUT", "/account/password", map[string]any{"currentPassword": "owner-pass-1", "newPassword": "owner-pass-2-long"}); code >= 500 {
		t.Fatal("password change")
	}
	_, out = owner.do("POST", "/account/keys", map[string]any{"name": "dash", "readOnly": true})
	ro := out["token"].(string)
	req, _ := http.NewRequest("POST", base+"/dunvex/api/users", strings.NewReader(`{"name":"nope"}`))
	req.Header.Set("Authorization", "Bearer "+ro)
	req.Header.Set("Content-Type", "application/json")
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}

	list, err := st.Audit(store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var upd, denied *store.AuditEntry
	for i := range list {
		e := &list[i]
		if e.Route == "PUT /users/{id}" {
			upd = e
		}
		if e.Result == "denied" && strings.HasPrefix(e.Via, "key:") {
			denied = e
		}
	}
	if upd == nil || upd.Actor != "boss" || upd.Via != "session" || !strings.Contains(upd.Target, "(ali)") ||
		!strings.Contains(upd.Changes, "dataLimit: 10737418240 → 21474836480") || !strings.Contains(upd.Changes, `note: "" → "upgraded"`) {
		t.Errorf("the update's line: %+v", upd)
	}
	if denied == nil || denied.Status != 403 || !strings.Contains(denied.Detail, "read-only") {
		t.Errorf("the refused key's line: %+v", denied)
	}
	all, _ := json.Marshal(list)
	for _, secret := range []string{"user-secret-pw", "owner-pass-1", "owner-pass-2-long", ro} {
		if strings.Contains(string(all), secret) {
			t.Errorf("a secret reached the audit trail: %q", secret)
		}
	}

	// the owner reads it, also as CSV
	if code, out := owner.do("GET", "/audit?q=ali", nil); code != 200 || len(out["entries"].([]any)) == 0 {
		t.Errorf("GET /audit: %d %v", code, out)
	}
	req, _ = http.NewRequest("GET", base+"/dunvex/api/audit?format=csv", nil)
	for _, c := range owner.hc.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.HasPrefix(string(b), "time (UTC),actor") || !strings.Contains(string(b), "PUT /users/{id}") {
		t.Errorf("CSV: %d %.200s", res.StatusCode, b)
	}
}
