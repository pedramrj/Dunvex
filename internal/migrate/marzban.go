package migrate

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
)

// Marzban keeps each user once, named by a user name. Its link is
// <prefix>/<XRAY_SUBSCRIPTION_PATH>/<token>, where the token carries the
// user name and the time it was made, signed with the key in its jwt table;
// a token made before the user was created, or before its link was revoked,
// no longer opens it.

func readMarzban(tabs map[string]*table, env map[string]string) (*Backup, error) {
	b := &Backup{Panel: Marzban}
	if t := tabs["jwt"]; t != nil && len(t.rows) > 0 {
		b.Secret = t.str(t.rows[0], "secret_key")
	}
	if b.Secret == "" {
		b.warn("noSecret")
	}

	// each user's VLESS (else VMess) id
	ids := map[int64]string{}
	rank := map[int64]int{}
	if t := tabs["proxies"]; t != nil {
		for _, row := range t.rows {
			uid := t.num(row, "user_id")
			typ := strings.ToLower(t.str(row, "type"))
			var s struct {
				ID string `json:"id"`
			}
			if json.Unmarshal([]byte(t.str(row, "settings")), &s) != nil || !isUUID(s.ID) {
				continue
			}
			r := 2
			if strings.Contains(typ, "vless") {
				r = 1
			}
			if old, ok := rank[uid]; !ok || r < old {
				ids[uid], rank[uid] = strings.ToLower(s.ID), r
			}
		}
	}

	t := tabs["users"]
	for _, row := range t.rows {
		name := t.str(row, "username")
		if name == "" {
			continue
		}
		status := strings.ToLower(t.str(row, "status"))
		status = strings.TrimPrefix(status, "userstatus.")
		u := User{Name: name, Key: strings.ToLower(name), UUID: ids[t.num(row, "id")], ResetPeriod: "none"}
		if b.Secret != "" { // the name says who it is only in this panel
			u.KeyMark = markOf(Marzban, b.Secret, u.Key)
			u.Marks = []string{u.KeyMark}
		}
		u.Enabled = status != "disabled"
		u.DataLimit = t.num(row, "data_limit")
		u.Used = t.num(row, "used_traffic")
		if status == "on_hold" || status == "onhold" {
			u.DurationDays = ceilDays(t.num(row, "on_hold_expire_duration"))
		} else if exp := t.num(row, "expire"); exp > 0 {
			u.ExpireAt = asMillis(exp) / 1000
		}
		strategy := strings.TrimPrefix(strings.ToLower(t.str(row, "data_limit_reset_strategy")), "userdatalimitresetstrategy.")
		if p, ok := resetOf(strategy); ok {
			u.ResetPeriod = p
		} else {
			b.warn("yearlyReset")
		}
		u.Note = t.str(row, "note")
		created := t.millis(row, "created_at")
		u.CreatedAt = created / 1000
		u.Since = created
		if rev := t.millis(row, "sub_revoked_at"); rev > u.Since {
			u.Since = rev
		}
		b.Users = append(b.Users, u)
	}

	// where the links were served: the .env of the backup archive, else a guess
	path := "/" + strings.Trim(envOr(env, "XRAY_SUBSCRIPTION_PATH", "sub"), "/") + "/"
	if rt, ok := routeFromURL(envOr(env, "XRAY_SUBSCRIPTION_URL_PREFIX", ""), FormatAuto); ok {
		rt.Path = normPath(strings.TrimSuffix(rt.Path, "/") + path)
		b.Routes = append(b.Routes, rt)
		return b, nil
	}
	port, _ := strconv.Atoi(envOr(env, "UVICORN_PORT", "8000"))
	if port <= 0 || port > 65535 {
		port = 8000
	}
	scheme := "http"
	if envOr(env, "UVICORN_SSL_CERTFILE", "") != "" || env == nil {
		scheme = "https"
	}
	b.Routes = append(b.Routes, Route{Scheme: scheme, Port: port, Path: path, Guess: true})
	return b, nil
}

func envOr(env map[string]string, k, def string) string {
	if v := strings.TrimSpace(env[k]); v != "" {
		return v
	}
	return def
}

// MarzbanUser reads a Marzban subscription token: the user name it was made
// for and when (unix milliseconds); ok is false when secret did not sign it.
func MarzbanUser(token, secret string) (name string, issued int64, ok bool) {
	if len(token) < 15 || secret == "" {
		return "", 0, false
	}
	if strings.HasPrefix(token, "eyJ") {
		return marzbanJWT(token, secret)
	}
	body, sig := token[:len(token)-10], token[len(token)-10:]
	sum := sha256.Sum256([]byte(body + secret))
	want := base64.URLEncoding.EncodeToString(sum[:])[:10]
	if subtle.ConstantTimeCompare([]byte(sig), []byte(want)) != 1 {
		return "", 0, false
	}
	raw, err := base64.URLEncoding.DecodeString(body + strings.Repeat("=", (4-len(body)%4)%4))
	if err != nil {
		return "", 0, false
	}
	s := string(raw)
	first, last := strings.Index(s, ","), strings.LastIndex(s, ",")
	if first <= 0 {
		return "", 0, false
	}
	ts, err := strconv.ParseInt(s[last+1:], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return s[:first], ts * 1000, true
}

// marzbanJWT reads Marzban's older token: a JWT (HS256) for "subscription".
func marzbanJWT(token, secret string) (string, int64, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", 0, false
	}
	var head struct {
		Alg string `json:"alg"`
	}
	if raw, err := base64.RawURLEncoding.DecodeString(parts[0]); err != nil || json.Unmarshal(raw, &head) != nil || head.Alg != "HS256" {
		return "", 0, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(parts[2])) {
		return "", 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", 0, false
	}
	var p struct {
		Sub    string  `json:"sub"`
		Access string  `json:"access"`
		Iat    float64 `json:"iat"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Access != "subscription" || p.Sub == "" {
		return "", 0, false
	}
	return p.Sub, int64(p.Iat) * 1000, true
}
