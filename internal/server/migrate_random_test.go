package server

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
)

// somebody is a client of a made-up 3X-UI panel, and the truth about them that
// the imports are measured against.
type somebody struct {
	email, remark string // who has no email is named by their inbound
	vless         bool   // else Trojan
	secret, key   string
	gb            int  // their data limit, which nobody else has
	gone          bool // deleted in the old panel

	home   int64                      // their user here (0 = none)
	joined bool                       // the owner said that this user is them
	known  map[string]bool            // what an import has seen of them since they have it
	said   map[string]map[string]bool // where he said so (the links' path) → what was seen of them there
}

// proofs are what somebody can be known by: their name with what they connect
// with, and a link id that 3X-UI made.
func (p *somebody) proofs() (secret, key string) {
	if len(p.key) >= 16 {
		key = "link " + p.key
	}
	return p.email + " " + p.secret, key
}

// address is where old links come in: whose user they open, those of them that
// opened nobody before the owner's answer, and whose they were when they were
// closed last. Of both it says which ones new keys of the user have ended.
type address struct {
	links, before      map[string]int64
	lent               map[string]bool
	ended, endedBefore map[string]bool
}

// whose is who has a link id there. One typed in by hand goes back to who had
// it before the links were closed.
func (a *address) whose(key string) int64 {
	if to := a.links[key]; to != 0 || len(key) >= 16 {
		return to
	}
	return a.before[key]
}

type madeUpPanel struct {
	name, path string
	off        bool // its subscriptions
	ids        int  // link ids typed by hand: 1, 2, 3 in every panel
	people     []*somebody
}

func (o *madeUpPanel) living() []*somebody {
	return slices.DeleteFunc(slices.Clone(o.people), func(p *somebody) bool { return p.gone })
}

func (o *madeUpPanel) hasEmail(name string) bool {
	return slices.ContainsFunc(o.people, func(p *somebody) bool { return strings.EqualFold(p.email, name) })
}

func (o *madeUpPanel) backup(t *testing.T) string {
	settings := `('secret','` + strings.Repeat(o.name, 32) + `'),('subPath','` + o.path + `')`
	if o.off {
		settings += subsOff
	}
	var in []xuiInbound
	for _, p := range o.living() {
		protocol, field := "trojan", "password"
		if p.vless {
			protocol, field = "vless", "id"
		}
		in = append(in, xuiInbound{p.remark, protocol, []map[string]any{{field: p.secret, "email": p.email, "subId": p.key, "totalGB": p.gb << 30, "enable": true}}})
	}
	return xuiPanel(t, settings, in...)
}

// Three old panels, two of them with one address, and an owner who brings
// their backups again and again while people come, go and get new secrets there
// and are deleted, renamed and given new keys here, and the old links are
// closed at times. After every import exactly who was missing is new, the page
// had said so, the owner was asked again only when he can answer otherwise, and
// no old link opens somebody else's account.
func TestManyImports(t *testing.T) {
	srv, st, owner := oneServer(t)(t)
	seen := map[string]int{}
	importsAtRandom(t, srv, st, owner, 341, 30, seen) // all of the below comes up in it
	for _, what := range []string{"somebody new", "somebody known again", "a question", "the question again", "an answer that holds", "an answer that stands",
		"an answer taken back", "an answer for one of them", "a link that is another's", "a link that goes back",
		"a link that ended", "a link that ended, given again"} {
		if seen[what] == 0 {
			t.Errorf("%s: never in %v, so nothing is known of it", what, seen)
		}
	}
}

// importsAtRandom is one such story, and counts in seen what came up in it.
func importsAtRandom(t *testing.T, srv *Server, st *store.Store, owner *client, seed uint64, rounds int, seen map[string]int) {
	rnd := rand.New(rand.NewPCG(seed, 45))
	one := func(of int) bool { return rnd.IntN(of) == 0 }
	names := []string{"ali", "mina", "reza", "sara", "omid", "علی", "مینا", "رضا", "سارا", "sara@shop"}
	panels := []*madeUpPanel{{name: "a", path: "/sub/"}, {name: "b", path: "/sub/"}, {name: "c", path: "/shop/"}}
	paths := []string{"/sub/", "/shop/"}
	at := map[string]*address{}
	for _, path := range paths {
		at[path] = &address{map[string]int64{}, map[string]int64{}, map[string]bool{}, map[string]bool{}, map[string]bool{}}
	}
	// holds says whether the owner's answer about p does: while their old link
	// opens the user where he gave it, or anywhere when 3X-UI made the link id
	holds := func(p *somebody) bool {
		secret, _ := p.proofs()
		return p.home != 0 && slices.ContainsFunc(paths, func(path string) bool {
			return at[path].links[p.key] == p.home && (len(p.key) >= 16 || p.said[path][secret])
		})
	}
	var story []string
	tell := func(format string, a ...any) { story = append(story, fmt.Sprintf(format, a...)) }
	fatal := func(format string, a ...any) {
		t.Helper()
		t.Fatalf("seed %d: %s\n%s", seed, fmt.Sprintf(format, a...), strings.Join(story, "\n"))
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			fatal("%v", err)
		}
	}
	here := func() []*store.User {
		all, err := st.Users()
		must(err)
		slices.SortFunc(all, func(a, b *store.User) int { return int(a.ID - b.ID) })
		return all
	}
	free := func(name string) bool { _, err := st.UserByName(name); return err != nil }
	drop := func(id int64) { // a user here is gone, with their old links
		for _, o := range panels {
			for _, p := range o.people {
				if p.home == id {
					p.home, p.joined, p.known, p.said = 0, false, nil, nil
				}
			}
		}
		for _, a := range at {
			for key, to := range a.links {
				if to == id {
					delete(a.lent, key)
					delete(a.ended, key)
				}
			}
			for key, to := range a.before {
				if to == id {
					delete(a.endedBefore, key)
				}
			}
			maps.DeleteFunc(a.links, func(_ string, to int64) bool { return to == id })
			maps.DeleteFunc(a.before, func(_ string, to int64) bool { return to == id })
		}
	}

	n := 0 // for secrets, link ids and limits
	newKey := func(o *madeUpPanel) string {
		switch {
		case one(6):
			return ""
		case one(4):
			o.ids++
			return strconv.Itoa(o.ids)
		}
		n++
		return fmt.Sprintf("k%015d", n)
	}
	newSecret := func(vless bool) string {
		if n++; vless {
			return uuidOf(n)
		}
		return passwordOf(n)
	}
	inOldPanel := func(o *madeUpPanel) {
		if all := o.living(); len(all) < 3 || len(all) < 8 && one(3) {
			p := &somebody{vless: one(2), remark: "in"}
			if one(5) {
				p.remark = []string{"room", "اتاق"}[rnd.IntN(2)]
			} else if p.email = names[rnd.IntN(len(names))]; o.hasEmail(p.email) {
				return
			}
			p.secret, p.key = newSecret(p.vless), newKey(o)
			n++
			p.gb = n
			o.people = append(o.people, p)
			tell("  %s: %d is new there: %q, link %q", o.name, p.gb, p.email, p.key)
			return
		}
		p := o.people[rnd.IntN(len(o.people))]
		secret, key := p.proofs()
		switch rnd.IntN(5) {
		case 0:
			if p.gone = !p.gone; len(o.living()) > 8 {
				p.gone = true
			}
			tell("  %d is gone there: %v", p.gb, p.gone)
		case 1, 2: // a new secret; who has no home here can change all at once
			if p.home == 0 || p.known[key] {
				p.secret = newSecret(p.vless)
				tell("  %d has a new secret there", p.gb)
			}
		case 3:
			if p.home == 0 || p.known[secret] {
				p.key = newKey(o)
				tell("  %d has the link %q there", p.gb, p.key)
			}
		case 4:
			if name := names[rnd.IntN(len(names))]; p.email != "" && !o.hasEmail(name) && (p.home == 0 || p.known[key]) {
				p.email = name
				tell("  %d is called %q there", p.gb, name)
			}
		}
	}
	inDunvex := func() {
		all, name := here(), names[rnd.IntN(5)]
		if len(all) == 0 || one(6) {
			if free(name) {
				must(st.CreateUser(srv.newUser(name)))
				tell("  %s is made by hand", name)
			}
			return
		}
		u := all[rnd.IntN(len(all))]
		switch rnd.IntN(4) {
		case 0:
			must(st.DeleteUser(u.ID))
			drop(u.ID)
			tell("  %s is deleted", u.Name)
		case 1:
			if free(name) {
				tell("  %s is called %s", u.Name, name)
				u.Name = name
				must(st.UpdateUser(u))
			}
		case 2:
			must(st.NewKeys(u))
			for _, a := range at {
				for key, to := range a.links {
					a.ended[key] = a.ended[key] || to == u.ID
				}
				for key, to := range a.before {
					a.endedBefore[key] = a.endedBefore[key] || to == u.ID
				}
			}
			tell("  %s has new keys", u.Name)
		case 3:
			path := paths[rnd.IntN(len(paths))]
			for _, src := range srv.oldSources() {
				if src.Routes[0].Path == path {
					code, _ := owner.do("DELETE", "/migrate/"+src.ID, nil)
					if code != 200 {
						fatal("closing the old links: %d", code)
					}
					tell("  the links under %s are closed", path)
				}
			}
			for key, to := range at[path].links {
				if !at[path].lent[key] {
					at[path].before[key], at[path].endedBefore[key] = to, at[path].ended[key]
				}
			}
			clear(at[path].links)
			clear(at[path].lent)
			clear(at[path].ended)
			for _, o := range panels {
				for _, p := range o.people {
					delete(p.said, path)
				}
			}
		}
	}

	o := panels[0]
	for round := range rounds {
		if round == 0 || !one(4) { // else the same file again
			o = panels[rnd.IntN(len(panels))]
			for range rnd.IntN(4) {
				inOldPanel(o)
			}
			for range rnd.IntN(3) {
				inDunvex()
			}
			for len(o.living()) == 0 {
				inOldPanel(o)
			}
			if one(5) {
				o.off = !o.off
			}
			if one(8) {
				o.path = paths[rnd.IntN(len(paths))]
			}
		}
		answer := []string{"link", "link", "rename", "skip"}[rnd.IntN(4)]
		tell("round %d: %s at %s (off: %v), %s", round, o.name, o.path, o.off, answer)
		before, people := here(), o.living()
		byName, byID := map[string]*store.User{}, map[int64]*store.User{}
		for _, u := range before {
			byName[u.Name], byID[u.ID] = u, u
		}
		_, prev := owner.upload(o.backup(t), "")

		// what the page said about everybody
		rows := prev["sample"].([]any)
		if len(rows) != len(people) {
			fatal("%d rows for %d people", len(rows), len(people))
		}
		said := make([]*store.User, len(people)) // who the page took them for
		claims := map[int64]int{}
		for i := range people {
			row := rows[i].(map[string]any)
			if row["here"] == true || row["clash"] == true {
				if said[i] = byName[row["as"].(string)]; said[i] == nil {
					fatal("%v is said to be %v, who is not here", row["name"], row["as"])
				}
				claims[said[i].ID]++
			}
		}
		// and about whom the owner may say so one by one: for some he does
		answers, answered, first := make([]string, len(people)), map[string]string{}, false
		for _, a := range prev["asked"].([]any) {
			a := a.(map[string]any)
			i := int(a["user"].(float64))
			if said[i] == nil || a["as"] != said[i].Name || a["name"] != rows[i].(map[string]any)["name"] || a["answer"] != "link" {
				fatal("about %d the page can ask %v", people[i].gb, a)
			}
			if a["before"] != (people[i].home == said[i].ID) {
				fatal("asked before about %d: %v", people[i].gb, a["before"])
			}
			first = first || a["before"] == false
			if answers[i] = answer; one(5) {
				answers[i] = []string{"link", "rename", "skip"}[rnd.IntN(3)]
				answered[strconv.Itoa(i)] = answers[i]
			}
		}
		if len(answered) > 0 {
			tell("  answers one by one: %v", answered)
		}
		created, linked, skipped, renamed, withLink, lost := 0, 0, 0, 0, 0, 0
		isNew, all := make([]bool, len(people)), "" // all: the one answer that everybody got
		for i, p := range people {
			row := rows[i].(map[string]any)
			name, as := row["name"].(string), row["as"].(string)
			tell("  %d %q is %s: here %v, asked %v, link %v", p.gb, name, as, row["here"], row["clash"], row["link"])
			switch {
			case row["here"] == true:
				if p.home != said[i].ID {
					fatal("%q is taken for %s without a question, and is not", name, as)
				}
				if p.joined && !holds(p) {
					if !first || answers[i] == "" {
						fatal("%q was joined to %s by the owner, and is not asked about again", name, as)
					}
					seen["an answer that stands"]++
					if answered[strconv.Itoa(i)] == "" { // the one for all is about the others
						answers[i] = "link"
					}
				} else if answers[i] != "" {
					fatal("the page can ask about %q, who is known", name)
				} else if p.joined {
					seen["an answer that holds"]++
				}
				seen["somebody known again"]++
			case row["clash"] == true:
				if p.home != 0 && !p.joined {
					fatal("%q is asked about, but came in before", name)
				}
				if holds(p) {
					fatal("%q is asked about, with an old link that opens %s", name, byID[p.home].Name)
				}
				if p.home == said[i].ID && first {
					fatal("%q is asked about again together with somebody new", name)
				}
				if p.home != said[i].ID && !(p.home == 0 || claims[p.home] > 0) {
					fatal("%q was joined to %s, but the question is about %s", name, byID[p.home].Name, as)
				}
				if p.home != said[i].ID && !strings.EqualFold(as, strings.ReplaceAll(name, " ", "_")) {
					fatal("%q is asked about for no reason: %s", name, as)
				}
				if claims[said[i].ID] > 1 {
					fatal("%s is offered to %q, and is another's of this backup", as, name)
				}
				if answers[i] == "" {
					fatal("%q is asked about, and the page cannot say so for them alone", name)
				}
				if seen["a question"]++; p.home != 0 {
					seen["the question again"]++
				}
			default:
				isNew[i] = true
				if p.home != 0 && !(p.joined && claims[p.home] > 0) {
					fatal("%q comes in as new, and has %s already", name, byID[p.home].Name)
				}
				if seen["somebody new"]++; as != name {
					renamed++
				}
			}
			switch {
			case isNew[i], answers[i] == "rename":
				created++
			case answers[i] == "skip":
				skipped++
			default:
				linked++
			}
			if answers[i] == "rename" && p.home == said[i].ID {
				seen["an answer taken back"]++
			}
			if answers[i] == "link" && all == "" {
				all = "link"
			} else if answers[i] != "" && answers[i] != "link" {
				all = "others"
			}
			to := at[o.path].whose(p.key)
			keeps := !o.off && p.key != "" && (to == 0 || said[i] != nil && to == said[i].ID)
			if row["link"] != keeps {
				fatal("%q: the page says of the old link %v, and it is %v", name, row["link"], keeps)
			}
			if keeps {
				withLink++
			} else if !o.off && p.key != "" {
				if seen["a link that is another's"]++; at[o.path].links[p.key] == 0 {
					seen["a link that goes back"]++
				}
				lost++
			}
		}
		if len(answered) > 0 && first {
			seen["an answer for one of them"]++
		}
		if got, want := figures(prev, "users", "here", "clashes", "renamed", "withLink", "left.taken"), fmt.Sprintf("users=%d here=%d clashes=%d renamed=%d withLink=%d left.taken=%d",
			len(people), count(rows, "here"), count(rows, "clash"), renamed, withLink, lost); got != want {
			fatal("the page says %s, its rows %s", got, want)
		}

		// what came of it
		code, res := owner.do("POST", "/migrate/import", map[string]any{"id": prev["id"], "onClash": answer, "answers": answered})
		if got, want := figures(res, "created", "linked", "skipped"), fmt.Sprintf("created=%d linked=%d skipped=%d", created, linked, skipped); code != 200 || got != want {
			fatal("the import: %d %s, want %s", code, got, want)
		}
		if got := figures(res, "renamed", "left.taken"); all != "others" && got != fmt.Sprintf("renamed=%d left.taken=%d", renamed, lost) {
			fatal("the import: %s, the page said renamed=%d left.taken=%d", got, renamed, lost)
		}
		came := map[int64]*store.User{} // by the data limit, which tells who it is
		after := here()
		for _, u := range after {
			if byID[u.ID] == nil {
				came[u.DataLimit>>30] = u
			}
		}
		if len(after) != len(before)+created || len(came) != created {
			fatal("%d users were here and %d came, now %d", len(before), created, len(after))
		}
		for i, p := range people {
			switch {
			case isNew[i], answers[i] == "rename":
				u := came[int64(p.gb)]
				if u == nil {
					fatal("%d did not come in", p.gb)
				}
				if as := rows[i].(map[string]any)["as"]; all != "others" && u.Name != as {
					fatal("%d is called %s, the page said %v", p.gb, u.Name, as)
				}
				p.home, p.joined, p.known, p.said = u.ID, false, map[string]bool{}, nil
			case answers[i] == "skip":
				continue
			case answers[i] == "link":
				if p.home != said[i].ID {
					p.known, p.said = map[string]bool{}, nil
				}
				p.home, p.joined = said[i].ID, true
			}
			secret, key := p.proofs()
			p.known[secret], p.known[key] = true, key != ""
			if o.off {
				continue
			}
			a := at[o.path]
			if p.joined {
				if p.said == nil {
					p.said = map[string]map[string]bool{}
				}
				if p.said[o.path] == nil {
					p.said[o.path] = map[string]bool{}
				}
				p.said[o.path][secret] = true
			}
			if to := a.whose(p.key); p.key != "" && (to == 0 || to == p.home) {
				if !p.joined {
					delete(a.lent, p.key)
				} else if a.links[p.key] == 0 {
					a.lent[p.key] = true
				}
				a.links[p.key] = p.home
				for _, b := range at { // wherever it was theirs when they got new keys
					if b.links[p.key] == p.home && b.ended[p.key] || b.before[p.key] == p.home && b.endedBefore[p.key] {
						if !a.ended[p.key] {
							seen["a link that ended, given again"]++
						}
						a.ended[p.key] = true
					}
				}
			}
		}
		for path, a := range at {
			got := map[string]int64{}
			for _, src := range srv.oldSources() {
				if src.Routes[0].Path == path {
					rows, err := st.SourceAliases(src.ID)
					must(err)
					got = rows
					for key := range rows {
						_, ended, err := st.UserByAlias(src.ID, key)
						must(err)
						if ended > 0 != a.ended[key] {
							fatal("new keys ended the link %q under %s: %v, want %v", key, path, ended > 0, a.ended[key])
						}
						if ended > 0 {
							seen["a link that ended"]++
						}
					}
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(a.links) {
				fatal("the old links under %s open %v, want %v", path, got, a.links)
			}
		}
		for _, o := range panels { // an id typed by hand may be in two panels, and is whose it was first
			for _, p := range o.people {
				for path, a := range at {
					if to := a.links[p.key]; len(p.key) >= 16 && to != 0 && to != p.home {
						fatal("the old link of %d under %s opens another's account", p.gb, path)
					}
				}
			}
		}
	}
}

// After Dunvex 1.45 there is less to go by: it kept everybody's UUID and link
// id, and closing the links there forgot the ids. Whoever still has either comes
// in once only and is never taken for, or offered, somebody else, and no link
// that 3X-UI made opens another's account, whatever changes in between.
func TestManyImportsAfterAnOldOne(t *testing.T) {
	empty, seen := oneServer(t), map[string]int{}
	for _, seed := range []uint64{5, 17, 45, 107, 147} { // all of the below comes up in them
		srv, st, owner := empty(t)
		importsAfterV145(t, srv, st, owner, seed, 4, seen)
	}
	for _, what := range []string{"somebody new", "somebody known again", "a question", "nothing left to know them by", "nothing proposed"} {
		if seen[what] == 0 {
			t.Errorf("%s: never in %v, so nothing is known of it", what, seen)
		}
	}
}

// importsAfterV145 is one such story: three old panels that came in with v1.45,
// and rounds in which one of them comes again.
func importsAfterV145(t *testing.T, srv *Server, st *store.Store, owner *client, seed uint64, rounds int, seen map[string]int) {
	rnd := rand.New(rand.NewPCG(seed, 145))
	one := func(of int) bool { return rnd.IntN(of) == 0 }
	var story []string
	tell := func(format string, a ...any) { story = append(story, fmt.Sprintf(format, a...)) }
	fatal := func(format string, a ...any) {
		t.Helper()
		t.Fatalf("seed %d: %s\n%s", seed, fmt.Sprintf(format, a...), strings.Join(story, "\n"))
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			fatal("%v", err)
		}
	}
	here := func() []*store.User {
		all, err := st.Users()
		must(err)
		slices.SortFunc(all, func(a, b *store.User) int { return int(a.ID - b.ID) })
		return all
	}
	names := []string{"ali", "mina", "reza", "sara", "علی", "مینا", "رضا", "sara@shop"}
	n := 0 // for secrets, link ids and limits
	newSecret := func(p *somebody) {
		if n++; p.vless {
			p.secret = uuidOf(n)
		} else {
			p.secret = passwordOf(n)
		}
	}
	join := func(o *madeUpPanel) {
		p := &somebody{vless: one(3), remark: "in", email: names[rnd.IntN(len(names))]}
		if o.hasEmail(p.email) {
			return
		}
		newSecret(p)
		p.gb = n
		switch {
		case one(8): // no link id
		case one(6): // one typed in by hand
			o.ids++
			p.key = strconv.Itoa(o.ids)
		default:
			p.key = fmt.Sprintf("%05dm1q8w7e5r4k", n)
		}
		o.people = append(o.people, p)
		tell("  %s: %d is new there: %q, link %q, UUID %v", o.name, p.gb, p.email, p.key, p.vless)
	}

	// what v1.45 made of them
	for _, name := range names[:rnd.IntN(3)] {
		must(st.CreateUser(srv.newUser(name)))
		tell("%s is made by hand", name)
	}
	panels := []*madeUpPanel{{name: "a", path: "/sub/"}, {name: "b", path: "/sub/"}, {name: "c", path: "/shop/"}}
	for _, i := range rnd.Perm(len(panels)) {
		o := panels[i]
		for range 4 + rnd.IntN(3) {
			join(o)
		}
		o.off = one(3)
		answer := []string{"link", "rename", "rename", "skip"}[rnd.IntN(4)]
		tell("v1.45: %s at %s (off: %v), %s", o.name, o.path, o.off, answer)
		for i, u := range bringWithV145(t, srv, o.backup(t), answer) {
			if p := o.people[i]; u != nil {
				_, key := p.proofs()
				p.home, p.known = u.ID, map[string]bool{key: key != ""}
				tell("  %d %q is %s (%d GB)", p.gb, p.email, u.Name, u.DataLimit>>30)
			}
		}
	}
	if one(5) {
		closeWithV145(t, srv)
		tell("v1.45: the links are closed")
		for _, o := range panels {
			for _, p := range o.people {
				if !o.off { // it did not list the links of who was off, and kept them
					p.known = map[string]bool{}
				}
			}
		}
	}

	for range rounds {
		o := panels[rnd.IntN(len(panels))]
		for range rnd.IntN(3) { // in the old panel
			switch p := o.people[rnd.IntN(len(o.people))]; rnd.IntN(6) {
			case 0:
				if p.gone = !p.gone; len(o.living()) == 0 {
					p.gone = false
				}
				tell("  %d is gone there: %v", p.gb, p.gone)
			case 1, 2:
				newSecret(p)
				tell("  %d has a new secret there", p.gb)
			case 3:
				join(o)
			case 4:
				o.path = []string{"/sub/", "/shop/", "/new/"}[rnd.IntN(3)]
			case 5:
				o.off = !o.off
			}
		}
		for range rnd.IntN(3) { // in Dunvex
			all := here()
			switch u := all[rnd.IntN(len(all))]; rnd.IntN(5) {
			case 0:
				u.Note = strings.TrimPrefix(u.Note+" · paid until March", " · ")
				must(st.UpdateUser(u))
				tell("  the note of %s: %s", u.Name, u.Note)
			case 1:
				must(st.NewKeys(u))
				tell("  %s has new keys", u.Name)
			case 2, 3:
				owner.closeLinks()
				tell("  the links are closed")
			case 4:
				if list := srv.oldSources(); len(list) > 0 {
					src := list[rnd.IntN(len(list))]
					owner.do("DELETE", "/migrate/"+src.ID, nil)
					tell("  the links under %s are closed", src.Routes[0].Path)
				}
			}
		}
		answer := []string{"link", "link", "rename", "skip"}[rnd.IntN(4)]
		tell("%s at %s (off: %v), %s", o.name, o.path, o.off, answer)
		before, people := here(), o.living()
		byName, byID := map[string]*store.User{}, map[int64]*store.User{}
		for _, u := range before {
			byName[u.Name], byID[u.ID] = u, u
		}
		prev, res := owner.bring(o.backup(t), answer)
		came := map[int]*store.User{} // by the data limit, which tells who it is
		after := here()
		for _, u := range after {
			if byID[u.ID] == nil {
				came[int(u.DataLimit>>30)] = u
			}
		}
		created, claims, proposed := 0, map[string]int{}, map[int]any{}
		rows := prev["sample"].([]any)
		if len(rows) != len(people) {
			fatal("%d rows for %d people", len(rows), len(people))
		}
		asked, _ := prev["asked"].([]any)
		for _, a := range asked {
			a := a.(map[string]any)
			proposed[int(a["user"].(float64))] = a["answer"]
		}
		for i, p := range people {
			row := rows[i].(map[string]any)
			as := row["as"].(string)
			tell("  %d %q is %s: here %v, asked %v, proposed %v, link %v", p.gb, p.email, as, row["here"], row["clash"], proposed[i], row["link"])
			secret, key := p.proofs()
			// has their link id, their UUID, or what an import since has seen
			certain := p.home != 0 && (p.known[secret] || p.known[key] || p.vless && byID[p.home].UUID == p.secret)
			is := byName[as]
			if row["here"] == true || row["clash"] == true {
				if claims[as]++; claims[as] > 1 {
					fatal("%s is %d's and another's of this backup", as, p.gb)
				}
			}
			switch {
			case row["here"] == true:
				if seen["somebody known again"]++; is.ID != p.home {
					fatal("%d is taken for %s without a question", p.gb, as)
				}
			case row["clash"] == true:
				if seen["a question"]++; certain && is.ID != p.home {
					fatal("%d is offered %s, and has %s", p.gb, as, byID[p.home].Name)
				}
				if answer == "skip" {
					continue
				}
				if p.home = is.ID; answer == "rename" {
					p.home = 0
				}
			default:
				switch {
				case certain:
					fatal("%d comes in again as %s, and has %s", p.gb, as, byID[p.home].Name)
				case p.home != 0:
					seen["nothing left to know them by"]++
				default:
					seen["somebody new"]++
				}
				if proposed[i] == "rename" { // for who is asked about because nothing decides
					seen["nothing proposed"]++
				}
				p.home = 0
			}
			if p.home == 0 {
				if created++; came[p.gb] == nil {
					fatal("%d did not come in", p.gb)
				}
				p.home, p.known = came[p.gb].ID, nil
			}
			if p.known == nil {
				p.known = map[string]bool{}
			}
			p.known[secret], p.known[key] = true, key != ""
		}
		if got := figures(res, "created"); len(after) != len(before)+created || got != fmt.Sprintf("created=%d", created) {
			fatal("%d users were here and %d came (%s), now %d", len(before), created, got, len(after))
		}
		for _, o := range panels {
			for _, p := range o.people {
				for _, src := range srv.oldSources() {
					if u, _, err := st.UserByAlias(src.ID, p.key); err == nil && len(p.key) >= 16 && p.home != 0 && u.ID != p.home {
						fatal("the link of %d under %s opens %s", p.gb, src.Routes[0].Path, u.Name)
					}
				}
			}
		}
	}
}

// count is how many rows of the preview say yes to what.
func count(rows []any, what string) int {
	n := 0
	for _, row := range rows {
		if row.(map[string]any)[what] == true {
			n++
		}
	}
	return n
}
