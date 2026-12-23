package pglocal

import "testing"

// A database that went back twice. On the first timeline it had a full backup and a
// daily one; it went back to a moment between the two (timeline 2, with the backup
// after that restore); then to one of the first timeline again, after the daily
// backup (timeline 3, where the backup after it failed). One more restore failed and
// was undone, which begins a timeline too (4). Every moment is to be found on the
// timeline that the database was on then, from a backup that leads there.
func TestPick(t *testing.T) {
	backups := []PITRBackup{
		{Label: "full", Stop: 100, line: 1, end: lsn("0/5000148")},
		{Label: "daily", Stop: 200, line: 1, end: lsn("0/8000148")},
		{Label: "after", Stop: 320, line: 2, end: lsn("0/8000148")},
		{Label: "broken", Stop: 330, line: 2, end: lsn("0/9000148"), Error: true},
	}
	began := map[uint64]int64{2: 310, 3: 510, 4: 710}
	history := map[uint64]string{
		2: "1\t0/7000000\tbefore 2026-12-01 10:00:00.5+00\n",
		3: "1\t0/9000000\tbefore 2026-12-02 10:00:00.5+00\n",
		4: "1\t0/9000000\tbefore 2026-12-02 10:00:00.5+00\n\n3\t0/C000000\tno recovery target specified\n",
	}
	read := func(line uint64) string { return history[line] }
	for _, c := range []struct {
		name  string
		at    int64
		began map[uint64]int64
		label string
		line  uint64
	}{
		{"before the first backup", 50, began, "", 0},
		{"in the second in which it ended", 100, began, "", 1}, // its end may be later in that second
		{"right after it", 101, began, "full", 1},
		{"in the second in which the daily one ended", 200, began, "full", 1},
		{"before the moment the first restore went to", 150, began, "full", 1},
		{"undone by the first restore", 250, began, "daily", 1},
		{"in the first restore", 305, began, "daily", 1},
		{"after it, before the backup after it", 315, began, "full", 2}, // the daily one was undone
		{"after that backup", 400, began, "after", 2},
		{"in the second restore", 505, began, "after", 2},
		{"after it", 600, began, "daily", 3}, // the backup after the first restore was undone
		{"after the one that failed", 800, began, "daily", 4},
		{"undone, and nothing says when the timelines began", 250, nil, "daily", 1},
		{"after all, and nothing says when they began", 800, nil, "after", 2},
	} {
		b, line := pick(c.at, backups, c.began, read)
		if b == nil {
			b = &PITRBackup{}
		}
		if b.Label != c.label || line != c.line {
			t.Errorf("%s: %q on timeline %d, want %q on %d", c.name, b.Label, line, c.label, c.line)
		}
	}
	// the full backup is gone (its days are over): no backup leads there
	if b, line := pick(315, backups[1:], began, read); b != nil || line != 2 {
		t.Errorf("no backup: %v on timeline %d", b, line)
	}
}

// The replay needs the WAL from where the backup began to the first segment that was archived
// after the moment, and more where segments had to wait for their archiving: they were
// written long before.
func TestReplayed(t *testing.T) {
	const mb = 1 << 20
	segs := map[string]int64{
		"0000000200000000000000FE-1f.zst": 100, "0000000200000000000000FE.00000028.backup": 101,
		"0000000200000000000000FF-1f.zst": 400, "000000020000000100000000-1f.zst": 700, "000000020000000100000001-1f.zst": 1000,
	}
	waited := map[string]int64{ // archiving did not work from 400 to 5000
		"0000000200000000000000FE-1f.zst": 100, "0000000200000000000000FF-1f.zst": 400,
		"000000020000000100000000-1f.zst": 5000, "000000020000000100000001-1f.zst": 5002, "000000020000000100000002-1f.zst": 5064,
		"000000020000000100000003-1f.zst": 5300, "000000020000000100000004-1f.zst": 5600,
	}
	for _, c := range []struct {
		name  string
		first string // of the backup
		at    int64
		segs  map[string]int64
		size  int64
		want  int64
	}{
		{"in the segment after the backup", "0000000200000000000000FE", 200, segs, 16 * mb, 2},
		{"in the next part of the WAL", "0000000200000000000000FE", 500, segs, 16 * mb, 3},
		{"at the end", "0000000200000000000000FE", 2000, segs, 16 * mb, 4},
		{"from a backup of an older timeline", "0000000100000000000000F0", 50, segs, 16 * mb, 15},
		{"larger segments", "00000002000000000000003E", 500, map[string]int64{"00000002000000000000003F-1f.zst": 400, "000000020000000100000000-1f.zst": 700}, 64 * mb, 3},
		{"before they had to wait", "0000000200000000000000FE", 300, waited, 16 * mb, 2},
		{"while they waited", "0000000200000000000000FE", 1000, waited, 16 * mb, 5},
		{"after that", "0000000200000000000000FE", 5200, waited, 16 * mb, 6},
		{"nothing archived since", "0000000200000000000000FE", 200, nil, 16 * mb, 1},
	} {
		if n := replayed(c.first, c.at, c.segs, c.size); n != c.want {
			t.Errorf("%s: %d segments, want %d", c.name, n, c.want)
		}
	}
}

// Where PostgreSQL let go of the WAL for a while, the segments are counted on, and those of that
// time are missing: a replay ends before them.
func TestAHoleInTheWAL(t *testing.T) {
	segs := map[string]int64{ // 0000000200000001-00 and -01 are missing
		"0000000200000000000000FD-1f.zst": 100, "0000000200000000000000FE-1f.zst": 200, "0000000200000000000000FF-1f.zst": 300,
		"0000000200000000000000FF.00000028.backup": 301, "000000020000000100000002-1f.zst": 5000, "000000020000000100000003-1f.zst": 5300,
	}
	for _, c := range []struct {
		name     string
		first    string // of the backup
		at       int64
		from, to int64
	}{
		{"before it", "0000000200000000000000FD", 250, 0, 0},
		{"in the last segment before it", "0000000200000000000000FD", 300, 0, 0},
		{"in it", "0000000200000000000000FD", 1000, 300, 5000},
		{"after it, from a backup before it", "0000000200000000000000FE", 5200, 300, 5000},
		{"after it, from a backup after it", "000000020000000100000002", 5200, 0, 0},
		{"at the end", "000000020000000100000002", 1 << 40, 0, 0},
		{"from a backup of an older timeline", "0000000100000000000000F0", 1000, 300, 5000},
	} {
		if from, to := hole(c.first, c.at, segs, 16<<20); from != c.from || to != c.to {
			t.Errorf("%s: from %d to %d, want %d to %d", c.name, from, to, c.from, c.to)
		}
	}
	const mb16 = 16 << 20
	for _, c := range []struct {
		name     string
		segs     map[string]int64
		from, to int64
	}{
		{"a restore began the second one", map[string]int64{"000000010000000000000010-1f": 100, "000000010000000000000011-1f": 200, "000000010000000000000012-1f": 300,
			"000000020000000000000011-1f": 900, "000000020000000000000012-1f": 1000}, 0, 0},
		{"what it undid had a hole", map[string]int64{"000000010000000000000010-1f": 100, "000000010000000000000011-1f": 200, "000000010000000000000015-1f": 300,
			"000000020000000000000011-1f": 900}, 0, 0},
		{"another server was the primary for a while", map[string]int64{"000000010000000000000010-1f": 100, "000000010000000000000011-1f": 200,
			"000000030000000000000020-1f": 900, "000000030000000000000021-1f": 1000}, 200, 900},
	} {
		if from, to := hole("000000010000000000000010", 1<<40, c.segs, mb16); from != c.from || to != c.to {
			t.Errorf("%s: from %d to %d, want %d to %d", c.name, from, to, c.from, c.to)
		}
	}
	if from, to := hole("00000002000000000000003E", 900, map[string]int64{"00000002000000000000003E-1f.zst": 300, "00000002000000000000003F-1f.zst": 400, "000000020000000100000000-1f.zst": 700}, 64<<20); from != 0 || to != 0 {
		t.Errorf("larger segments: from %d to %d", from, to)
	}
}

func TestPlacesInTheWAL(t *testing.T) {
	if n := timeline("0000002B.history"); n != 43 {
		t.Errorf("timeline %d", n)
	}
	if n := timeline("0000002B0000000800000020"); n != 43 {
		t.Errorf("timeline %d", n)
	}
	if n := lsn("8/20000148"); n != 0x820000148 {
		t.Errorf("place %X", n)
	}
	if timeline("") != 0 || lsn("") != 0 {
		t.Error("nothing is something")
	}
}
