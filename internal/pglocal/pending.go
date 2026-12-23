package pglocal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/util"
)

// Pending is a restore to a moment that was asked for. It is kept on the disk
// until it has returned: one that is cut off half way leaves PostgreSQL without
// files it can start with, and whoever comes next has to go on with it.
type Pending struct {
	To     int64  `json:"to"`               // the moment (Unix seconds)
	Tries  int    `json:"tries,omitempty"`  // how often it was begun
	Safety string `json:"safety,omitempty"` // the pg_dump copy of the database from before it
	NoCopy string `json:"noCopy,omitempty"` // why there is none: the database was damaged
	Line   uint64 `json:"line,omitempty"`   // the timeline the database was on when pgBackRest was asked to begin (0: it was not, or has not)
	Failed string `json:"failed,omitempty"` // why its last try failed, while the way back from that is not at its end

	// The way back to what the database was before it: what pgBackRest is asked for, and where in
	// the WAL the last change before it is. (v1.46.0 noted neither.)
	Back []string `json:"back,omitempty"`
	End  string   `json:"end,omitempty"`

	AtEnd bool `json:"atEnd,omitempty"` // the WAL ends before the moment, so files of its end are those of this restore (see wrote)

	home string // where it is kept
}

// MaxTries is how often a restore that is cut off is begun.
const MaxTries = 3

// PendingFile holds a restore to a moment: the panel asks for one there, and
// the start of the service that follows does it.
func PendingFile(home string) string { return filepath.Join(home, "pitr.pending") }

// ReadPending is the restore to a moment that waits in home (nil: none does).
func ReadPending(home string) *Pending {
	b, err := os.ReadFile(PendingFile(home))
	if err != nil {
		return nil
	}
	p := &Pending{}
	if json.Unmarshal(b, p) != nil { // asked for by an older version: the moment alone
		p = &Pending{}
		p.To, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	p.home = home
	return p
}

// Begun says whether pgBackRest may have been at work on the database's files for it.
func (p *Pending) Begun() bool { return p.Tries > 1 || p.Line > 0 }

// Save keeps the restore for the next start of the service.
func (p *Pending) Save(home string) error {
	p.home = home
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return util.ReplaceFile(PendingFile(home), b)
}
