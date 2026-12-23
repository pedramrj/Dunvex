package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"regexp"
	"strings"
	"time"
)

// Hiddify Manager's backup is a JSON file: its users (named by UUID), its
// domains and its settings ("hconfigs"). A user's link is
// https://<domain>/<proxy_path_client>/<uuid>/ (plus what the app asks for).

const gib = 1 << 30

func readHiddify(path string) (*Backup, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	type rows = []json.RawMessage // counted, not read
	var doc struct {
		Users     []map[string]any `json:"users"`
		Domains   []map[string]any `json:"domains"`
		Hconfigs  json.RawMessage  `json:"hconfigs"`
		Childs    []map[string]any `json:"childs"`
		Admins    rows             `json:"admin_users"`
		Proxies   rows             `json:"proxies"`
		Templates rows             `json:"proxy_templates"`
		Customs   rows             `json:"custom_proxies"`
		Outbounds rows             `json:"outbounds"`
		Servers   rows             `json:"server_ips"`
		Certs     rows             `json:"tls_store"`
		Tags      rows             `json:"tags"`
	}
	if err := json.NewDecoder(f).Decode(&doc); err != nil {
		return nil, fmt.Errorf("the JSON file cannot be read: %w", err)
	}
	if doc.Users == nil || len(doc.Hconfigs) == 0 {
		return nil, errors.New("the JSON file is not a Hiddify Manager backup (it has no users and settings)")
	}
	b := &Backup{Panel: Hiddify}
	// the backup does not say when it was made: not before the last time
	// anything happened to one of its users, and little after that
	var made int64
	for _, m := range doc.Users {
		made = max(made, asMillis(m["last_online"]), asMillis(m["last_reset_time"]), asMillis(m["start_date"]))
	}
	made = min(made, time.Now().UnixMilli())
	noID, telegram, keys := 0, 0, 0
	for _, m := range doc.Users {
		if asBool(m["deleted"], false) {
			b.Skipped++
			continue
		}
		id := strings.ToLower(asString(m["uuid"]))
		if !isUUID(id) {
			noID++
			continue
		}
		if asInt(m["telegram_id"]) != 0 {
			telegram++
		}
		if asString(m["wg_pk"]) != "" || asString(m["ed25519_private_key"]) != "" {
			keys++
		}
		b.Users = append(b.Users, hiddifyUser(m, id, made))
	}

	// the ids that name the main server, and those of its nodes
	main, node := map[string]bool{"": true, "default": true, "0": true}, map[string]bool{}
	nodes := 0
	for _, c := range doc.Childs {
		if id := asString(c["unique_id"]); asInt(c["id"]) == 0 {
			main[id] = true
		} else {
			node[id] = true
			nodes++
		}
	}

	// the names the users' links used
	var hosts []string
	names, wildcards := 0, 0
	for _, d := range doc.Domains {
		h, on := strings.TrimSpace(asString(d["domain"])), asString(d["child_unique_id"])
		switch {
		case h == "":
		case !hiddifyOwn(d), node[on] && !main[on]:
			names++
		case strings.HasPrefix(h, "*."):
			wildcards++ // which names under it the links had is not in the backup
		case net.ParseIP(h) == nil && !hostName(h):
			names++
		default:
			hosts = append(hosts, h)
		}
	}
	conf, settings := hiddifyConfig(doc.Hconfigs, main)
	var paths []string
	for _, k := range []string{"proxy_path_client", "proxy_path"} {
		if p := strings.Trim(conf[k], "/ "); p != "" && !contains(paths, p) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		b.warn("noPath")
	}
	for _, p := range paths {
		b.Routes = append(b.Routes, Route{Scheme: "https", Hosts: hosts, Port: 443, Path: "/" + p + "/"})
	}

	b.leave("noId", noID)
	b.leave("admins", len(doc.Admins))
	b.leave("telegram", telegram)
	b.leave("keys", keys)
	b.leave("names", names)
	b.leave("wildcards", wildcards)
	b.leave("protocols", len(doc.Proxies)+len(doc.Templates)+len(doc.Customs))
	b.leave("outbounds", len(doc.Outbounds))
	b.leave("servers", len(doc.Servers)+nodes)
	b.leave("certificates", len(doc.Certs))
	b.leave("tags", len(doc.Tags))
	b.leave("settings", settings)
	return b, nil
}

// hiddifyUser is one user of a backup made at made (Unix milliseconds), with
// Hiddify's rules for what is left to them.
func hiddifyUser(m map[string]any, id string, made int64) User {
	u := User{Name: asString(m["name"]), Key: id, UUID: id, ResetPeriod: "none", Note: asString(m["comment"]), KeyMark: markOf(Hiddify, id)}
	u.Marks = []string{u.KeyMark}
	if u.Name == "" {
		u.Name = "user-" + id[:8]
	}
	u.Enabled = asBool(m["enable"], true)
	mode := strings.TrimPrefix(strings.ToLower(asString(m["mode"])), "usermode.")
	if mode == "disable" { // up to v7: "no reset" and turned off
		u.Enabled = false
	} else if p, ok := resetOf(mode); ok {
		u.ResetPeriod = p
	}
	u.LastResetAt = hiddifyPeriod(u.ResetPeriod, asMillis(m["start_date"]), asMillis(m["last_reset_time"]), made) / 1000

	if m["usage_limit_GB"] != nil || m["usage_limit"] != nil {
		u.DataLimit = gigabytes(m["usage_limit_GB"], m["usage_limit"])
		switch {
		case u.DataLimit <= 0:
			u.DataLimit = 1 // nothing may be used; 0 is "no limit" here
		case u.DataLimit >= hiddifyMost:
			u.DataLimit = 0
		}
	}
	u.Used = gigabytes(m["current_usage_GB"], m["current_usage"])

	// Hiddify's own limit is 10,000 days; a date must stay one a page can show
	days := int(max(-1, min(asInt(m["package_days"]), 36500)))
	if start := asMillis(m["start_date"]); start > 0 && m["package_days"] != nil {
		// Hiddify counts whole days and lets the user in on the last one too
		// (remaining_days 0), so it ends where the day after begins
		day := time.UnixMilli(start).UTC().Truncate(24 * time.Hour)
		u.ExpireAt = day.AddDate(0, 0, days+1).Unix()
	} else if days > 0 {
		u.DurationDays = days // not started yet: the clock starts at the first connection
	} else if m["package_days"] != nil {
		u.DurationDays = 1 // 0 days: the day of the first connection
	}
	return u
}

// hiddifyPeriod is when the reset period a backup's usage belongs to began, in
// Unix milliseconds (0 = none has). Hiddify counts its periods from the first
// connection (start), and from the next one after a renewal. The day it keeps
// for the last reset can be weeks older: until the first reset it is the day
// the panel was started on.
func hiddifyPeriod(period string, start, reset, made int64) int64 {
	days := map[string]int64{"daily": 1, "weekly": 7, "monthly": 30}[period]
	if days == 0 || start == 0 {
		return 0
	}
	length := days * (24 * time.Hour).Milliseconds()
	return max(start+max(0, made-start)/length*length, reset)
}

// hiddifyOwn reports whether a domain is the server's own, so links can be
// on it: not the name of another site it hides behind, nor one for DNS alone.
func hiddifyOwn(d map[string]any) bool {
	word := func(v any) string {
		s := strings.ToLower(asString(v))
		return s[strings.LastIndexByte(s, '.')+1:] // "FakeMode.valid"
	}
	if f := word(d["fake_mode"]); f != "" { // newer backups say it here
		return f == "valid"
	}
	switch word(d["mode"]) {
	case "fake", "reality", "special_reality_tcp", "special_reality_xtls", "special_reality_grpc":
		return false
	}
	return true
}

var hostLabel = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?$`)

// hostName reports whether h can be the name in a link.
func hostName(h string) bool {
	labels := strings.Split(strings.TrimSuffix(h, "."), ".")
	for _, l := range labels {
		if len(l) > 63 || !hostLabel.MatchString(l) {
			return false
		}
	}
	return len(labels) > 1 && len(h) <= 253
}

// hiddifyMost is the most data Hiddify lets a user have (1,000,000 GB): its
// owners' way to say "no limit".
const hiddifyMost = 1_000_000 * gib

// gigabytes reads Hiddify's GiB figure, or the byte count older exports have.
func gigabytes(gb, bytes any) int64 {
	if gb != nil {
		f := asFloat(gb)
		if f <= 0 || math.IsNaN(f) {
			return 0
		}
		if f > 1<<30 { // over a billion GiB would not fit
			f = 1 << 30
		}
		return int64(math.Round(f * gib))
	}
	return asInt(bytes)
}

// hiddifyConfig reads the settings: a list of {key, value, child_unique_id}
// (the main server's first, main holding the ids that name it) or, in older
// backups, one object. It also says how many there are.
func hiddifyConfig(raw json.RawMessage, main map[string]bool) (map[string]string, int) {
	out := map[string]string{}
	var list []map[string]any
	if json.Unmarshal(raw, &list) == nil {
		for _, pass := range []bool{true, false} {
			for _, c := range list {
				k := asString(c["key"])
				if k == "" {
					continue
				}
				if _, done := out[k]; done {
					continue
				}
				if pass && !main[asString(c["child_unique_id"])] {
					continue
				}
				out[k] = asString(c["value"])
			}
		}
		return out, len(list)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for k, v := range obj {
			out[k] = asString(v)
		}
	}
	return out, len(out)
}
