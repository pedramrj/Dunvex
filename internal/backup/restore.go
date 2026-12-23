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
	"github.com/pedramrj/dunvex/internal/util"
)

// Dirs are the folders of the panel in home that a full backup carries, by
// their name in it.
func Dirs(home string) map[string]string {
	return map[string]string{DirCerts: filepath.Join(home, "certs"), DirReceipts: filepath.Join(home, "receipts"), DirSupport: filepath.Join(home, "support")}
}

// withDB hands the backup's database to f as a file, in a temporary folder whose
// name begins with temp.
func (u *Unpacked) withDB(temp string, f func(path string) error) error {
	dir, err := os.MkdirTemp("", temp)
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
func (u *Unpacked) Check(st *store.Store) error { return u.withDB(store.CheckTemp, st.CheckBackup) }

// restore puts the backup in place of the database (database is the store's way to do
// that, temp its RestoreTemp) and the folders of a panel: all of it, or (on any error)
// nothing. list keeps on the disk what goes into the folders, before the first file does.
func (u *Unpacked) restore(temp string, database func(string, func() error) ([]store.TableCount, error), dirs map[string]string, list func([]placed) error) (counts []store.TableCount, err error) {
	var ps []placed
	err = u.withDB(temp, func(path string) (err error) {
		counts, err = database(path, func() (err error) {
			if ps, err = placing(u.Files, dirs, time.Now()); err == nil {
				err = list(ps)
			}
			if err != nil {
				return err
			}
			return place(ps)
		})
		return err
	})
	if err != nil {
		return nil, also(err, takeBack(ps))
	}
	return counts, nil
}

// also is a failure, and what went wrong on the way back from it.
func also(err, back error) error {
	switch {
	case back == nil:
		return err
	case err == nil:
		return back
	}
	return fmt.Errorf("%w; and %w", err, back)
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
	Safety string `json:"safety,omitempty"` // a copy of the database from before, or NoCopy
	Tries  int    `json:"tries,omitempty"`  // starts that began it

	// What it puts into the panel's folders, kept here before the first file is
	// written: the start after one that was killed takes them back, also those
	// that were cut short, and begins again.
	Files []placed `json:"files,omitempty"`
}

// Outcome is how a restore went. With an Error nothing was changed, unless it
// is Broken too: then the database from before, or a file, did not go back.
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
	case o.Broken && strings.Contains(o.Error, store.ErrNotPutBack.Error()):
		return fmt.Sprintf("the restore of %s broke off, and the database from before is not back: %s", o.From, o.Error)
	case o.Broken:
		return fmt.Sprintf("the restore of %s broke off, and files of the backup are still here: %s", o.From, o.Error)
	case o.Error != "":
		return fmt.Sprintf("the restore of %s did not go through, and nothing was changed: %s", o.From, o.Error)
	}
	return "the panel was restored from " + o.From
}

// NoCopy in place of a copy of the database from before is a restore that goes on
// without one: a damaged database cannot be copied (dunvex db restore --no-copy).
const NoCopy = "none"

// NotCopied is the refusal of a restore whose copy of the database as it is failed. For
// a damaged database it says how to go on.
func NotCopied(err error) error {
	if errors.Is(err, store.ErrDamaged) {
		return fmt.Errorf("no restore: %w. So no copy of it can be kept first. On the server, dunvex db pitr restore --to <moment> "+
			"puts it back to a moment from before the damage, and dunvex db restore --no-copy <file> restores a backup without that copy", err)
	}
	return fmt.Errorf("no restore: the safety copy of the current database failed: %w", err)
}

// staging keeps two restores asked for at once from mixing their files.
var staging sync.Mutex

// Stage keeps an opened backup (Unpacked.Plain) for the next start; from is its
// name as the owner knows it, safety a copy of the database as it is now (or NoCopy).
func Stage(home string, plain []byte, from, safety string) error {
	staging.Lock()
	defer staging.Unlock()
	file := filepath.Join(home, "backups", "restore-staged")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := util.ReplaceFile(file, plain); err != nil {
		return err
	}
	sg := &staged{File: file, From: from, Safety: safety}
	if cut := pending(home); cut != nil && cut.Tries > 0 {
		// this one replaces one that was cut off: what the panel was before that
		// one is also what it was before this one
		sg.Tries, sg.Files = 1, cut.Files
		if cut.Safety != "" && cut.Safety != NoCopy {
			sg.Safety = cut.Safety
		}
	}
	if err := sg.save(home); err != nil {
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
	return util.ReplaceFile(filepath.Join(home, pendingName), b)
}

// pending reads what is staged (nil: nothing is).
func pending(home string) *staged {
	b, err := os.ReadFile(filepath.Join(home, pendingName))
	if err != nil {
		return nil
	}
	sg := &staged{}
	if json.Unmarshal(b, sg) != nil || sg.File == "" { // staged by an older version: the path of the file alone
		sg = &staged{File: strings.TrimSpace(string(b))}
		sg.From = filepath.Base(sg.File)
	}
	return sg
}

// begin counts this try of what is staged (nil: nothing is).
func begin(home string) (*staged, error) {
	sg := pending(home)
	if sg == nil {
		return nil, nil
	}
	if sg.Tries >= maxTries {
		return sg, fmt.Errorf("the restore was interrupted %d times (the panel or the server stopped in the middle of it)", sg.Tries)
	}
	sg.Tries++
	return sg, sg.save(home)
}

// Staged says whether a restore waits for the next start.
func Staged(home string) bool {
	_, err := os.Stat(filepath.Join(home, pendingName))
	return err == nil
}

// RestoreStaged does the restore that is staged, if there is one, and says how
// it went (also kept for the panel: LastRestore). It runs once: only a start
// that died in the middle is tried again.
func RestoreStaged(home string, st *store.Store) *Outcome {
	if !Staged(home) {
		return nil
	}
	if done, err := st.LockRestore(); err == nil {
		defer done()
	}
	return doStaged(home, st)
}

// RestoreNow stages a backup (see Stage) and restores it at once. The caller
// holds LockRestore, so the one it stages is the one that is done.
func RestoreNow(home string, st *store.Store, plain []byte, from, safety string) (*Outcome, error) {
	if err := Stage(home, plain, from, safety); err != nil {
		return nil, err
	}
	if o := doStaged(home, st); o != nil {
		return o, nil
	}
	return nil, errors.New("what was staged is gone")
}

func doStaged(home string, st *store.Store) *Outcome {
	sg, err := begin(home)
	if sg == nil { // the process this one waited for has done it
		return LastRestore(st)
	}
	var back error
	if sg.Tries > 1 { // the start before this one died in the middle
		left, _ := filepath.Glob(filepath.Join(os.TempDir(), st.RestoreTemp()+"*"))
		for _, dir := range left {
			os.RemoveAll(dir)
		}
		back = sg.goBack(st)
	}
	var counts []store.TableCount
	if err == nil {
		counts, err = sg.restore(home, st)
	}
	if err != nil {
		err = also(err, back)
	}
	o := Record(st, sg.From, counts, err)
	if strings.HasPrefix(filepath.Base(sg.File), "restore-") {
		os.Remove(sg.File)
	}
	os.Remove(filepath.Join(home, pendingName))
	return o
}

// goBack makes the panel what it was before the restore. A start that died may
// have got as far as the backup's database, and its files.
func (sg *staged) goBack(st *store.Store) (err error) {
	if sg.Safety == NoCopy {
		err = fmt.Errorf("%w: there is no copy of it", store.ErrNotPutBack)
	} else if sg.Safety != "" {
		if e := st.PutBack(sg.Safety); e != nil {
			err = fmt.Errorf("%w (%v): it is in %s", store.ErrNotPutBack, e, sg.Safety)
		}
	}
	return also(err, takeBack(sg.Files))
}

func (sg *staged) restore(home string, st *store.Store) ([]store.TableCount, error) {
	data, err := os.ReadFile(sg.File)
	if err != nil {
		return nil, err
	}
	up, err := Unpack(data, "")
	if err != nil {
		return nil, err
	}
	database := st.RestoreFileThen
	if sg.Safety == NoCopy {
		database = st.RestoreWithoutCopy
	}
	return up.restore(st.RestoreTemp(), database, Dirs(home), func(ps []placed) error {
		sg.Files = ps
		return sg.save(home)
	})
}

// Record notes how a restore went, for the panel (LastRestore) and its events.
func Record(st *store.Store, from string, counts []store.TableCount, err error) *Outcome {
	o := &Outcome{At: time.Now().Unix(), From: from}
	for _, c := range counts {
		o.Rows += c.Rows
	}
	if err != nil {
		o.Error, o.Broken = err.Error(), errors.Is(err, store.ErrNotPutBack) || errors.Is(err, errFilesStay)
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
