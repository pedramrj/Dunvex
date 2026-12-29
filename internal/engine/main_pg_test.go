package engine

import (
	"os"
	"testing"

	"github.com/pedramrj/dunvex/internal/coretest"
	"github.com/pedramrj/dunvex/internal/pgtest"
)

// The tests run on PostgreSQL: an embedded server for this package, or DUNVEX_TEST_POSTGRES.
func TestMain(m *testing.M) {
	coretest.Main()
	os.Exit(pgtest.Main(m))
}
