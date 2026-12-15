package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/backup"
	"github.com/pedramrj/dunvex/internal/node"
)

// A backup made on panel A and restored on a fresh panel B gives B the
// identity paired nodes pin (so they take its orders) and A's media.
func TestFullBackupMovesTheIdentity(t *testing.T) {
	a, _, ownerA, baseA := safetyServer(t)
	certA, _, err := node.LoadOrCreateCert(filepath.Join(a.Home, "certs"), "panel-client", "dunvex-panel")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(a.ReceiptDir(), 0o700)
	os.WriteFile(filepath.Join(a.ReceiptDir(), "r1.jpg"), []byte("JPEG"), 0o600)
	code, out := ownerA.do("POST", "/backups", map[string]any{"offsite": false})
	if e, _ := out["error"].(string); strings.Contains(e, "pg_dump is not installed") {
		t.Skip("no pg_dump / pg_restore here (embedded PostgreSQL has none): ", e)
	}
	if code != 200 || out["file"] == nil {
		t.Fatalf("backup on A: %d %v", code, out)
	}
	name := out["file"].(string)
	if filepath.Ext(name) != ".tar" {
		t.Errorf("a full backup should be a bundle: %s", name)
	}
	req, _ := http.NewRequest("GET", baseA+"/dunvex/api/backups/"+name, nil)
	for _, c := range ownerA.hc.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()

	// panel B: a new server, its own fresh identity
	b, stB, ownerB, baseB := safetyServer(t)
	certB, _, _ := node.LoadOrCreateCert(filepath.Join(b.Home, "certs"), "panel-client", "dunvex-panel")
	if bytes.Equal(certA.Certificate[0], certB.Certificate[0]) {
		t.Fatal("the test needs two different identities")
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	req, _ = http.NewRequest("POST", baseB+"/dunvex/api/restore", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Dunvex", "1")
	for _, c := range ownerB.hc.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("restore on B: %d %s", res.StatusCode, msg)
	}
	// the files wait for the database: they change together, at the restart
	if now, _, err := node.LoadOrCreateCert(filepath.Join(b.Home, "certs"), "panel-client", "dunvex-panel"); err != nil || !bytes.Equal(now.Certificate[0], certB.Certificate[0]) {
		t.Fatalf("B's identity changed before its database: %v", err)
	}
	if o := backup.RestoreStaged(b.Home, stB); o == nil || o.Error != "" {
		t.Fatalf("at the next start: %+v", o)
	}
	got, _, err := node.LoadOrCreateCert(filepath.Join(b.Home, "certs"), "panel-client", "dunvex-panel")
	if err != nil || !bytes.Equal(got.Certificate[0], certA.Certificate[0]) {
		t.Fatalf("B should now be A to the nodes: %v", err)
	}
	if r, _ := os.ReadFile(filepath.Join(b.ReceiptDir(), "r1.jpg")); string(r) != "JPEG" {
		t.Error("A's receipt is not on B")
	}
}
