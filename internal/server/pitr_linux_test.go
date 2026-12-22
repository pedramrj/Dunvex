package server

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pglocal"
)

// The page does not stage a restore to a moment that the disk has no room for: the panel
// would restart for nothing.
func TestTheDiskHasNoRoomForThatMoment(t *testing.T) {
	srv, st, owner, _ := safetyServer(t)
	dir, now := t.TempDir(), time.Now().Unix()
	dsn, err := url.Parse(st.DSN())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"bin/pg_lsclusters": "#!/bin/sh\necho '17 main " + dsn.Port() + " online postgres " + dir + "/data " + dir + "/log'\n",
		"bin/runuser":       "#!/bin/sh\nshift 3; exec \"$@\"\n",
		"bin/psql":          "#!/bin/sh\ncat >/dev/null\n",
		"bin/pgbackrest":    "#!/bin/sh\ncase \"$*\" in *info*) cat " + dir + "/info ;; *) echo '{}' ;; esac\n",
		"info": fmt.Sprintf(`[{"archive":[{"id":"17-1"}],"backup":[{"archive":{"start":"000000010000000000000005"},"label":"full","timestamp":{"start":%d,"stop":%d},"type":"full"}],"status":{"code":0,"message":"ok"}}]`,
			now-3600, now-3600),
		"pgbackrest.conf":                      "",
		"data/pg_wal/000000010000000000000006": "",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	root, conf := pglocal.Root, pglocal.ConfDir
	pglocal.Root, pglocal.ConfDir = func() bool { return true }, dir
	t.Cleanup(func() { pglocal.Root, pglocal.ConfDir = root, conf })
	for _, c := range []struct {
		segment int64 // the size of one of the WAL's
		code    int
		waits   bool
	}{{1 << 40, 409, false}, {1 << 10, 200, true}} {
		if err := os.Truncate(filepath.Join(dir, "data/pg_wal/000000010000000000000006"), c.segment); err != nil {
			t.Fatal(err)
		}
		code, out := owner.do("POST", "/backups/pitr/restore", map[string]any{"to": now - 60})
		msg, _ := out["error"].(string)
		if code != c.code || (pglocal.ReadPending(srv.Home) != nil) != c.waits || strings.Contains(msg, " more on the disk of ") == c.waits {
			t.Errorf("%d: %d %q, waiting: %v", c.segment, code, msg, pglocal.ReadPending(srv.Home))
		}
	}
}
