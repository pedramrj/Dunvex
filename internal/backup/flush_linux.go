package backup

import (
	"os"

	"golang.org/x/sys/unix"
)

// flush waits until what was written to the file system of a folder is on the
// disk. For many files at once that is far quicker than file by file, and the
// panel is down meanwhile.
func flush(dir string) {
	if d, err := os.Open(dir); err == nil {
		unix.Syncfs(int(d.Fd()))
		d.Close()
	}
}
