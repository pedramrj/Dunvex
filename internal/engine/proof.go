package engine

import (
	"encoding/json"
	"slices"
	"strings"
)

// Proof is what worked on a server right before the update to a version: with
// that version it has to work again (internal/selfupdate).
type Proof struct {
	To      string   `json:"to"`
	Cores   []string `json:"cores,omitempty"`
	Configs []string `json:"configs,omitempty"` // on a panel: those that answered
	Direct  bool     `json:"direct,omitempty"`  // and the test pages did without a config too
}

const proofSetting = "update_proof"

// KeepProof notes what works now, with the cores that run, before the update
// to p.To.
func (m *Manager) KeepProof(p Proof) error {
	for name, runs := range m.RunningCores() {
		if runs {
			p.Cores = append(p.Cores, name)
		}
	}
	slices.Sort(p.Cores)
	b, _ := json.Marshal(p)
	return m.Store.SetSetting(proofSetting, string(b))
}

// LastProof is what has to work with this version (nil: the version before it
// left none).
func (m *Manager) LastProof(version string) *Proof {
	p := &Proof{}
	if json.Unmarshal([]byte(m.Store.GetSetting(proofSetting, "")), p) != nil || p.To != version {
		return nil
	}
	return p
}

// Works says what does not work here any more ("": everything does): the
// database takes something, the port of this program answers, and the cores
// that ran before run. One that has nothing to serve now is not missed, and
// neither is WARP's: it needs Cloudflare to answer.
func (m *Manager) Works(p *Proof, answers func() error) string {
	if err := m.Store.SetSetting(proofSetting, m.Store.GetSetting(proofSetting, "")); err != nil {
		return "the database takes nothing: " + err.Error()
	}
	if err := answers(); err != nil {
		return "Dunvex does not answer on its own port: " + err.Error()
	}
	if p == nil {
		return ""
	}
	var down []string
	for _, c := range m.supervised() {
		if c != supervisedCore(m.Usque) && slices.Contains(p.Cores, c.name()) && !c.Running() && !c.Status().Idle {
			down = append(down, c.name())
		}
	}
	if len(down) > 0 {
		return strings.Join(down, ", ") + " does not run"
	}
	return ""
}
