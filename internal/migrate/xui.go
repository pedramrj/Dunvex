package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// 3X-UI (and the x-ui it grew from) keeps each user as a "client" of an
// inbound: in the inbound's settings JSON, and in newer versions in a table
// of its own. A person on several inbounds is one client per inbound sharing
// one subscription id; their link is <subPath><subId> on the subscription
// port (2096), so the clients that share an id become one Dunvex user.

type xuiClient struct {
	email, subID, uuid, comment, reset string
	limitIP                            int
	total, expiry, created             int64
	enable                             bool
	inbound                            string   // the inbound's remark, for clients without an email
	secrets                            []string // what they connect with: a UUID, a password, a key
}

func readXUI(tabs map[string]*table) (*Backup, error) {
	b := &Backup{Panel: XUI}
	set := map[string]string{}
	if t := tabs["settings"]; t != nil {
		for _, row := range t.rows {
			set[t.str(row, "key")] = t.str(row, "value")
		}
	}

	// what each client used, by email
	type traffic struct {
		up, down, total, expiry int64
	}
	used := map[string]traffic{}
	if t := tabs["client_traffics"]; t != nil {
		for _, row := range t.rows {
			e := strings.ToLower(t.str(row, "email"))
			if e == "" {
				continue
			}
			x := used[e]
			x.up += t.num(row, "up")
			x.down += t.num(row, "down")
			if v := t.num(row, "total"); v > x.total {
				x.total = v
			}
			if v := t.num(row, "expiry_time"); v != 0 {
				x.expiry = v
			}
			used[e] = x
		}
	}

	var clients []xuiClient
	if t := tabs["clients"]; t != nil && t.has("email") && len(t.rows) > 0 {
		// newer versions: one row per client, attached to inbounds elsewhere
		for _, row := range t.rows {
			clients = append(clients, xuiClient{
				email: t.str(row, "email"), subID: t.str(row, "sub_id"), uuid: t.str(row, "uuid"),
				comment: t.str(row, "comment"), reset: t.str(row, "traffic_reset"),
				limitIP: int(t.num(row, "limit_ip")), total: t.num(row, "total_gb"), expiry: t.num(row, "expiry_time"),
				created: asMillis(t.get(row, "created_at")), enable: t.bool(row, "enable", true),
				secrets: []string{t.str(row, "uuid"), t.str(row, "password"), t.str(row, "auth"), t.str(row, "secret"), t.str(row, "wg_private_key")},
			})
		}
	} else if t := tabs["inbounds"]; t != nil {
		for _, row := range t.rows {
			var s struct {
				Clients []map[string]any `json:"clients"`
			}
			if json.Unmarshal([]byte(t.str(row, "settings")), &s) != nil {
				continue
			}
			remark := t.str(row, "remark")
			for _, c := range s.Clients {
				x := xuiClient{
					email: asString(c["email"]), subID: asString(c["subId"]), comment: asString(c["comment"]),
					reset: asString(c["trafficReset"]), limitIP: int(asInt(c["limitIp"])), total: asInt(c["totalGB"]),
					expiry: asInt(c["expiryTime"]), created: asMillis(c["created_at"]), enable: asBool(c["enable"], true), inbound: remark,
					secrets: []string{asString(c["id"]), asString(c["password"]), asString(c["auth"]), asString(c["secret"]), asString(c["privateKey"])},
				}
				if id := asString(c["id"]); isUUID(id) {
					x.uuid = id
				}
				clients = append(clients, x)
			}
		}
	}

	// one user per subscription id; a client without one is a user alone
	type group struct {
		key     string
		clients []xuiClient
	}
	var order []string
	groups := map[string]*group{}
	owner := map[string]*group{} // of a secret, nil: two of them have it
	for i, c := range clients {
		k := "sub:" + c.subID
		if c.subID == "" {
			k = "email:" + strings.ToLower(c.email)
			if c.email == "" {
				k = "n:" + strconv.Itoa(i)
			}
		}
		g := groups[k]
		if g == nil {
			g = &group{key: c.subID}
			groups[k] = g
			order = append(order, k)
		}
		g.clients = append(g.clients, c)
		for _, s := range c.secrets {
			if o, ok := owner[s]; ok && o != g {
				owner[s] = nil
			} else {
				owner[s] = g
			}
		}
	}

	for n, k := range order {
		g := groups[k]
		u := User{Key: g.key, ResetPeriod: "none"}
		mark := func(email, secret string) {
			if m := xuiMark(set["secret"], email, secret); m != "" && !contains(u.Marks, m) {
				u.Marks = append(u.Marks, m)
			}
		}
		if len(g.key) >= 16 { // 3X-UI's own: nobody else has it, and it is there with the subscriptions off, too
			mark("", g.key)
			u.KeyMark = xuiMark(set["secret"], "", g.key)
		}
		var names, notes []string
		never, anyEnabled, unlimited := false, false, false
		var limit, expiry, delay, created int64
		for _, c := range g.clients {
			t := used[strings.ToLower(c.email)]
			u.Used += t.up + t.down
			total, exp := c.total, c.expiry
			if total == 0 && t.total > 0 {
				total = t.total
			}
			if exp == 0 && t.expiry != 0 {
				exp = t.expiry
			}
			if total <= 0 {
				unlimited = true
			} else {
				limit += total
			}
			switch {
			case exp == 0:
				never = true
			case exp > 0 && exp > expiry:
				expiry = exp
			case exp < 0 && -exp > delay:
				delay = -exp
			}
			if c.enable {
				anyEnabled = true
			}
			if c.limitIP > u.IPLimit {
				u.IPLimit = c.limitIP
			}
			if c.email != "" {
				names = append(names, c.email)
			}
			if c.comment != "" && !contains(notes, c.comment) {
				notes = append(notes, c.comment)
			}
			for _, s := range c.secrets {
				if c.email != "" || owner[s] == g {
					mark(c.email, s)
				}
			}
			if u.UUID == "" && isUUID(c.uuid) {
				u.UUID = strings.ToLower(c.uuid)
			}
			if p, ok := resetOf(c.reset); ok && p != "none" {
				u.ResetPeriod = p
			} else if !ok {
				b.warn("hourlyReset")
			}
			if c.created > 0 && (created == 0 || c.created < created) {
				created = c.created
			}
		}
		u.Enabled = anyEnabled
		if !unlimited {
			u.DataLimit = limit
		}
		switch {
		case never:
		case expiry > 0:
			u.ExpireAt = expiry / 1000
		case delay > 0:
			u.DurationDays = ceilDays(delay / 1000) // starts at the first connection
		}
		u.CreatedAt = created / 1000
		sort.Strings(names)
		switch {
		case len(names) > 0:
			u.Name = names[0]
		case g.clients[0].inbound != "":
			u.Name = g.clients[0].inbound + "-" + strconv.Itoa(n+1)
		default:
			u.Name = "user" + strconv.Itoa(n+1)
		}
		if len(names) > 1 {
			notes = append(notes, "3X-UI: "+strings.Join(names, ", "))
		}
		u.Note = strings.Join(notes, " · ")
		b.Users = append(b.Users, u)
	}

	// where the links were served
	get := func(k, def string) string {
		if v, ok := set[k]; ok {
			return v
		}
		return def
	}
	if get("subEnable", "true") != "true" {
		b.warn("subOff")
		return b, nil
	}
	port, _ := strconv.Atoi(get("subPort", "2096"))
	if port <= 0 || port > 65535 {
		port = 2096
	}
	scheme := "http"
	if get("subCertFile", "") != "" && get("subKeyFile", "") != "" {
		scheme = "https"
	}
	host := get("subDomain", "")
	if host == "" {
		host = get("webDomain", "")
	}
	add := func(uri, path, format string) {
		if rt, ok := routeFromURL(uri, format); ok {
			b.Routes = append(b.Routes, rt)
			return
		}
		rt := Route{Scheme: scheme, Port: port, Path: normPath(path), Format: format}
		if host != "" {
			rt.Hosts = []string{host}
		}
		b.Routes = append(b.Routes, rt)
	}
	add(get("subURI", ""), get("subPath", "/sub/"), FormatAuto)
	if get("subJsonEnable", "false") == "true" {
		add(get("subJsonURI", ""), get("subJsonPath", "/json/"), FormatXray)
	}
	if get("subClashEnable", "false") == "true" {
		add(get("subClashURI", ""), get("subClashPath", "/clash/"), FormatClash)
	}
	return b, nil
}

// xuiMark is a mark (see User.Marks) of the client email, "" if there is
// nothing to tell them by. 3X-UI's own passwords have 10 characters or more. A
// shorter one was typed in by hand and may be somebody else's in another panel,
// so it counts only within this one, which its own secret tells from others. So
// does a long one without an email; a short one says nothing then.
func xuiMark(panel, email, secret string) string {
	long := len(secret) >= 10
	if secret == "" || email == "" && !long {
		return ""
	}
	if email != "" && long {
		panel = ""
	}
	return markOf(XUI, panel, strings.ToLower(email), secret)
}

func markOf(what ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(what, "\x00")))
	return hex.EncodeToString(sum[:16])
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
