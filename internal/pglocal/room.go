package pglocal

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pedramrj/dunvex/internal/util"
)

// Room is what speaks against a restore to a moment: the disk would be full before its end
// (nil: there is room, or nobody can tell). PostgreSQL keeps most of the WAL that it
// replays. When the disk is full by that it goes down and does not start any more, and it
// cannot go back to what it was either.
func (c Cluster) Room(at int64) error {
	info, err := c.PITRInfo()
	if err != nil {
		return nil
	}
	wal, _ := c.files(info.wal)
	set, follow, _ := c.way(at, 0, info, wal)
	return c.room(at, set, follow, info, wal)
}

// room is Room for the way that a restore takes there (see way).
func (c Cluster) room(at int64, set, follow string, info PITRInfo, wal map[string]int64) error {
	dir := filepath.Join(c.Data, "pg_wal")
	lie, _ := filepath.Glob(filepath.Join(dir, strings.Repeat("[0-9A-F]", 24)))
	var size, here int64 // of one segment, and of all that lie there: pgBackRest clears them away
	for _, f := range lie {
		if fi, err := os.Stat(f); err == nil {
			size = fi.Size()
			here += size
		}
	}
	free, ok := freeRoom(dir)
	i := slices.IndexFunc(info.Backups, func(b PITRBackup) bool { return b.Label == set })
	if !ok || size == 0 || i < 0 || len(info.Backups[i].first) != 24 {
		return nil
	}
	b := info.Backups[i]
	line, err := strconv.ParseUint(follow, 10, 32)
	if err != nil { // "current"
		line = b.line
	}
	segs := map[string]int64{}
	for folder := range wal {
		if len(folder) == 16 && timeline(folder) == line && folder[8:] >= b.first[8:16] {
			files, _ := c.files(info.wal + "/" + folder)
			maps.Copy(segs, files)
		}
	}
	// What it no longer needs it clears away late: seen with up to 4 times max_wal_size there.
	most := int64(2048) // MB, as Tuning sets it
	set, _ = c.Query("postgres", "SELECT setting FROM pg_settings WHERE name = 'max_wal_size'")
	if n, err := strconv.ParseInt(set, 10, 64); err == nil {
		most = n
	}
	need := (min(replayed(b.first, at, segs, size), 4*most<<20/size) + 10) * size // and some to spare
	if need = max(need-here, 4*size); free >= need {
		return nil
	}
	return fmt.Errorf("no restore: the replay of the WAL up to that moment needs about %s more on the disk of %s, and %s is free: PostgreSQL would stop half way. "+
		"Make room there, or choose a moment sooner after a backup (dunvex db pitr lists them)", util.HumanBytes(need), dir, util.HumanBytes(free))
}

// pause is how long nothing is archived, in seconds, when no segment waits for it any more:
// where archiving fails, PostgreSQL tries again within a minute.
const pause = 90

// replayed is how many segments of the WAL a restore to a moment needs at most, from the one
// that its backup began in. segs are the files of the timeline that it follows, and when each
// was archived; size is how large one is.
//
// The moment is in the first one that was archived after it. But where they had to wait
// (archiving did not work for a while, or was slower than the changes) that says little:
// then it may be in any of those that followed without a pause.
func replayed(first string, at int64, segs map[string]int64, size int64) int64 {
	nth := func(name string) int64 { // they are counted in parts of 4 GB
		part, _ := strconv.ParseInt(name[8:16], 16, 64)
		n, _ := strconv.ParseInt(name[16:24], 16, 64)
		return part*(1<<32/size) + n
	}
	last, after := nth(first), int64(math.MaxInt64)
	for _, name := range slices.Sorted(maps.Keys(segs)) {
		if len(name) <= 24 || name[24] != '-' { // a note on a backup, not a segment and its checksum
			continue
		}
		t := segs[name]
		if t-pause > after {
			break
		}
		last = max(last, nth(name))
		if t >= at {
			after = t
		}
	}
	return last - nth(first) + 1
}
