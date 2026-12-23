package pglocal

// The archive of the WAL, and the disk. PostgreSQL keeps each segment of its WAL until
// archive_command has taken it, and it tries for ever: an archive that does not work fills
// the disk, and then PostgreSQL goes down and does not start any more. So archiving is on
// only where it works.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// paused is what PostgreSQL runs while the archive does not work: it keeps no WAL for it.
const paused = "/bin/true # Dunvex: paused"

// pace is how often something that PostgreSQL does by itself is looked at (a test does not
// wait that long).
var pace = time.Second

// archives says whether PostgreSQL gives its WAL to the archive of Dunvex.
func (c Cluster) archives() bool {
	return strings.Contains(c.Setting("archive_command"), "--config="+ConfPath(c)+" ")
}

// anothers says whether PostgreSQL archives its WAL in a way that somebody else has set up.
func (c Cluster) anothers() bool {
	if on := c.Setting("archive_mode"); on == "" || on == "off" {
		return false
	}
	cmd := c.Setting("archive_command")
	return c.Setting("archive_library") != "" || cmd != "" && !strings.HasPrefix(cmd, "/bin/true") && !c.archives()
}

// readable has PostgreSQL's user read pgBackRest's config, as he runs it: v1.46 and older left
// it closed where the shell that set it up keeps new files to their owner. It may hold the
// key of a bucket by now: so it is opened to him, not to everybody.
func (c Cluster) readable() error {
	may := func() error { return AsPostgres("test", "-r", ConfPath(c)).Run() }
	if may() == nil {
		return nil
	}
	exec.Command("chgrp", "postgres", ConfPath(c)).Run()
	os.Chmod(ConfDir, 0o755)
	os.Chmod(ConfPath(c), 0o640)
	if err := may(); err != nil {
		return fmt.Errorf("PostgreSQL's user cannot read %s", ConfPath(c))
	}
	return nil
}

// stanza has pgBackRest take the database into its archive.
func (c Cluster) stanza() error {
	out, err := c.pgbackrest("stanza-create")
	if err != nil && strings.Contains(string(out), "[028]") {
		// The archive there is that of another database: PostgreSQL was set up anew, or has a
		// new version. pgBackRest drops the old backups as new ones come.
		out, err = c.pgbackrest("stanza-upgrade")
	}
	if err != nil && !strings.Contains(string(out), "already exists") {
		return err
	}
	return nil
}

// kept says whether there is a good backup, for which the WAL is worth keeping.
func (c Cluster) kept() bool {
	info, err := c.PITRInfo()
	return err != nil || info.From > 0 // nobody can tell: then rather too much of it
}

// waits is the WAL that waits for its archiving: how much, and since when.
func (c Cluster) waits() (segments int, size int64, since time.Time) {
	dir := filepath.Join(c.Data, "pg_wal")
	ready, _ := filepath.Glob(filepath.Join(dir, "archive_status", strings.Repeat("?", 24)+".ready"))
	for _, f := range ready {
		at, gone := os.Stat(f)
		seg, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(filepath.Base(f), ".ready")))
		if gone != nil || err != nil {
			continue
		}
		segments, size = segments+1, size+seg.Size()
		if t := at.ModTime(); since.IsZero() || t.Before(since) {
			since = t
		}
	}
	return segments, size, since
}

// drained waits until the archive has all the WAL that waits, as long as that goes on.
// PostgreSQL tries again within a minute where it has failed.
func (c Cluster) drained() bool {
	least, _, _ := c.waits()
	for left := 90; least > 0 && left > 0; left-- {
		time.Sleep(pace)
		if n, _, _ := c.waits(); n < least {
			least, left = n, 90
		}
	}
	return least == 0
}

// start turns archiving on (PostgreSQL restarts when it was off), checks that the WAL arrives,
// and takes the backup that a restore starts from. When something fails, PostgreSQL keeps no
// WAL for the archive, unless it archived until now, for backups that are there.
func (c *Cluster) start(out io.Writer) (err error) {
	if err := c.readable(); err != nil {
		return err
	}
	on, kept := c.archives(), c.kept()
	defer func() {
		if err != nil && !(on && kept) && c.archives() {
			c.letGo()
		}
	}()
	if err := c.stanza(); err != nil {
		return err
	}
	if on && !kept {
		c.letGo() // no restore needs it, and the check would wait behind it
	}
	restart, err := c.archiving()
	if err != nil {
		return fmt.Errorf("WAL archiving: %w", err)
	}
	if restart {
		fmt.Fprintf(out, "  restarting PostgreSQL %s for WAL archiving ...\n", c)
		if err := c.Ctl("restart"); err != nil {
			return err
		}
		if err := c.WaitReady(false, time.Minute); err != nil {
			return err
		}
	}
	c.drained()
	if err := c.CheckArchive(); err != nil {
		return err
	}
	if on && kept {
		return nil
	}
	if !kept {
		fmt.Fprintln(out, "  the first full backup ...")
	}
	return c.Backup("diff") // where there is no full one, pgBackRest takes that
}

// letGo has PostgreSQL keep no WAL for the archive any more, until start: the database loses
// nothing by that, and the archive what waited for it.
func (c Cluster) letGo() error {
	if err := c.PSQL("postgres", alterSystem("archive_command", paused)+"SELECT pg_reload_conf();\n"); err != nil {
		return err
	}
	if !c.drained() {
		return errors.New("PostgreSQL does not let go of the WAL that waits: its log says why")
	}
	return c.PSQL("postgres", "CHECKPOINT;\n") // that clears it away
}

// off ends the archiving. PostgreSQL turns archive_mode off at its next start: until then a
// command that keeps nothing.
func (c Cluster) off() error {
	if err := c.PSQL("postgres", alterSystem("archive_command", "/bin/true", "archive_mode", "off")+
		"ALTER SYSTEM RESET archive_timeout;\nSELECT pg_reload_conf();\n"); err != nil {
		return fmt.Errorf("WAL archiving: %w", err)
	}
	return nil
}
