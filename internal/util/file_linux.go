package util

import (
	"os"

	"golang.org/x/sys/unix"
)

// Flush waits until what was written to the file system of a folder is on the
// disk. For many files at once that is far quicker than file by file, and the
// panel is down meanwhile.
func Flush(dir string) {
	if d, err := os.Open(dir); err == nil {
		unix.Syncfs(int(d.Fd()))
		d.Close()
	}
}

// LockFile waits for the lock of a file (made when it is not there) and takes
// it. Closing the file gives it back; a process it was handed to keeps it too,
// and one that is killed holds nothing any more.
func LockFile(p string) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		if err = unix.Flock(int(f.Fd()), unix.LOCK_EX); err != unix.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
