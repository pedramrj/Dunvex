package engine

import "github.com/pedramrj/dunvex/internal/protocol"

// masqueProblem says why this server's Xray cannot serve MASQUE ("" when it
// can, or when Xray is not installed yet: its install applies the config
// again). An Xray older than the inbound would refuse the whole config, so a
// MASQUE inbound waits with this error instead.
func (m *Manager) masqueProblem() string {
	if m.Xray == nil || !m.Xray.Installed() {
		return ""
	}
	if v := m.Xray.Version(); v != "" && !versionAtLeast(v, protocol.MasqueXray) {
		return "MASQUE needs Xray " + protocol.MasqueXray + " or newer, and this server runs Xray " + v + ": update Xray in Settings › Cores"
	}
	return ""
}

// MasqueProblem says why this server cannot run a MASQUE inbound ("" = it
// can), for the panel to refuse one before it is saved.
func (m *Manager) MasqueProblem() string { return m.masqueProblem() }
