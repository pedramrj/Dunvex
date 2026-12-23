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
	"time"

	"github.com/pedramrj/dunvex/internal/util"
)

// Room is what speaks against a restore to a moment: the disk would be full before its end,
// or a part of the WAL is not in the archive (nil: nothing does, or nobody can tell).
// PostgreSQL keeps most of the WAL that it replays. When the disk is full by that it goes
// down and does not start any more, and it cannot go back to what it was either.
func (c Cluster) Room(at int64) error {
	info, err := c.PITRInfo()
	if err != nil {
		return nil
	}
	wal, _ := c.files(info.wal)
	set, follow, _, _, _ := c.way(at, 0, info, wal)
	return c.room(at, set, follow, info, wal)
}

// room is Room for the way that a restore takes there (see way).
func (c Cluster) room(at int64, set, follow string, info PITRInfo, wal map[string]int64) error {
	size, _ := c.segment()
	if i := slices.IndexFunc(info.Backups, func(b PITRBackup) bool { return b.Label == set }); size > 0 && i >= 0 && len(info.Backups[i].first) == 24 {
		if err := c.gap(at, info.Backups[i], follows(info.Backups[i], follow), size, info, wal); err != nil {
			return err
		}
	}
	need, free := c.needs(at, set, follow, info, wal)
	if free >= need {
		return nil
	}
	return fmt.Errorf("no restore: the replay of the WAL up to that moment needs about %s more on the disk of %s, and %s is free: PostgreSQL would stop half way. "+
		"Make room there, or choose a moment sooner after a backup (dunvex db pitr lists them)", util.HumanBytes(need), filepath.Join(c.Data, "pg_wal"), util.HumanBytes(free))
}

// needs is how much room on the disk the replay of the WAL up to a moment takes, and how much is
// free (0 and 0: nobody can tell).
func (c Cluster) needs(at int64, set, follow string, info PITRInfo, wal map[string]int64) (need, free int64) {
	size, here := c.segment() // pgBackRest clears away what lies there
	free, ok := freeRoom(filepath.Join(c.Data, "pg_wal"))
	i := slices.IndexFunc(info.Backups, func(b PITRBackup) bool { return b.Label == set })
	if !ok || size == 0 || i < 0 || len(info.Backups[i].first) != 24 {
		return 0, 0
	}
	b := info.Backups[i]
	line := follows(b, follow)
	segs := c.segments(b, line, line, info, wal)
	// What it no longer needs it clears away late: seen with up to 4 times max_wal_size there.
	most := int64(2048) // MB, as Tuning sets it
	set, _ = c.Query("postgres", "SELECT setting FROM pg_settings WHERE name = 'max_wal_size'")
	if n, err := strconv.ParseInt(set, 10, 64); err == nil {
		most = n
	}
	need = (min(replayed(b.first, at, segs, size), 4*most<<20/size) + 10) * size // and some to spare
	return max(need-here, 4*size), free
}

// LeastRoom is what PostgreSQL needs on its disk to start: two segments of the WAL.
var LeastRoom int64 = 32 << 20

// Full says whether PostgreSQL's disk is full: it goes down by that and does not start.
func (c Cluster) Full() bool {
	free, ok := freeRoom(filepath.Join(c.Data, "pg_wal"))
	return ok && free < LeastRoom
}

// segment is how large one of the WAL is, and all that lie there together (0: there is none).
func (c Cluster) segment() (size, all int64) {
	lie, _ := filepath.Glob(filepath.Join(c.Data, "pg_wal", strings.Repeat("[0-9A-F]", 24)))
	for _, f := range lie {
		if fi, err := os.Stat(f); err == nil {
			size = fi.Size()
			all += size
		}
	}
	return size, all
}

// follows is the timeline that a restore from a backup follows (see way).
func follows(b PITRBackup, follow string) uint64 {
	if line, err := strconv.ParseUint(follow, 10, 32); err == nil {
		return line
	}
	return b.line // "current"
}

// segments are the files of the WAL from a backup on, on the timelines from one to another,
// and when each was archived.
func (c Cluster) segments(b PITRBackup, from, to uint64, info PITRInfo, wal map[string]int64) map[string]int64 {
	segs := map[string]int64{}
	for folder := range wal {
		if len(folder) == 16 && timeline(folder) >= from && timeline(folder) <= to && folder[8:] >= b.first[8:16] {
			files, _ := c.files(info.wal + "/" + folder)
			maps.Copy(segs, files)
		}
	}
	return segs
}

// gap says when a restore cannot get to a moment, or could not be undone, since a part of the
// WAL is not in the archive: PostgreSQL let go of it while that did not work (Watch).
func (c Cluster) gap(at int64, b PITRBackup, line uint64, size int64, info PITRInfo, wal map[string]int64) error {
	when := func(t int64) string { return time.Unix(t, 0).Format("2006-01-02 15:04:05 MST") }
	if from, _ := hole(b.first, at, c.segments(b, b.line, line, info, wal), size); from > 0 {
		next := "after the next backup"
		for _, n := range info.Backups {
			if !n.Error && n.Stop >= at {
				next = "from " + when(n.Stop+1) + " on"
				break
			}
		}
		return fmt.Errorf("no restore: the archive has no WAL from %s on until the backup after it, since archiving did not work then. Choose a moment before that, or %s", when(from), next)
	}
	if from := c.missing(info, wal, size); from > 0 {
		return fmt.Errorf("no restore: the archive has no WAL from %s on until it began again, and no backup since, so a restore that fails could not be undone: take a new backup first (dunvex db pitr backup)", when(from))
	}
	return nil
}

// missing is since when the archive lacks a part of the WAL that came after the newest backup
// (0: it has all of it, or nobody can tell).
func (c Cluster) missing(info PITRInfo, wal map[string]int64, size int64) int64 {
	set, follow, _, _, _ := c.way(math.MaxInt64, 0, info, wal)
	i := slices.IndexFunc(info.Backups, func(n PITRBackup) bool { return n.Label == set })
	if size == 0 || i < 0 || len(info.Backups[i].first) != 24 {
		return 0
	}
	b := info.Backups[i]
	from, _ := hole(b.first, math.MaxInt64, c.segments(b, b.line, follows(b, follow), info, wal), size)
	return from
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
	last, after := nth(first, size), int64(math.MaxInt64)
	for _, name := range inOrder(segs) {
		t := segs[name]
		if t-pause > after {
			break
		}
		last = max(last, nth(name, size))
		if t >= at {
			after = t
		}
	}
	return last - nth(first, size) + 1
}

// nth counts the segments of the WAL: their names do that in parts of 4 GB.
func nth(name string, size int64) int64 {
	part, _ := strconv.ParseInt(name[8:16], 16, 64)
	n, _ := strconv.ParseInt(name[16:24], 16, 64)
	return part*(1<<32/size) + n
}

// inOrder are the segments among the files of the WAL (a segment and its checksum; the others
// are notes on backups).
func inOrder(files map[string]int64) (names []string) {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if len(name) > 24 && name[24] == '-' {
			names = append(names, name)
		}
	}
	return names
}

// hole is where the WAL from a backup to a moment breaks off: when the last segment before that
// was archived, and the first one after it (0: it does not). The numbers of the segments go on
// from one timeline to the next: segs are those of the one that a restore follows, and of the
// ones before it, which count up to where that one begins.
//
// The moment is in the first segment that was archived after it. But where that one comes late,
// it had to wait, and then the moment may be in any of those that followed without a pause (as in
// replayed), or in one that is missing right after them.
func hole(first string, at int64, segs map[string]int64, size int64) (from, to int64) {
	names := inOrder(segs)
	if len(names) == 0 {
		return 0, 0
	}
	line, begins := timeline(names[len(names)-1]), int64(math.MaxInt64)
	for _, name := range names {
		if timeline(name) == line {
			begins = min(begins, nth(name, size))
		}
	}
	archived := map[int64]int64{}
	for _, name := range names {
		if n := nth(name, size); n >= nth(first, size) && (n < begins || timeline(name) == line) {
			archived[n] = segs[name]
		}
	}
	last, before, waited := int64(-1), int64(0), false
	for _, n := range slices.Sorted(maps.Keys(archived)) {
		t := archived[n]
		switch {
		case last >= 0 && n > last+1:
			return from, t
		case waited && t-pause > before:
			return 0, 0
		case !waited && t >= at:
			if last < 0 || t-from <= int64(ArchiveTimeout.Seconds())+pause {
				return 0, 0
			}
			waited = true
		}
		if last, before = n, t; !waited {
			from = t
		}
	}
	return 0, 0
}
