package backup

// Putting a backup back. A restore replaces the whole panel, so it is all or
// nothing: the backup is checked before anything changes, its database and its
// files go in together, and when either cannot, both stay as they were.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// Dirs are the folders of the panel in home that a full backup carries, by
// their name in it.
func Dirs(home string) map[string]string {
	return map[string]string{DirCerts: filepath.Join(home, "certs"), DirReceipts: filepath.Join(home, "receipts"), DirSupport: filepath.Join(home, "support")}
}

// withDB hands the backup's database to f as a file.
func (u *Unpacked) withDB(f func(path string) error) error {
	dir, err := os.MkdirTemp("", store.RestoreTemp)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "database"+Ext(u.DB))
	if err := os.WriteFile(p, u.DB, 0o600); err != nil {
		return err
	}
	return f(p)
}

// Check says whether the backup can be restored (see store.CheckBackup). It
// changes nothing.
func (u *Unpacked) Check(st *store.Store) error { return u.withDB(st.CheckBackup) }

// Restore puts the backup in place of the database and the folders of a panel:
// all of it, or (on any error) nothing.
func (u *Unpacked) Restore(st *store.Store, dirs map[string]string) (counts []store.TableCount, err error) {
	undo := func() {}
	err = u.withDB(func(path string) (err error) {
		counts, err = st.RestoreFileThen(path, func() (err error) {
			undo, err = RestoreFiles(u.Files, dirs, time.Now())
			return err
		})
		return err
	})
	if err != nil {
		undo()
		return nil, err
	}
	return counts, nil
}

// ---------------------------------------------------------------- at the next start

// The panel cannot replace the database it runs on: it stages the backup, and
// the next start restores it before anything opens. `dunvex db restore` stages
// it too, and does it at once with the service stopped: if that is cut off, the
// service's next start takes over.

const (
	pendingName = "restore.pending" // in the panel's folder: what is staged
	keyLast     = "restore_last"    // setting: how the last restore went (Outcome)
	maxTries    = 3                 // starts that may die in the middle of one
)

// staged is the content of pendingName.
type staged struct {
	File   string `json:"file"`             // the backup, opened (no passphrase needed)
	From   string `json:"from"`             // its name, as the owner knows it
	Safety string `json:"safety,omitempty"` // a copy of the database from before
	Tries  int    `json:"tries,omitempty"`  // starts that began it
}

// Outcome is how a restore went. With an Error nothing was changed, unless it
// is Broken too: then not even the database from before went back.
type Outcome struct {
	At     int64  `json:"at"`
	From   string `json:"from"`
	Rows   int64  `json:"rows,omitempty"`
	Error  string `json:"error,omitempty"`
	Broken bool   `json:"broken,omitempty"`
}

// String says how it went, for the events and the log.
func (o *Outcome) String() string {
	switch {
	case o.Broken:
		return fmt.Sprintf("the restore of %s broke off, and the database from before is not back: %s", o.From, o.Error)
	case o.Error != "":
		return fmt.Sprintf("the restore of %s did not go through, and nothing was changed: %s", o.From, o.Error)
	}
	return "the panel was restored from " + o.From
}

// staging keeps two restores asked for at once from mixing their files.
var staging sync.Mutex

// Stage keeps an opened backup (Unpacked.Plain) for the next start; from is its
// name as the owner knows it, safety a copy of the database as it is now.
func Stage(home string, plain []byte, from, safety string) error {
	staging.Lock()
	defer staging.Unlock()
	file := filepath.Join(home, "backups", "restore-staged")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := replaceFile(file, plain); err != nil {
		return err
	}
	if err := (&staged{File: file, From: from, Safety: safety}).save(home); err != nil {
		os.Remove(file)
		return err
	}
	return nil
}

func (sg *staged) save(home string) error {
	b, err := json.Marshal(sg)
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(home, pendingName), b)
}

// replaceFile writes a file whole or not at all.
func replaceFile(p string, b []byte) error {
	if err := os.WriteFile(p+".part", b, 0o600); err != nil {
		os.Remove(p + ".part")
		return err
	}
	return os.Rename(p+".part", p)
}

// begin reads what is staged (nil: nothing is) and counts this try.
func begin(home string) (*staged, error) {
	b, err := os.ReadFile(filepath.Join(home, pendingName))
	if err != nil {
		return nil, nil
	}
	sg := &staged{}
	if json.Unmarshal(b, sg) != nil || sg.File == "" { // staged by an older version: the path of the file alone
		sg = &staged{File: strings.TrimSpace(string(b))}
		sg.From = filepath.Base(sg.File)
	}
	if sg.Tries >= maxTries {
		return sg, fmt.Errorf("the restore was interrupted %d times (the panel or the server stopped in the middle of it)", sg.Tries)
	}
	sg.Tries++
	return sg, sg.save(home)
}

// RestoreStaged does the restore that is staged, if there is one, and says how
// it went (also kept for the panel: LastRestore). It runs once: only a start
// that died in the middle is tried again.
func RestoreStaged(home string, st *store.Store) *Outcome {
	if _, err := os.Stat(filepath.Join(home, pendingName)); err != nil {
		return nil
	}
	if done, err := st.LockRestore(); err == nil {
		defer done()
	}
	sg, err := begin(home)
	if sg == nil { // the process this one waited for has done it
		return LastRestore(st)
	}
	if sg.Tries > 1 { // the start before this one died in the middle
		left, _ := filepath.Glob(filepath.Join(os.TempDir(), store.RestoreTemp+"*"))
		for _, dir := range left {
			os.RemoveAll(dir)
		}
	}
	var counts []store.TableCount
	if err == nil {
		var data []byte
		if data, err = os.ReadFile(sg.File); err == nil {
			var up *Unpacked
			if up, err = Unpack(data, ""); err == nil {
				counts, err = up.Restore(st, Dirs(home))
			}
		}
	}
	if err != nil && sg.Tries > 1 && sg.Safety != "" {
		// the start that died may have got as far as the backup's database
		if _, back := st.RestoreFile(sg.Safety); back != nil {
			err = fmt.Errorf("%w; and %w (%v): it is in %s", err, store.ErrNotPutBack, back, sg.Safety)
		}
	}
	o := Record(st, sg.From, counts, err)
	if strings.HasPrefix(filepath.Base(sg.File), "restore-") {
		os.Remove(sg.File)
	}
	os.Remove(filepath.Join(home, pendingName))
	return o
}

// Record notes how a restore went, for the panel (LastRestore) and its events.
func Record(st *store.Store, from string, counts []store.TableCount, err error) *Outcome {
	o := &Outcome{At: time.Now().Unix(), From: from}
	for _, c := range counts {
		o.Rows += c.Rows
	}
	if err != nil {
		o.Error, o.Broken = err.Error(), errors.Is(err, store.ErrNotPutBack)
	}
	st.Log("settings", "%s", o)
	b, _ := json.Marshal(o)
	st.SetSetting(keyLast, string(b))
	return o
}

// LastRestore is how the last restore went (nil: there was none).
func LastRestore(st *store.Store) *Outcome {
	var o Outcome
	if json.Unmarshal([]byte(st.GetSetting(keyLast, "")), &o) != nil || o.At == 0 {
		return nil
	}
	return &o
}
