package selfupdate

import (
	"path/filepath"
	"strconv"
	"syscall"
)

// diskOf counts as df does: what the disk keeps for root is of no use to a
// database.
func diskOf(dir string) (disk string, free int64, ok bool) {
	var at syscall.Stat_t
	for syscall.Stat(dir, &at) != nil {
		up := filepath.Dir(dir)
		if up == dir {
			return "", 0, false
		}
		dir = up
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil || fs.Blocks == 0 {
		return "", 0, false
	}
	return strconv.FormatUint(uint64(at.Dev), 10), int64(fs.Bavail) * int64(fs.Frsize), true
}
