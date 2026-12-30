package engine

import (
	"testing"

	"github.com/pedramrj/dunvex/internal/protocol"
)

// The shared ports get the certificate that links pinned until lately with
// every apply, and lose it again.
func TestSharedPortsGetTheOldCertificate(t *testing.T) {
	m := namesManager(t, t.TempDir())
	for _, old := range []string{"old.crt", ""} {
		env := protocol.Env{Host: "203.0.113.10", Domain: "vpn.example.com", CertFile: "c", KeyFile: "k", OldCertFile: old}
		if old != "" {
			env.OldKeyFile = "old.key"
		}
		m.Env = func() protocol.Env { return env }
		m.applyFront(built{}, map[int64]string{})
		if cert, key := m.Front.Old(); cert != env.OldCertFile || key != env.OldKeyFile {
			t.Errorf("the front has %q and %q, want %q", cert, key, old)
		}
	}
}
