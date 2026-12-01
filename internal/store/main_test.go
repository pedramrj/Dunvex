package store

import (
	"os"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

// openTest opens a store on an empty database of its own.
func openTest(t testing.TB) *Store {
	t.Helper()
	st, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}
