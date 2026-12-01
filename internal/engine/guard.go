package engine

// The security warning (routing.Guard): sites on threat lists go to the
// notice server's guard port, which shows web pages a warning with the reason
// and lets a site through only after the user chose to go on.

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/pedramrj/dunvex/internal/geodata"
	"github.com/pedramrj/dunvex/internal/guard"
	"github.com/pedramrj/dunvex/internal/routing"
)

const guardTag = "guard"

// guardDB is the threat lists of this server (next to Xray's site lists).
func (m *Manager) guardDB() *guard.DB {
	m.guardMu.Lock()
	defer m.guardMu.Unlock()
	if m.Guard == nil {
		m.Guard = &guard.DB{Dir: m.Xray.BinDir}
	}
	return m.Guard
}

// guardRefresh downloads the threat lists in the background when they are
// due (or now, when asked) and applies them when they changed.
func (m *Manager) guardRefresh(now bool) {
	set := routing.Load(m.Store)
	if !set.Guard.On || len(set.Guard.Lists) == 0 {
		return
	}
	db := m.guardDB()
	if !now && !db.Due(set.Guard.Lists) {
		return
	}
	m.guardMu.Lock()
	if m.guardBusy {
		m.guardMu.Unlock()
		return
	}
	m.guardBusy = true
	m.guardMu.Unlock()
	go func() {
		defer func() { m.guardMu.Lock(); m.guardBusy = false; m.guardMu.Unlock() }()
		changed, err := db.Update(set.Guard.Lists, nil)
		if err != nil {
			m.Store.Log("guard", "threat lists: %v", err)
		}
		if changed {
			st := db.Status()
			m.Store.Log("guard", "threat lists updated: %d threats, %d fake shops", st.Counts["threats"], st.Counts["fake"])
			m.RequestApply()
		}
	}()
}

// GuardUpdate downloads the threat lists now (the panel's button).
func (m *Manager) GuardUpdate() { m.guardRefresh(true) }

// GuardCheck downloads the threat lists when they are due.
func (m *Manager) GuardCheck() { m.guardRefresh(false) }

// GuardStatus is the lists' age and size on this server.
func (m *Manager) GuardStatus() guard.Status {
	st := m.guardDB().Status()
	m.guardMu.Lock()
	busy := m.guardBusy
	m.guardMu.Unlock()
	if busy && st.Error == "" {
		st.Error = "updating"
	}
	return st
}

// xrayGuardRules send every connection to a flagged site to the warning (an
// encrypted one is passed through or closed there, UDP has nowhere to go).
func (rp *routePlan) xrayGuardRules() []obj {
	if rp.guardPort == 0 {
		return nil
	}
	var ds []string
	for _, id := range rp.guardLists {
		ds = append(ds, "ext:"+guard.DatName+":"+strings.ToUpper(id))
	}
	ds = append(ds, domainList("domain:", rp.set.Guard.Domains)...)
	if len(ds) == 0 {
		return nil
	}
	r := obj{"domain": ds, "outboundTag": guardTag}
	if rp.guardStamp != "" {
		r["ruleTag"] = "guard-" + rp.guardStamp // new lists change the config, so Xray reads them again
	}
	return []obj{r}
}

// guardRuleSet writes a sing-box source rule-set for one threat list.
func (m *Manager) guardRuleSet(id, tag string) (string, error) {
	dir := m.guardDB().Dir
	return m.ruleFile(dir, guard.DatName, tag, "guard|"+id, func() (obj, error) {
		ds, err := geodata.Site(filepath.Join(dir, guard.DatName), strings.ToUpper(id))
		if err != nil {
			return nil, err
		}
		suffix := make([]string, 0, len(ds))
		for _, d := range ds {
			suffix = append(suffix, d.Value)
		}
		return obj{"version": 3, "rules": []obj{{"domain_suffix": suffix}}}, nil
	})
}

// threatView answers the warning page from the lists and the settings.
type threatView struct {
	db            *guard.DB
	set           routing.Guard
	custom, trust []string // sorted
}

func newThreatView(db *guard.DB, set routing.Guard) *threatView {
	t := &threatView{db: db, set: set, custom: append([]string{}, set.Domains...), trust: append([]string{}, set.Trust...)}
	sort.Strings(t.custom)
	sort.Strings(t.trust)
	return t
}

func (t *threatView) Flagged(host string) (string, string) {
	h := guard.Host(host)
	if d := guard.Match(t.custom, h); d != "" {
		return "custom", d
	}
	return t.db.Lookup(h, t.set.Lists)
}

func (t *threatView) Trusted(host string) bool { return guard.Match(t.trust, guard.Host(host)) != "" }
func (t *threatView) Strict() bool             { return t.set.Strict }
func (t *threatView) Minutes() int             { return t.set.Minutes }
func (t *threatView) Calm() bool               { return t.set.Calm }
