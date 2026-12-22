package pglocal

import "syscall"

// freeRoom is how many bytes PostgreSQL can still write to the disk that a folder is on.
func freeRoom(dir string) (int64, bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil || fs.Blocks == 0 {
		return 0, false
	}
	return int64(fs.Bavail) * int64(fs.Frsize), true
}
