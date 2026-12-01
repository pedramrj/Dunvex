package engine

// Shared TLS ports (internal/front): the CDN protocols on one port listen
// on loopback without TLS; the front takes the TLS and sends each request on
// by its path. The panel's HTTPS server serves the panel's port itself and
// asks the front first; other shared ports get a listener of their own.

import "fmt"

func (m *Manager) applyFront(b built, ierrs map[int64]string) {
	if m.Front == nil {
		return
	}
	shared := 0
	if m.SharedPort != nil {
		shared = m.SharedPort()
	}
	env := m.Env()
	for port, err := range m.Front.Apply(b.fronts, shared, env.CertFile, env.KeyFile) {
		for _, id := range b.frontIn[port] {
			ierrs[id] = fmt.Sprintf("port %d: %v", port, err)
		}
	}
}
