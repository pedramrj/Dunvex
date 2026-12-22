package pglocal

import (
	"os"
	"path/filepath"
	"testing"
)

// Where there is no pg_lsclusters (RHEL and the like), the one PostgreSQL is
// found also when it does not answer: a restore to a moment that was cut off
// leaves it like that, and has to be finished.
func TestClustersWithoutAnAnswer(t *testing.T) {
	bin, data := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin) // none of this machine's PostgreSQL commands
	was := rhelData
	rhelData = data
	t.Cleanup(func() { rhelData = was })
	says := func(psql, systemctl string) {
		for name, body := range map[string]string{"runuser": psql, "systemctl": systemctl} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	says("exit 2", "exit 3")
	if list, err := Clusters(); err == nil {
		t.Errorf("no PostgreSQL here: %+v", list)
	}
	os.WriteFile(filepath.Join(data, "PG_VERSION"), []byte("16\n"), 0o600)
	for _, c := range []struct {
		what, psql, systemctl string
		online                bool
	}{
		{"it is down", "exit 2", "exit 3", false},
		{"it is starting", "exit 2", "exit 0", true},
		{"it answers", "echo 160004", "exit 0", true},
	} {
		says(c.psql, c.systemctl)
		got, ok := ForDSN("postgres://dunvex:x@127.0.0.1:5432/dunvex")
		if want := (Cluster{Version: "16", Name: "main", Port: 5432, Data: data, Online: c.online}); !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", c.what, got, ok, want)
		}
	}
}
