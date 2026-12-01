package domains

import (
	"os"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
)

// The tests run on PostgreSQL: an embedded server for this package, or DUNVEX_TEST_POSTGRES.
func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }
