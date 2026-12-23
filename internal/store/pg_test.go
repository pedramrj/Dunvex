package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const bigChat = int64(7123456789) // a Telegram id past 2^31

// trickyNote has what escaping must get right: quotes, a backslash before a
// quote, LIKE's wildcards, a question mark (a placeholder elsewhere), Persian
// and an emoji.
const trickyNote = "یادداشت 📷 100% _x_ \\ back 'one' \\' \"two\" ;-- why?"

// fill puts a little of everything into a store, stamped with the time it
// returns.
func fill(t *testing.T, st *Store) time.Time {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetSetting("panel_port", "2096"))
	must(st.SetSetting("big", strings.Repeat("x", 100<<10)))
	must(st.UpsertAdmin("boss", "hash1"))
	res := &Admin{Username: "seller", PasswordHash: "h", Role: RoleReseller, MaxUsers: 10, Enabled: true}
	must(st.CreateAdmin(res))
	if _, err := st.WalletMove(res.ID, 500, 0, "top-up"); err != nil {
		t.Fatal(err)
	}
	in := &Inbound{Preset: "vless-reality", Remark: "main", Port: 443, Enabled: true, Params: map[string]any{"sni": "example.com", "blob": strings.Repeat("k", 70<<10)}}
	must(st.CreateInbound(in))
	u := &User{Name: "علی", UUID: "u-1", Password: "p", SubToken: "tok-ali", Enabled: true, TGChat: bigChat, OwnerID: res.ID,
		Note: trickyNote, Tags: []string{"vip", "خانواده"}, InboundIDs: []int64{in.ID}, DataLimit: 50 << 30}
	must(st.CreateUser(u))
	v := &User{Name: "Ali", UUID: "u-2", Password: "p", SubToken: "tok-Ali", Enabled: true}
	must(st.CreateUser(v))
	now := time.Now()
	must(st.AddTraffic(now, map[int64]Traffic{u.ID: {Up: 100, Down: 200}, v.ID: {Up: 1, Down: 2}}, map[int64]Traffic{in.ID: {Up: 101, Down: 202}}))
	must(st.AddTraffic(now, map[int64]Traffic{u.ID: {Up: 10, Down: 20}}, nil))
	n := &Node{Name: "de-1", Address: "1.2.3.4", AgentPort: 62050, Fingerprint: "ff", Enabled: true,
		Names: []NodeName{{Name: "a.example.com", Role: "direct", Configs: true}}, NamesOnly: true}
	must(st.CreateNode(n))
	must(st.AddISPUsage([]ISPRow{{Day: 20000, ASN: 44244, CC: "IR", Inbound: in.ID, Who: "علی", Bytes: 5}, {Day: 20000, ASN: 44244, CC: "IR", Inbound: in.ID, Who: "علی", Bytes: 7}}))
	must(st.SetISPOrg(44244, "Irancell", "IR"))
	if !st.ClaimTrial(bigChat+1, now.Unix()) {
		t.Fatal("claim")
	}
	must(st.SetTrialUser(bigChat+1, v.ID, v.Name, now.Unix()+86400))
	p := &Plan{Name: "ماهانه", Price: 150000, DataLimit: 30 << 30, Days: 30, Enabled: true, StartOnFirst: true}
	must(st.SavePlan(p))
	o := &Order{Code: "AB12", Token: "tok-order", Kind: OrderNew, PlanID: p.ID, PlanName: p.Name, Amount: p.Price, Method: PayCard, Status: OrderPending, TGChat: bigChat}
	must(st.CreateOrder(o))
	must(st.CreatePasskey(&Passkey{AdminID: 1, CredID: strings.Repeat("c", 1400), Data: "{}", Name: "phone", CreatedAt: now.Unix()}))
	must(st.CreateSession(&Session{ID: "sess-1", AdminID: 1, IP: "1.1.1.1", CreatedAt: now.Unix(), LastSeen: now.Unix(), ExpiresAt: now.Unix() + 3600}))
	must(st.CreateAPIKey(&APIKey{AdminID: 1, Name: "script", Prefix: "dvx_ab", Hash: "h-1", CreatedAt: now.Unix()}))
	if _, _, err := st.SupportIncoming(SupportIn{Chat: bigChat, UserID: u.ID, Name: "Ali", Text: "سلام", TGMsg: 5, At: now.Unix()}); err != nil {
		t.Fatal(err)
	}
	st.Log("test", "hello %s", "world")
	return now
}

func TestStoreQueries(t *testing.T) {
	st := openTest(t)
	// the time fill wrote with: a clock read after it can be a second later
	now := fill(t, st)

	st.SetSetting("panel_port", "443")
	if st.GetSetting("panel_port", "") != "443" || len(st.GetSetting("big", "")) != 100<<10 || len(st.AllSettings()) != 2 {
		t.Fatal("settings")
	}

	// ids come back from INSERTs (RETURNING id, added by the driver wrapper)
	st.UpsertAdmin("boss", "hash2")
	if a, _ := st.AdminByName("boss"); a == nil || a.ID != 1 || a.PasswordHash != "hash2" || countAdmins(st) != 2 {
		t.Fatalf("upsert admin: %+v", a)
	}
	if err := st.CreateAdmin(&Admin{Username: "seller", PasswordHash: "x", Role: RoleAdmin}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate admin: %v", err)
	}
	seller, _ := st.AdminByName("seller")
	if seller.ID != 2 {
		t.Fatalf("seller id %d", seller.ID)
	}
	if _, err := st.WalletMove(seller.ID, -600, 0, "too much"); !errors.Is(err, ErrLowBalance) {
		t.Fatalf("low balance: %v", err)
	}
	if b, _ := st.WalletMove(seller.ID, -200, 0, "spent"); b != 300 || st.Balance(seller.ID) != 300 {
		t.Fatal("wallet")
	}
	if txs, _ := st.WalletTxs(seller.ID, 0, 10); len(txs) != 2 || txs[0].Amount != -200 {
		t.Fatalf("wallet lines: %+v", txs)
	}

	ali, err := st.UserByName("علی")
	if err != nil || ali.TGChat != bigChat || ali.Note != trickyNote || !reflect.DeepEqual(ali.Tags, []string{"vip", "خانواده"}) {
		t.Fatalf("user: %+v %v", ali, err)
	}
	if _, err := st.UserByName("ali"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("names are case-sensitive: %v", err)
	}
	if err := st.CreateUser(&User{Name: "Ali", UUID: "x", SubToken: "other"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate user: %v", err)
	}
	if u, _ := st.UserByTG(bigChat); u == nil || u.ID != ali.ID {
		t.Fatal("by telegram")
	}
	if _, err := st.UserByToken("TOK-ALI"); !errors.Is(err, ErrNotFound) {
		t.Fatal("tokens are case-sensitive")
	}
	if ali.UsedUp != 110 || ali.UsedDown != 220 || ali.LifetimeUsed != 330 || ali.LastOnlineAt != now.Unix() {
		t.Fatalf("traffic: %+v", ali)
	}
	ali.Note, ali.ResetUsage = "new", true
	if err := st.UpdateUser(ali); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.UserByID(ali.ID); u.Used() != 0 || u.Note != "new" || u.LifetimeUsed != 330 {
		t.Fatalf("reset: %+v", u)
	}
	if st.NextWGIndex() != 2 {
		t.Fatal("wg index")
	}

	series, _ := st.UsageSeries(ali.ID, now.Unix()-3600)
	if len(series) != 1 || series[0].Up != 110 || series[0].Down != 220 {
		t.Fatalf("series: %+v", series)
	}
	if top, _ := st.TopUsers(now.Unix()-3600, 5); len(top) != 2 || top[0].Name != "علی" || top[0].Bytes != 330 {
		t.Fatalf("top: %+v", top)
	}
	if up, down := st.TotalSince(now.Unix() - 3600); up != 111 || down != 222 {
		t.Fatalf("total %d %d", up, down)
	}
	if top, _ := st.OwnerTop(seller.ID, now.Unix()-3600, 5); len(top) != 1 || top[0].Bytes != 330 {
		t.Fatalf("owner top: %+v", top)
	}
	if up, _ := st.OwnerTotal(seller.ID, now.Unix()-3600); up != 110 {
		t.Fatal("owner total")
	}
	if pts, _ := st.OwnerUsage(seller.ID, now.Unix()-3600); len(pts) != 1 {
		t.Fatal("owner usage")
	}

	ins, _ := st.Inbounds()
	if len(ins) != 1 || len(ins[0].Str("blob")) != 70<<10 || ins[0].Up != 101 {
		t.Fatalf("inbound: %+v", ins)
	}

	n, _ := st.Nodes()
	if len(n) != 1 || !n[0].NamesOnly || len(n[0].Names) != 1 || n[0].Names[0].Name != "a.example.com" {
		t.Fatalf("node names: %+v", n)
	}
	if ok, err := st.AddNodeTraffic(n[0].ID, 1, now, map[int64]Traffic{ali.ID: {Up: 5}}, nil); !ok || err != nil {
		t.Fatalf("batch 1: %v %v", ok, err)
	}
	if ok, _ := st.AddNodeTraffic(n[0].ID, 1, now, map[int64]Traffic{ali.ID: {Up: 5}}, nil); ok {
		t.Fatal("batch 1 applied twice")
	}
	if err := st.CreateNode(&Node{Name: "de-1", Address: "x", Fingerprint: "y"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate node: %v", err)
	}

	days, _ := st.ISPDays(44244, "", 0)
	if len(days) != 1 || days[0].Bytes != 12 || days[0].Who != 1 {
		t.Fatalf("isp days: %+v", days)
	}
	st.AddISPUsage([]ISPRow{{Day: 20000, ASN: 44244, CC: "IR", Inbound: 1, Who: "علی", Bytes: 3}})
	if days, _ := st.ISPDays(0, "IR", 0); len(days) != 1 || days[0].Bytes != 15 {
		t.Fatalf("isp add up: %+v", days)
	}
	st.SetISPOrg(44244, "MTN Irancell", "IR")
	if orgs, _ := st.ISPOrgs(); orgs[44244][0] != "MTN Irancell" {
		t.Fatalf("orgs: %+v", orgs)
	}
	if who, _ := st.ISPWho(0); who[44244] != 1 {
		t.Fatal("isp who")
	}

	if st.ClaimTrial(bigChat+1, now.Unix()) || !st.HasTrial(bigChat+1) || st.TrialsSince(0) != 1 {
		t.Fatal("trial claimed twice")
	}
	if tr, _ := st.Trials(10); len(tr) != 1 || tr[0].Bought {
		t.Fatalf("trials: %+v", tr)
	}
	if total, day, bought := st.TrialStats(now.Unix() - 60); total != 1 || day != 1 || bought != 0 {
		t.Fatalf("trial stats %d %d %d", total, day, bought)
	}
	if len(st.TrialUsers()) != 1 {
		t.Fatal("trial users")
	}

	o, _ := st.OrderByCode(" ab12 ")
	if o == nil || o.ID != 1 || o.TGChat != bigChat {
		t.Fatalf("order: %+v", o)
	}
	if ok, _ := st.SetOrderStatus(o.ID, OrderReview, OrderPending); !ok {
		t.Fatal("pending → review")
	}
	if ok, _ := st.SetOrderStatus(o.ID, OrderReview, OrderPending, OrderReview); !ok {
		t.Fatal("review → review counts as done")
	}
	if ok, _ := st.SetOrderStatus(o.ID, OrderPaid, OrderPending); ok {
		t.Fatal("a move from the wrong status")
	}
	if list, _ := st.Orders(OrderFilter{Status: "open"}); len(list) != 1 {
		t.Fatal("open orders")
	}
	if _, _, open := st.OrderStats(0, "IRT"); open != 1 {
		t.Fatal("order stats")
	}

	if pk, err := st.PasskeyByCredID(strings.Repeat("c", 1400)); err != nil || pk.Name != "phone" {
		t.Fatalf("passkey: %v", err)
	}
	if ss, _ := st.Sessions(0, now.Unix()); len(ss) != 1 || ss[0].Admin != "boss" {
		t.Fatalf("sessions: %+v", ss)
	}
	if n, _ := st.DeleteSessions(1, "sess-1"); n != 0 {
		t.Fatal("kept session")
	}
	if k, err := st.APIKeyByHash("h-1"); err != nil || k.Name != "script" {
		t.Fatalf("key: %v", err)
	}
	if err := st.DeleteAPIKey(999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("delete a missing key: %v", err)
	}

	if th, _ := st.SupportThreads(SupportFilter{Q: fmt.Sprint(bigChat)}); len(th) != 1 {
		t.Fatal("support search by chat id")
	}
	if th, _ := st.SupportThreads(SupportFilter{Q: "_"}); len(th) != 0 {
		t.Fatal("support search: _ must match only itself")
	}
	if th, _ := st.SupportThreads(SupportFilter{Q: "@ALI"}); len(th) != 1 {
		t.Fatal("support search ignores case")
	}
	if c := st.SupportCount(0); c.Open != 1 || c.Waiting != 1 || c.Unread != 1 {
		t.Fatalf("support counts: %+v", c)
	}
	if ev := st.Events(5); len(ev) == 0 || ev[0].Message != "hello world" {
		t.Fatalf("events: %+v", ev)
	}

	st.PruneUsage(now.Unix() + 7200)
	if pts, _ := st.UsageSeries(0, 0); len(pts) != 0 {
		t.Fatal("prune usage")
	}
	if err := st.PruneISP(30000); err != nil {
		t.Fatal(err)
	}
}

func TestNodeSideSync(t *testing.T) {
	st := openTest(t)
	if err := st.ReplaceInbounds([]*Inbound{{ID: 7, Preset: "vless", Port: 443, Enabled: true}, {ID: 9, Preset: "trojan", Port: 8443}}); err != nil {
		t.Fatal(err)
	}
	st.AddTraffic(time.Now(), nil, map[int64]Traffic{7: {Up: 3}})
	if err := st.ReplaceInbounds([]*Inbound{{ID: 7, Preset: "vless", Remark: "renamed", Port: 2053, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	ins, _ := st.Inbounds()
	if len(ins) != 1 || ins[0].ID != 7 || ins[0].Port != 2053 || ins[0].Remark != "renamed" || ins[0].Up != 3 {
		t.Fatalf("inbounds: %+v", ins)
	}
	in := &Inbound{Preset: "x", Port: 1}
	if err := st.CreateInbound(in); err != nil || in.ID <= 7 { // the sequence moved past the panel's ids
		t.Fatalf("id %d %v", in.ID, err)
	}
	users := []*User{{Name: "a", UUID: "1", Tags: []string{"~notice"}}, {Name: "b", UUID: "2"}}
	if err := st.SyncUsers(users); err != nil {
		t.Fatal(err)
	}
	users[1].UUID = "2b"
	if err := st.SyncUsers(users[1:]); err != nil {
		t.Fatal(err)
	}
	all, _ := st.Users()
	if len(all) != 1 || all[0].Name != "b" || all[0].UUID != "2b" || all[0].SubToken != "node-b" {
		t.Fatalf("users: %+v", all)
	}
}

// dump is every row of every table as text, sorted: two stores with the same
// dump hold the same data.
func dump(t *testing.T, s *Store) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, table := range Tables() {
		cols, err := s.columns(table)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range cols {
			names = append(names, `"`+c.name+`"::text`)
		}
		rows, err := s.DB.Query(`SELECT ` + strings.Join(names, ",") + ` FROM ` + table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			var parts []string
			for i, v := range vals {
				parts = append(parts, cols[i].name+"="+fmt.Sprint(v.Valid)+":"+v.String)
			}
			out[table] = append(out[table], strings.Join(parts, "|"))
		}
		rows.Close()
		sort.Strings(out[table])
	}
	return out
}

func sameData(t *testing.T, what string, a, b map[string][]string) {
	t.Helper()
	for _, table := range Tables() {
		if !reflect.DeepEqual(a[table], b[table]) {
			t.Fatalf("%s: table %s differs:\n%d rows: %.400q\n%d rows: %.400q", what, table, len(a[table]), a[table], len(b[table]), b[table])
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	st := openTest(t)
	if err := st.CheckTools(); err != nil {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", err)
	}
	fill(t, st)
	want := dump(t, st)
	file := filepath.Join(t.TempDir(), "backup.dump")
	if err := st.Backup(file); err != nil {
		t.Fatal(err)
	}
	if err := st.Backup(file); err == nil {
		t.Fatal("a backup over an existing file")
	}
	if fi, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("every key is in it, and its mode is %v (%v)", fi.Mode(), err)
	}
	other := openTest(t)
	other.SetSetting("only-here", "1")
	other.CreateUser(&User{Name: "only-here", UUID: "x", SubToken: "x"})
	counts, err := other.RestoreFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != len(Tables()) {
		t.Fatalf("counts: %+v", counts)
	}
	sameData(t, "restore", want, dump(t, other))
	u := &User{Name: "new", UUID: "n", SubToken: "tok-new"}
	if err := other.CreateUser(u); err != nil || u.ID != 3 {
		t.Fatalf("after restore: id %d %v", u.ID, err)
	}
}
