package selfupdate

import (
	"errors"
	"log"
	"strings"
	"syscall"

	"github.com/pedramrj/dunvex/internal/util"
)

// ErrFull: the disk has no room for an update.
var ErrFull = errors.New("there is not enough room on the disk")

// spare is what an update leaves free on a disk: a database may live there, and
// one that cannot write any more goes down.
const spare = 100 << 20

// Disk says which disk a folder is on, also one that is still to come, and how
// many bytes are free there (ok false: nobody can tell). Tests have disks of
// their own.
var Disk = diskOf

// Room says whether there is room for what is going to be written, and some to
// spare (ErrFull). need has the bytes that go into each folder.
func Room(need map[string]int64) error {
	all, free := map[string]int64{}, map[string]int64{}
	for dir, n := range need {
		if disk, left, ok := Disk(dir); ok {
			all[disk] += n
			free[disk] = left
		}
	}
	for disk, n := range all {
		if free[disk] < n+spare {
			log.Printf("update: %s and %s to spare are needed on the disk, and %s is free", util.HumanBytes(n), util.HumanBytes(spare), util.HumanBytes(free[disk]))
			return ErrFull
		}
	}
	return nil
}

// Full is an error as people hear it: a full disk is ErrFull, whatever file it
// was found out with and whoever said so. The rest is for the log.
func Full(err error) error {
	if err == nil || errors.Is(err, ErrFull) || !errors.Is(err, syscall.ENOSPC) && !strings.Contains(strings.ToLower(err.Error()), "no space left on device") {
		return err
	}
	log.Printf("update: %v", err)
	return ErrFull
}
