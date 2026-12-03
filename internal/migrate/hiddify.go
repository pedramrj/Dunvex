package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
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
	var doc struct {
		Users    []map[string]any `json:"users"`
		Domains  []map[string]any `json:"domains"`
		Hconfigs json.RawMessage  `json:"hconfigs"`
	}
	if err := json.NewDecoder(f).Decode(&doc); err != nil {
		return nil, fmt.Errorf("the JSON file cannot be read: %w", err)
	}
	if doc.Users == nil || len(doc.Hconfigs) == 0 {
		return nil, errors.New("the JSON file is not a Hiddify Manager backup (it has no users and settings)")
	}
	conf := hiddifyConfig(doc.Hconfigs)
	b := &Backup{Panel: Hiddify}
	for _, m := range doc.Users {
		if asBool(m["deleted"], false) {
			b.Skipped++
			continue
		}
		id := strings.ToLower(asString(m["uuid"]))
		if !isUUID(id) {
			b.Skipped++
			continue
		}
		u := User{Name: asString(m["name"]), Key: id, UUID: id, ResetPeriod: "none", Note: asString(m["comment"])}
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
		u.DataLimit = gigabytes(m["usage_limit_GB"], m["usage_limit"])
		u.Used = gigabytes(m["current_usage_GB"], m["current_usage"])
		days := int(asInt(m["package_days"]))
		if start := asMillis(m["start_date"]); start > 0 && days > 0 {
			day := time.UnixMilli(start).UTC().Truncate(24 * time.Hour)
			u.ExpireAt = day.AddDate(0, 0, days).Unix()
		} else if days > 0 {
			u.DurationDays = days // not started yet: the clock starts at the first connection
		}
		b.Users = append(b.Users, u)
	}

	// the names the users' links used
	var hosts []string
	for _, d := range doc.Domains {
		switch strings.ToLower(strings.TrimPrefix(strings.ToLower(asString(d["mode"])), "domaintype.")) {
		case "fake", "reality", "special_reality_tcp", "special_reality_xtls", "special_reality_grpc":
			continue // names of other sites, or for configs alone
		}
		if h := asString(d["domain"]); h != "" && !strings.Contains(h, "*") {
			hosts = append(hosts, h)
		}
	}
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
	return b, nil
}

// gigabytes reads Hiddify's GiB figure, or the byte count older exports have.
func gigabytes(gb, bytes any) int64 {
	if gb != nil {
		f := asFloat(gb)
		if f <= 0 || math.IsNaN(f) {
			return 0
		}
		if f > 1<<30 { // over a billion GiB: unlimited in practice
			return 0
		}
		return int64(math.Round(f * gib))
	}
	return asInt(bytes)
}

// hiddifyConfig reads the settings: a list of {key, value, child_unique_id}
// (the main panel's first) or, in older backups, one object.
func hiddifyConfig(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	var list []map[string]any
	if json.Unmarshal(raw, &list) == nil {
		main := map[string]bool{"": true, "default": true, "0": true}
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
		return out
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for k, v := range obj {
			out[k] = asString(v)
		}
	}
	return out
}
