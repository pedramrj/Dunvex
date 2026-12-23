package pglocal

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// archiveServer is a PostgreSQL and a pgBackRest as the archive of the WAL sees them:
// stand-ins in sh, which keep to what the real ones do. A setting counts after a reload,
// archive_mode after a restart. The archiver runs its command for each segment that waits,
// the oldest first, and stops at one that fails; a checkpoint clears away what is archived.
// pgBackRest runs as postgres, and that one may read what is open to its group or to all.
type archiveServer struct {
	t   *testing.T
	dir string // did, auto/ (postgresql.auto.conf), now/ (the settings that count), data/, conf/, repo/
	c   Cluster
}

const archiveHead = `did() { echo "$*" >>$S/did; }
wrong() { [ -e $S/wrong-$1 ] || return 0; cat $S/wrong-$1; exit 41; }
reads() { case $(stat -c %a "$1") in *[4567]) ;; *[4567]?) [ -e $S/group ] ;; *) false ;; esac; }
archiver() {
	[ "$(cat $S/now/archive_mode)" = on ] || return 0
	for r in $S/data/pg_wal/archive_status/*.ready; do
		[ -e "$r" ] || return 0
		w=${r##*/}
		sh -c "$(sed "s#%p#$S/data/pg_wal/${w%.ready}#" $S/now/archive_command)" >/dev/null 2>&1 || return 0
		mv $r ${r%.ready}.done
	done
}
settings() { # what is not in the file has its default
	echo off >$S/now/archive_mode.file; : >$S/now/archive_command; echo 0 >$S/now/archive_timeout
	for f in $S/auto/*; do n=${f##*/}; [ $n != archive_mode ] || n=archive_mode.file; [ ! -e $f ] || cp $f $S/now/$n; done
	[ "$1" != restart ] || cp $S/now/archive_mode.file $S/now/archive_mode
	archiver
}
`

var archiveTools = map[string]string{
	"chown":         `:`,
	"chgrp":         `touch $S/group`,
	"systemctl":     `:`,
	"pg_lsclusters": `echo "17 main 5432 online postgres $S/data $S/log"`,
	"pg_ctlcluster": `did pg "$3"; [ "$3" != restart ] || settings restart`,
	"runuser":       `shift 3; [ "$1 $2" != "test -r" ] || { reads "${3%/*}" && reads "$3"; exit; }; exec "$@"`,
	"psql": `cat >$S/sql
while IFS= read -r l || [ -n "$l" ]; do case "$l" in
'ALTER SYSTEM SET '*) l=${l#ALTER SYSTEM SET }; v=${l#* = ?}; echo "${v%??}" >$S/auto/${l%% *} ;;
'ALTER SYSTEM RESET '*) l=${l#ALTER SYSTEM RESET }; rm -f $S/auto/${l%?} ;;
'SELECT pg_reload_conf();') settings ;;
'SHOW archive_command') [ "$(cat $S/now/archive_mode)" = on ] && cat $S/now/archive_command || echo '(disabled)' ;;
'SHOW '*) cat "$S/now/${l#SHOW }" 2>/dev/null || { echo 'unrecognized configuration parameter' >&2; exit 3; } ;;
CHECKPOINT*) for r in $S/data/pg_wal/archive_status/*.done; do w=${r##*/}; rm -f $r $S/data/pg_wal/${w%.done}; done ;;
esac; done <$S/sql
cat $S/sql >>$S/sqls`,
	"pgbackrest": `conf= type= cmd= path=
for a; do case "$a" in --config=*) conf=${a#*=} ;; --type=*) type=${a#*=} ;; --*) ;; *) [ -z "$cmd" ] && cmd=$a || path=$a ;; esac; done
case $cmd in info|repo-ls|archive-push) ;; *) did $cmd $type ;; esac
reads ${conf%/*} && reads $conf || { echo "ERROR: [041]: unable to open file '$conf' for read: [13] Permission denied"; exit 41; }
wrong $cmd
on() { [ "$(cat $S/now/archive_mode)" = on ] && grep -q pgbackrest $S/now/archive_command || { echo "ERROR: [087]: archive_mode must be enabled"; exit 87; }; }
case $cmd in
stanza-create) [ ! -e $S/repo/other ] || { echo 'ERROR: [028]: backup and archive info files exist but do not match the database'; exit 28; }
	mkdir -p $S/repo/archive/dunvex/17-1 ;;
stanza-upgrade) rm $S/repo/other; mkdir -p $S/repo/archive/dunvex/17-1 ;;
archive-push) [ -d $S/repo/archive/dunvex/17-1 ] || { echo 'ERROR: [103]: unable to find a valid repository'; exit 103; }
	n=${path##*/}; d=$S/repo/archive/dunvex/17-1/$(echo $n | cut -c1-16); mkdir -p $d; cp $path $d/$n-0a.zst ;;
check) on; n=$S/data/pg_wal/00000001000000000000F0$(printf %02X $(($(wc -l <$S/did) % 256)))
	echo wal >$n; touch $S/data/pg_wal/archive_status/${n##*/}.ready; archiver
	[ ! -e $S/data/pg_wal/archive_status/${n##*/}.ready ] || { echo "ERROR: [082]: WAL segment ${n##*/} was not archived before the 60000ms timeout"; exit 82; } ;;
backup) on; [ -s $S/backups ] || type=full; echo $type >>$S/backups; date +%s >>$S/backups ;;
info) printf '[{"archive":[{"database":{"id":1},"id":"17-1"}],"backup":['
	[ ! -s $S/backups ] || while read -r k && read -r at; do printf '%s{"database":{"id":1},"label":"%s","type":"%s","archive":{"start":"000000010000000000000001"},"timestamp":{"start":%s,"stop":%s}}' "$c" $at $k $at $at; c=,; done <$S/backups
	echo '],"status":{"code":0,"message":"ok"}}]' ;;
repo-ls) echo '{}' ;;
esac`,
}

func newArchiveServer(t *testing.T) *archiveServer {
	t.Helper()
	s := &archiveServer{t: t, dir: t.TempDir()}
	s.c = Cluster{Version: "17", Name: "main", Port: 5432, Data: s.path("data"), Online: true}
	for _, d := range []string{"bin", "auto", "now", "repo", "data/pg_wal/archive_status"} {
		os.MkdirAll(s.path(d), 0o755)
	}
	for name, body := range archiveTools {
		os.WriteFile(s.path("bin/"+name), []byte("#!/bin/sh\nS="+s.dir+"\n"+archiveHead+body+"\n"), 0o755)
	}
	for f, v := range map[string]string{"did": "", "sqls": "", "backups": "", "now/archive_mode": "off", "now/archive_command": "", "now/wal_level": "replica", "now/max_wal_senders": "10"} {
		s.put(f, v)
	}
	t.Setenv("PATH", s.path("bin")+":"+os.Getenv("PATH"))
	conf, repo, logs := ConfDir, RepoDir, LogDir
	ConfDir, RepoDir, LogDir = s.path("conf"), s.path("repo"), s.path("log")
	t.Cleanup(func() { ConfDir, RepoDir, LogDir = conf, repo, logs })
	return s
}

func (s *archiveServer) path(f string) string { return filepath.Join(s.dir, f) }

func (s *archiveServer) put(f, content string) {
	s.t.Helper()
	if err := os.WriteFile(s.path(f), []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *archiveServer) read(f string) string {
	b, _ := os.ReadFile(s.path(f))
	return strings.TrimSpace(string(b))
}

// did is what was done on the server, in order (and forgets it).
func (s *archiveServer) did() string {
	did := strings.ReplaceAll(s.read("did"), "\n", ", ")
	s.put("did", "")
	return did
}

// waits puts segments there that wait for their archiving, for so long already.
func (s *archiveServer) waits(n int, size int64, ago time.Duration) {
	s.t.Helper()
	for i := range n {
		seg, at := fmt.Sprintf("0000000100000000000000%02X", i+1), time.Now().Add(-ago)
		s.put("data/pg_wal/"+seg, "")
		s.put("data/pg_wal/archive_status/"+seg+".ready", "")
		if err := os.Truncate(s.path("data/pg_wal/"+seg), size); err != nil {
			s.t.Fatal(err)
		}
		os.Chtimes(s.path("data/pg_wal/archive_status/"+seg+".ready"), at, at)
	}
}

func (s *archiveServer) waiting() int {
	l, _ := filepath.Glob(s.path("data/pg_wal/archive_status/*.ready"))
	return len(l)
}

// on has the set-up done, with a backup.
func (s *archiveServer) on() {
	s.t.Helper()
	if err := s.c.EnablePITR(io.Discard); err != nil {
		s.t.Fatal(err)
	}
	if did := s.did(); did != "stanza-create, pg restart, check, backup diff" {
		s.t.Fatalf("the set-up did: %s", did)
	}
}

// masked runs f as a shell with that umask would.
func masked(mask int, f func()) {
	defer syscall.Umask(syscall.Umask(mask))
	f()
}

func mode(t *testing.T, f string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// The shell of the one who installs may keep new files to their owner. pgBackRest runs as
// PostgreSQL's user, and has to read its config all the same: v1.46 left it closed there, and
// the archive never began.
func TestTheArchiveIsOpenToPostgreSQL(t *testing.T) {
	for _, mask := range []int{0o022, 0o027, 0o077} {
		t.Run(fmt.Sprintf("%03o", mask), func(t *testing.T) {
			s := newArchiveServer(t)
			for _, what := range []string{"new", "closed by an earlier one"} {
				var err error
				masked(mask, func() { err = s.c.WritePITRConf() })
				if err != nil {
					t.Fatal(err)
				}
				if dir, conf := mode(t, ConfDir), mode(t, ConfPath(s.c)); dir != 0o755 || conf != 0o644 {
					t.Errorf("%s: the folder is %o and the config %o", what, dir, conf)
				}
				os.Chmod(ConfPath(s.c), 0o600)
				os.Chmod(ConfDir, 0o700)
			}
		})
	}
}

// apt checks a signature as a user of its own, who has to read the key.
func TestADownloadedKeyIsOpenToAll(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "key") }))
	defer web.Close()
	key := filepath.Join(t.TempDir(), "key.asc")
	for _, what := range []string{"new", "closed by an earlier one"} {
		var err error
		masked(0o077, func() { err = download(web.URL, key) })
		if err != nil {
			t.Fatal(err)
		}
		if m := mode(t, key); m != 0o644 {
			t.Errorf("%s: %o", what, m)
		}
		os.Chmod(key, 0o600)
	}
}

// PostgreSQL keeps each segment of its WAL until it is archived. So a set-up that fails must
// not leave archiving on: the disk would be full some days later, and PostgreSQL down.
func TestASetUpThatFailsLeavesNoArchive(t *testing.T) {
	for _, c := range []struct{ wrong, did string }{
		{"stanza-create", "stanza-create"}, // before PostgreSQL is touched at all
		{"check", "stanza-create, pg restart, check"},
		{"backup", "stanza-create, pg restart, check, backup diff"},
	} {
		t.Run(c.wrong, func(t *testing.T) {
			s := newArchiveServer(t)
			s.put("wrong-"+c.wrong, "ERROR: [041]: something is wrong\n")
			err := s.c.EnablePITR(io.Discard)
			if err == nil || !strings.Contains(err.Error(), "something is wrong") {
				t.Errorf("it says: %v", err)
			}
			if did := s.did(); did != c.did {
				t.Errorf("it did %s, want %s", did, c.did)
			}
			if s.c.PITREnabled() {
				t.Error("it passes for set up")
			}
			s.waits(3, 1, 0)
			s.c.PSQL("postgres", "SELECT pg_reload_conf();\n")
			if n := s.waiting(); n > 0 && s.read("now/archive_mode") == "on" {
				t.Errorf("%d segments wait for an archive that does not work", n)
			}
			if m := s.read("auto/archive_mode"); m == "on" {
				t.Error("archiving is on again at the next start of PostgreSQL")
			}
			// the cause is gone: the same command does it
			os.Remove(s.path("wrong-" + c.wrong))
			if err := s.c.EnablePITR(io.Discard); err != nil || !s.c.PITREnabled() || s.read("auto/archive_mode") != "on" {
				t.Errorf("again: %v, on: %v, archive_mode %q", err, s.c.PITREnabled(), s.read("auto/archive_mode"))
			}
		})
	}
}

// Asked for again where it works: a failure then leaves the archive as it was, with what it has.
func TestAnArchiveThatWorksIsNotGivenUp(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	if err := s.c.EnablePITR(io.Discard); err != nil || s.did() != "stanza-create, check" {
		t.Errorf("again: %v, it did %s", err, s.did())
	}
	s.put("wrong-check", "ERROR: [082]: too slow\n")
	if err := s.c.EnablePITR(io.Discard); err == nil {
		t.Error("the check failed, and nobody says so")
	}
	if cmd := s.read("now/archive_command"); cmd != s.c.archiveCommand() || !s.c.PITREnabled() {
		t.Errorf("the archive is given up: %q", cmd)
	}
}

// docs/DATABASE.md: a PostgreSQL that is there already keeps its settings.
func TestSomebodyElsesArchiveStays(t *testing.T) {
	for name, set := range map[string]string{"archive_command": "aws s3 cp %p s3://wal/%f --secret KEY", "archive_library": "basic_archive"} {
		t.Run(name, func(t *testing.T) {
			s := newArchiveServer(t)
			s.put("now/archive_mode", "on")
			s.put("now/"+name, set+"\n")
			err := s.c.EnablePITR(io.Discard)
			if err == nil || strings.Contains(err.Error(), "KEY") {
				t.Errorf("it says: %v", err)
			}
			if sql := s.read("sqls"); strings.Contains(sql, "ALTER") || s.did() != "" || s.c.PITREnabled() {
				t.Errorf("it was changed: %s", sql)
			}
		})
	}
}

// PostgreSQL was set up anew, and the archive of the one before is still there: pgBackRest
// takes the new database into it, and drops the old backups as new ones come.
func TestTheArchiveOfTheDatabaseBefore(t *testing.T) {
	s := newArchiveServer(t)
	s.put("repo/other", "")
	if err := s.c.EnablePITR(io.Discard); err != nil {
		t.Fatal(err)
	}
	if did := s.did(); did != "stanza-create, stanza-upgrade, pg restart, check, backup diff" {
		t.Errorf("it did %s", did)
	}
}

// Its backups lead to nothing that this database was.
func TestBackupsOfTheDatabaseBefore(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	b := func(db, at int) string {
		return fmt.Sprintf(`{"database":{"id":%d},"label":"%d","type":"full","archive":{"start":"000000010000000000000001"},"timestamp":{"start":%d,"stop":%d}}`, db, at, at, at)
	}
	s.put("bin/pgbackrest", "#!/bin/sh\necho '"+`[{"archive":[{"database":{"id":1},"id":"16-1"},{"database":{"id":2},"id":"17-2"}],"backup":[`+b(1, 100)+","+b(2, 200)+`],"db":[{"id":1},{"id":2}],"status":{"code":0,"message":"ok"}}]`+"'\n")
	info, err := s.c.PITRInfo()
	if err != nil || len(info.Backups) != 1 || info.Backups[0].Label != "200" || info.From != 200 || info.wal != "archive/dunvex/17-2" {
		t.Errorf("%+v %v", info, err)
	}
}

// archive_mode counts at PostgreSQL's next start. Where it was switched off and PostgreSQL has
// not started since, it still says "on", and the next start would end the archive.
func TestTheArchiveOutlivesARestart(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	if err := s.c.DisablePITR(); err != nil {
		t.Fatal(err)
	}
	if err := s.c.EnablePITR(io.Discard); err != nil {
		t.Fatal(err)
	}
	s.c.Ctl("restart")
	if on := s.read("now/archive_mode"); on != "on" {
		t.Errorf("after a restart archive_mode is %q", on)
	}
}
