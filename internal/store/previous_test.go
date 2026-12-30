package store

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
)

// An update that does not do its work here goes back by itself, and the release
// before it has to live with the database as the new one left it. So the store
// of that release is taken from the repository and works with this one's
// database.
func TestPreviousReleaseOpensThisDatabase(t *testing.T) {
	git := func(args ...string) ([]byte, error) { return exec.Command("git", args...).Output() }
	out, err := git("describe", "--tags", "--abbrev=0", "--match", "v[0-9]*", "HEAD^")
	tag := strings.TrimSpace(string(out))
	if err != nil || tag == "" {
		t.Skip("the release before this one is not in this copy of the repository")
	}
	src, err := git("-C", filepath.Join("..", ".."), "archive", tag, "go.mod", "go.sum", "internal")
	if err != nil {
		t.Fatalf("%s: %v", tag, err)
	}
	dir := t.TempDir()
	for tr := tar.NewReader(bytes.NewReader(src)); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if to := filepath.Join(dir, filepath.FromSlash(h.Name)); h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			os.MkdirAll(filepath.Dir(to), 0o755)
			if err := os.WriteFile(to, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	os.MkdirAll(filepath.Join(dir, "cmd", "previous"), 0o755)
	os.WriteFile(filepath.Join(dir, "cmd", "previous", "main.go"), []byte(previousPanel), 0o644)

	// what a panel holds, written by this version
	dsn := pgtest.DSN(t)
	st, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	fill := func(name string) {
		t.Helper()
		for _, err := range []error{
			st.CreateUser(&User{Name: name, UUID: name + "-uuid", Password: "p", SubToken: name + "-token", Enabled: true}),
			st.CreateNode(&Node{Name: name, Address: "192.0.2.7", AgentPort: 2097, Fingerprint: name, Enabled: true, CertKeySHA256: "k"}),
			st.CreateInbound(&Inbound{Preset: "vless-reality-vision", Port: 40000 + len(name), Enabled: true, Params: map[string]any{"sni": "a"}}),
			st.UpsertAdmin(name, "hash"),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	fill("new")
	st.Close()

	cmd := exec.Command("go", "run", "./cmd/previous", dsn)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s does not work with this database: %v\n%s", tag, err, out)
	}

	// and this version with what the previous one wrote meanwhile
	if st, err = Open(dsn); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	users, _ := st.Users()
	nodes, _ := st.Nodes()
	ins, _ := st.Inbounds()
	if len(users) != 2 || len(nodes) != 2 || len(ins) != 2 {
		t.Errorf("after %s: %d users, %d servers, %d protocols", tag, len(users), len(nodes), len(ins))
	}
	fill("newer")
}

// previousPanel is what the release before does with the database.
const previousPanel = `package main

import (
	"fmt"
	"os"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

func must(err error) {
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func main() {
	st, err := store.Open(os.Args[1])
	must(err)
	defer st.Close()
	users, err := st.Users()
	must(err)
	nodes, err := st.Nodes()
	must(err)
	ins, err := st.Inbounds()
	must(err)
	if len(users) != 1 || len(nodes) != 1 || len(ins) != 1 {
		must(fmt.Errorf("it sees %d users, %d servers, %d protocols", len(users), len(nodes), len(ins)))
	}
	must(st.UpdateUser(users[0]))
	must(st.UpdateNode(nodes[0]))
	must(st.UpdateInbound(ins[0]))
	must(st.AddTraffic(time.Now(), map[int64]store.Traffic{users[0].ID: {Up: 1, Down: 2}}, map[int64]store.Traffic{ins[0].ID: {Up: 1, Down: 2}}))
	must(st.CreateUser(&store.User{Name: "old", UUID: "old-uuid", Password: "p", SubToken: "old-token", Enabled: true}))
	must(st.CreateNode(&store.Node{Name: "old", Address: "192.0.2.8", AgentPort: 2097, Fingerprint: "old", Enabled: true}))
	must(st.CreateInbound(&store.Inbound{Preset: "hysteria2", Port: 40010, Enabled: true, Params: map[string]any{"sni": "a"}}))
	must(st.UpsertAdmin("old", "hash"))
	must(st.SetSetting("host", "192.0.2.1"))
	st.Log("update", "back again")
	if len(st.Events(5)) != 1 {
		must(fmt.Errorf("no events"))
	}
}
`
