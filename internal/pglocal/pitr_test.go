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
