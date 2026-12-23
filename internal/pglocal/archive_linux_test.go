package pglocal

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
		mv $r ${r%.ready}.done; date +%s >$S/now/archived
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
	"chown":         `rm -f $S/repo/closed`,
	"chgrp":         `touch $S/group`,
	"systemctl":     `:`,
	"apt-get":       `touch $S/apt; echo "E: Unable to locate package" >&2; exit 100`,
	"pg_lsclusters": `echo "17 main 5432 online postgres $S/data $S/log"`,
	"pg_ctlcluster": `did pg "$3"; case $3 in restart) wrong restart >&2; settings restart ;; promote) echo f >$S/now/recovery; archiver ;; esac`,
	"runuser":       `shift 3; [ "$1 $2" != "test -r" ] || { reads "${3%/*}" && reads "$3"; exit; }; exec "$@"`,
	"psql": `cat >$S/sql; [ ! -e $S/down ] || { echo 'connection refused' >&2; exit 2; }
while IFS= read -r l || [ -n "$l" ]; do case "$l" in
'ALTER SYSTEM SET '*) l=${l#ALTER SYSTEM SET }; v=${l#* = ?}; echo "${v%??}" >$S/auto/${l%% *} ;;
'ALTER SYSTEM RESET '*) l=${l#ALTER SYSTEM RESET }; rm -f $S/auto/${l%?} ;;
'SELECT pg_reload_conf();') settings ;;
*pg_postmaster_start_time*) echo "$(cat $S/now/recovery)|$(cat $S/now/started)|$(cat $S/now/archived)|$([ "$(cat $S/now/archive_mode)" = on ] && cat $S/now/archive_command || echo '(disabled)')" ;;
*pg_is_in_recovery*) cat $S/now/recovery ;;
*pg_database_size*) cat $S/now/size ;;
'SHOW archive_command') [ "$(cat $S/now/archive_mode)" = on ] && cat $S/now/archive_command || echo '(disabled)' ;;
'SHOW '*) cat "$S/now/${l#SHOW }" 2>/dev/null || { echo 'unrecognized configuration parameter' >&2; exit 3; } ;;
CHECKPOINT*) for r in $S/data/pg_wal/archive_status/*.done; do w=${r##*/}; rm -f $r $S/data/pg_wal/${w%.done}; done ;;
esac; done <$S/sql
cat $S/sql >>$S/sqls; for f in $S/auto/*; do [ ! -e $f ] || echo "${f##*/} = '$(cat $f)'"; done >$S/data/postgresql.auto.conf`,
	"pgbackrest": `conf= type= cmd= path= c= db=$(cat $S/repo/db)
for a; do case "$a" in --config=*) conf=${a#*=} ;; --type=*) type=${a#*=} ;; --*) ;; *) [ -z "$cmd" ] && cmd=$a || path=$a ;; esac; done
case $cmd in info|repo-ls|repo-get|archive-push) ;; *) did $cmd $type ;; esac
reads ${conf%/*} && reads $conf || { echo "ERROR: [041]: unable to open file '$conf' for read: [13] Permission denied"; exit 41; }
wrong $cmd
[ $cmd = info ] || [ ! -e $S/repo/closed ] || { echo "ERROR: [041]: unable to open file '$S/repo/archive' for write: [13] Permission denied"; exit 41; }
on() { [ "$(cat $S/now/archive_mode)" = on ] && grep -q pgbackrest $S/now/archive_command || { echo "ERROR: [087]: archive_mode must be enabled"; exit 87; }; }
case $cmd in
stanza-create) [ ! -e $S/repo/other ] || { echo 'ERROR: [028]: backup and archive info files exist but do not match the database'; exit 28; }
	mkdir -p $S/repo/archive/dunvex/17-$db ;;
stanza-upgrade) rm $S/repo/other; db=$((db + 1)); echo $db >$S/repo/db; mkdir -p $S/repo/archive/dunvex/17-$db ;;
archive-push) [ ! -e $S/repo/other ] || { echo 'ERROR: [044]: PostgreSQL version 17, system-id 2 do not match stanza version 17, system-id 1'; exit 44; }
	[ -d $S/repo/archive/dunvex/17-$db ] || { echo 'ERROR: [103]: unable to find a valid repository'; exit 103; }
	n=${path##*/}; d=$S/repo/archive/dunvex/17-$db/$(echo $n | cut -c1-16); mkdir -p $d; cp $path $d/$n-0a.zst ;;
check) on; n=$S/data/pg_wal/00000001000000000000F0$(printf %02X $(($(wc -l <$S/did) % 256)))
	echo wal >$n; touch $S/data/pg_wal/archive_status/${n##*/}.ready; archiver
	[ ! -e $S/data/pg_wal/archive_status/${n##*/}.ready ] || { echo "ERROR: [082]: WAL segment ${n##*/} was not archived before the 60000ms timeout"; exit 82; } ;;
backup) on; grep -q " $db\$" $S/backups || type=full; echo $type $(date +%s) $db >>$S/backups ;;
info) printf '[{"archive":['; for i in $(seq $db); do printf '%s{"database":{"id":%s},"id":"17-%s"}' "$c" $i $i; c=,; done; printf '],"backup":['; c=
	while read -r k at i; do printf '%s{"database":{"id":%s},"label":"%s","type":"%s","archive":{"start":"000000010000000000000001"},"timestamp":{"start":%s,"stop":%s}}' "$c" $i $at $k $at $at; c=,; done <$S/backups
	echo '],"status":{"code":0,"message":"ok"}}]' ;;
repo-get) cat $S/repo/$path ;;
repo-ls) printf '{".":{"type":"path"}'
	for f in $S/repo/$path/*; do if [ -d "$f" ]; then printf ',"%s":{"type":"path"}' ${f##*/}; elif [ -e "$f" ]; then printf ',"%s":{"type":"file","time":%s}' ${f##*/} $(stat -c %Y "$f"); fi; done
	echo '}' ;;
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
	for f, v := range map[string]string{"did": "", "sqls": "", "backups": "", "repo/db": "1", "now/archive_mode": "off", "now/archive_command": "", "now/wal_level": "replica", "now/max_wal_senders": "10",
		"now/recovery": "f", "now/started": "1000", "now/archived": "0", "now/size": "1000"} {
		s.put(f, v)
	}
	t.Setenv("PATH", s.path("bin")+":"+os.Getenv("PATH"))
	conf, repo, logs, was := ConfDir, RepoDir, LogDir, pace
	ConfDir, RepoDir, LogDir, pace = s.path("conf"), s.path("repo"), s.path("log"), time.Millisecond
	t.Cleanup(func() { ConfDir, RepoDir, LogDir, pace = conf, repo, logs, was })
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

// other has the archive be that of another database, with a backup.
func (s *archiveServer) other() {
	s.put("repo/other", "")
	if s.read("backups") == "" {
		s.put("backups", "full 100 1\n")
	}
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
// not leave that on: the disk would be full some days later, and PostgreSQL down. What fails
// before PostgreSQL knows of it leaves nothing behind; after that the panel tries again.
func TestASetUpThatFailsLeavesNoArchive(t *testing.T) {
	for _, c := range []struct {
		wrong, did string
		again      string // what the panel does when the cause is gone
	}{
		{"stanza-create", "stanza-create", ""},
		{"restart", "stanza-create, pg restart", "stanza-create, check, backup diff"},
		{"check", "stanza-create, pg restart, check", "stanza-create, check, backup diff"},
		{"backup", "stanza-create, pg restart, check, backup diff", "stanza-create, check, backup diff"},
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
			if s.c.PITRSetUp() != (c.again != "") || c.again == "" && strings.Contains(s.read("sqls"), "ALTER") {
				t.Errorf("it passes for set up: %v; PostgreSQL was told %s", s.c.PITRSetUp(), s.read("sqls"))
			}
			os.Remove(s.path("wrong-" + c.wrong))
			s.waits(3, 1, 0)
			s.c.Ctl("restart") // at the latest from here on PostgreSQL does what it was told
			if n := s.waiting(); n > 0 && s.read("now/archive_mode") == "on" {
				t.Errorf("%d segments wait for an archive that does not work", n)
			}
			s.did()
			if a := new(Watch).Look(s.c, time.Now()); a.Begun != (c.again != "") || s.did() != c.again {
				t.Errorf("the panel does not try it again: %+v", a)
			}
			if err := s.c.EnablePITR(io.Discard); err != nil || !s.c.PITREnabled() || s.read("auto/archive_mode") != "on" {
				t.Errorf("asked for again: %v, on: %v, archive_mode %q", err, s.c.PITREnabled(), s.read("auto/archive_mode"))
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
			os.Remove(s.path("bin/pgbackrest"))
			err := s.c.EnablePITR(io.Discard)
			if err == nil || strings.Contains(err.Error(), "KEY") {
				t.Errorf("it says: %v", err)
			}
			if sql := s.read("sqls"); strings.Contains(sql, "ALTER") || s.did() != "" || s.c.PITRSetUp() || exists(s.path("apt")) {
				t.Errorf("it was changed: %s", sql)
			}
		})
	}
}

// A restore by hand leaves pgBackRest's restore_command in PostgreSQL's settings: that is no archive.
func TestARestoreByHandIsNoArchive(t *testing.T) {
	s := newArchiveServer(t)
	s.put("data/postgresql.auto.conf", "restore_command = 'pgbackrest --config="+ConfPath(s.c)+" --stanza=dunvex archive-get %f \"%p\"'\n")
	if s.c.PITRSetUp() {
		t.Error("it passes for an archive that is set up")
	}
}

// An owner may have an archive of their own since then, also with a pgBackRest of their own, whose
// config is in the same place. To turn ours off leaves that alone, and so does the panel's watch.
func TestSomebodyElsesArchiveIsNotTurnedOff(t *testing.T) {
	const theirs = "[global]\nrepo1-path=/backup\nrepo1-cipher-pass=KEY\n\n[main]\npg1-path=/data\n"
	for name, c := range map[string]struct{ conf, command string }{
		"beside the config of Dunvex":                {"", "wal-g wal-push %p"},
		"with a pgBackRest of their own":             {theirs, "wal-g wal-push %p"},
		"with a pgBackRest that is told that config": {theirs, "pgbackrest --config=CONF --stanza=main archive-push %p"},
	} {
		t.Run(name, func(t *testing.T) {
			s, conf := newArchiveServer(t), c.conf
			s.on()
			if conf != "" {
				os.WriteFile(ConfPath(s.c), []byte(conf), 0o640)
			}
			command := strings.Replace(c.command, "CONF", ConfPath(s.c), 1)
			for _, d := range []string{"auto", "now"} {
				s.put(d+"/archive_command", command)
			}
			s.c.PSQL("postgres", "SELECT 1;\n")
			s.did()
			stays := func(what string) {
				t.Helper()
				if cmd, on := s.read("now/archive_command"), s.read("auto/archive_mode"); cmd != command || on != "on" {
					t.Errorf("%s: PostgreSQL archives with %q, and from its next start on: %s", what, cmd, on)
				}
				if b, _ := os.ReadFile(ConfPath(s.c)); conf != "" && string(b) != conf {
					t.Errorf("%s: their config says\n%s", what, b)
				}
			}
			s.waits(2, huge, time.Hour) // it does not get through, and the disk is filling: that is theirs to see to
			s.put("now/archived", "0")
			if a := new(Watch).Look(s.c, time.Now()); conf == "" && a.State != "others" || conf != "" && a.State != "" || s.waiting() != 2 || s.did() != "" {
				t.Errorf("the archive: %+v, %d wait", a, s.waiting())
			}
			stays("looked at")
			if err := s.c.EnablePITR(io.Discard); err == nil {
				t.Error("turned on: nobody says why not")
			}
			stays("turned on")
			if conf != "" && (s.c.PITRSetUp() || s.c.PITREnabled()) {
				t.Error("their pgBackRest passes for that of Dunvex")
			}
			if _, err := s.c.DisablePITR(); err == nil || !strings.Contains(err.Error(), "in a way of its own") {
				t.Errorf("turned off: %v", err)
			}
			stays("turned off")
			if err := s.c.DropPITR(); err != nil || exists(s.path("repo/archive/dunvex")) || conf == "" && exists(ConfPath(s.c)) {
				t.Errorf("dropped: %v, and the archive of Dunvex is there: %v", err, exists(s.path("repo/archive/dunvex")))
			}
			stays("dropped")
		})
	}
}

// Turned off, a config that the owner has changed is not lost: the key without which nobody can
// read the backups may be in no other place. Turned on again, it is that one.
func TestTurnedOffTheConfigOfTheOwnerIsKept(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	if kept, err := s.c.DisablePITR(); kept != "" || err != nil || exists(ConfPath(s.c)) || s.c.PITRSetUp() {
		t.Errorf("one that nobody has changed: %q, %v", kept, err)
	}
	if err := s.c.EnablePITR(io.Discard); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(ConfPath(s.c))
	mine := strings.Replace(string(b), "repo1-retention-full=2", "repo1-retention-full=9\nrepo1-cipher-pass=KEY", 1)
	os.WriteFile(ConfPath(s.c), []byte(mine), 0o640)
	aside := func(what string) {
		t.Helper()
		if b, _ := os.ReadFile(ConfPath(s.c) + ".off"); string(b) != mine || exists(ConfPath(s.c)) || s.c.PITRSetUp() {
			t.Errorf("%s: aside is %q, and it passes for set up: %v", what, b, s.c.PITRSetUp())
		}
	}
	if kept, err := s.c.DisablePITR(); err != nil || kept != ConfPath(s.c)+".off" {
		t.Errorf("turned off: %q, %v", kept, err)
	}
	aside("turned off")
	s.c.Ctl("restart")
	s.put("wrong-stanza-create", "ERROR: [041]: something is wrong\n")
	if err := s.c.EnablePITR(io.Discard); err == nil {
		t.Error("the set-up failed, and nobody says so")
	}
	aside("after a set-up that failed")
	os.Remove(s.path("wrong-stanza-create"))
	if err := s.c.EnablePITR(io.Discard); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ConfPath(s.c)); string(b) != mine || exists(ConfPath(s.c)+".off") {
		t.Errorf("turned on again it says\n%s", b)
	}
}

// PostgreSQL was set up anew, and the archive of the one before is still there: pgBackRest
// takes the new database into it, and drops the old backups as new ones come.
func TestTheArchiveOfTheDatabaseBefore(t *testing.T) {
	s := newArchiveServer(t)
	s.other()
	if err := s.c.EnablePITR(io.Discard); err != nil {
		t.Fatal(err)
	}
	if did := s.did(); did != "stanza-create, stanza-upgrade, pg restart, check, backup diff" {
		t.Errorf("it did %s", did)
	}
	// archiving was on all the time (pg_upgradecluster takes the settings along)
	for what, begin := range map[string]func(){
		"asked for": func() {
			if err := s.c.EnablePITR(io.Discard); err != nil {
				t.Error(err)
			}
		},
		"by itself": func() {
			s.put("now/archived", "0")
			if a := new(Watch).Look(s.c, time.Now()); a.State != "on" || !a.Begun {
				t.Errorf("%+v", a)
			}
		},
	} {
		s.did()
		s.other()
		s.waits(3, 1, time.Hour)
		begin()
		if did := s.did(); !strings.HasPrefix(did, "stanza-create, stanza-upgrade, ") || !strings.HasSuffix(did, "check, backup diff") || s.waiting() != 0 {
			t.Errorf("%s: it did %s, %d wait", what, did, s.waiting())
		}
		if !s.c.kept() {
			t.Errorf("%s: this database has no backup", what)
		}
	}
}

// The archive is in a bucket, or on another server: the database that it belongs to may be one that is still
// at work, where somebody took its config along to a new server. Taken over, that one could not archive any
// more, and its backups would go. So its owner has to say it.
func TestTheArchiveOfAnotherServer(t *testing.T) {
	for what, option := range map[string]string{"a bucket": "repo1-type=s3", "another server": "repo1-host=10.0.0.9", "another folder": "repo1-path=/mnt/nas", "a second one": "repo2-path=/mnt/nas"} {
		s := newArchiveServer(t)
		theirs := func() {
			if err := s.c.WritePITRConf(); err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(ConfPath(s.c))
			b = regexp.MustCompile("(?m)^repo1-path=.*$").ReplaceAll(b, []byte("$0\n"+option))
			if strings.HasPrefix(option, "repo1-path") {
				b = bytes.Replace(b, []byte("repo1-path="+s.path("repo")+"\n"), nil, 1)
			}
			os.WriteFile(ConfPath(s.c), b, 0o644)
			s.other()
		}
		theirs()
		err := s.c.EnablePITR(io.Discard)
		if err == nil || !strings.Contains(err.Error(), "stanza-upgrade") || !strings.Contains(err.Error(), "repo1-path") || !strings.Contains(err.Error(), ConfPath(s.c)) {
			t.Errorf("%s: %v", what, err)
		}
		if did := s.did(); did != "stanza-create" || s.c.archives() {
			t.Errorf("%s: it did %s, and PostgreSQL archives: %v", what, did, s.c.archives())
		}
		os.Remove(s.path("repo/other"))
		s.put("backups", "")
		os.Remove(ConfPath(s.c))
		s.on()
		theirs()
		s.waits(3, 1, time.Hour)
		s.put("now/archived", "0")
		if a := new(Watch).Look(s.c, time.Now()); a.State != "fails" || !strings.Contains(a.Why, "stanza-upgrade") || s.did() != "stanza-create" || s.waiting() != 3 {
			t.Errorf("%s, by itself: %+v, %d wait", what, a, s.waiting())
		}
	}
}

// A server that follows another one has an archive of its own as soon as it takes its place.
// What waits for one that does not work would fill the disk here too.
func TestAStandbyTakesThePlace(t *testing.T) {
	for _, c := range []struct {
		what string
		prep func(s *archiveServer)
		did  string
		on   bool
	}{
		{"for the first time", func(*archiveServer) {}, "stanza-create, check, backup diff", true},
		{"with the archive of the database that was here before", (*archiveServer).other, "stanza-create, stanza-upgrade, check, backup diff", true},
		{"as it had it once: the archive lacks what came in between", func(s *archiveServer) {
			os.MkdirAll(s.path("repo/archive/dunvex/17-1"), 0o755)
			s.put("backups", "full 100 1\n")
		}, "stanza-create, check, backup diff", true},
		{"and the archive does not work", func(s *archiveServer) { s.put("wrong-check", "ERROR: [082]: too slow\n") }, "stanza-create, check", false},
		{"and pgBackRest is gone", func(s *archiveServer) { os.Remove(s.path("bin/pgbackrest")) }, "", false},
	} {
		t.Run(c.what, func(t *testing.T) {
			s := newArchiveServer(t)
			if err := s.c.WritePITRConf(); err != nil { // as StandbyJoin leaves it
				t.Fatal(err)
			}
			for _, d := range []string{"auto", "now"} {
				s.put(d+"/archive_mode", "on")
				s.put(d+"/archive_command", s.c.archiveCommand())
			}
			s.put("now/recovery", "t")
			c.prep(s)
			if Command("pgbackrest") != "" && !exists(s.path("bin/pgbackrest")) {
				t.Skip("pgBackRest is installed here")
			}
			if err := s.c.Promote(io.Discard); err != nil {
				t.Fatal(err)
			}
			if did := s.did(); did != strings.TrimSuffix("pg promote, "+c.did, ", ") {
				t.Errorf("it did %s", did)
			}
			s.waits(3, 1, 0)
			s.c.PSQL("postgres", "SELECT pg_reload_conf();\n")
			if s.waiting() > 0 || s.c.archives() != c.on || s.c.Paused() == c.on || s.read("auto/archive_mode") != "on" {
				t.Errorf("%d wait for %q, archive_mode %q", s.waiting(), s.read("now/archive_command"), s.read("auto/archive_mode"))
			}
		})
	}
}

func TestSlotKeeps(t *testing.T) {
	for _, c := range []struct {
		free  int64
		known bool
		want  string
	}{{0, false, "8192MB"}, {100 << 30, true, "8192MB"}, {10 << 30, true, "5120MB"}, {0, true, "64MB"}} {
		if got := slotKeeps(c.free, c.known); got != c.want {
			t.Errorf("%d (%v): %s, want %s", c.free, c.known, got, c.want)
		}
	}
}

// A slot has PostgreSQL keep the WAL for a server that may never come: there is none before
// all the rest is right.
func TestAStandbySetUpThatFailsKeepsNoWAL(t *testing.T) {
	for _, c := range []struct{ what, name, value, wrong string }{
		{"it is right", "ssl", "on", ""},
		{"without TLS", "ssl", "off", "TLS"},
		{"without pg_hba.conf", "hba_file", "/nowhere/pg_hba.conf", "pg_hba.conf"},
		{"with a PostgreSQL that has no limit for a slot", "max_slot_wal_keep_size", "", "13"},
	} {
		t.Run(c.what, func(t *testing.T) {
			s := newArchiveServer(t)
			s.put("pg_hba.conf", "local all all peer\n")
			for n, v := range map[string]string{"ssl": "on", "hba_file": s.path("pg_hba.conf"), "listen_addresses": "*",
				"password_encryption": "scram-sha-256", "max_slot_wal_keep_size": "-1", c.name: c.value} {
				s.put("now/"+n, v)
			}
			if c.value == "" {
				os.Remove(s.path("now/" + c.name))
			}
			_, err := s.c.StandbySetup("203.0.113.9", "203.0.113.4", "dunvex", io.Discard)
			slot := strings.Contains(s.read("sqls"), "pg_create_physical_replication_slot")
			if (err == nil) != (c.wrong == "") || err != nil && !strings.Contains(err.Error(), c.wrong) || slot != (c.wrong == "") {
				t.Errorf("%v, a slot: %v", err, slot)
			}
		})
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
	if err != nil || len(info.Backups) != 1 || info.Backups[0].Label != "200" || info.From != 201 || info.wal != "archive/dunvex/17-2" {
		t.Errorf("%+v %v", info, err)
	}
}

// archive_mode counts at PostgreSQL's next start. Where it was switched off and PostgreSQL has
// not started since, it still says "on", and the next start would end the archive.
func TestTheArchiveOutlivesARestart(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	if _, err := s.c.DisablePITR(); err != nil {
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

const huge = 1 << 42 // more than any disk here has room for

// An archive that stops working is seen, and by itself it goes on when the cause is gone.
// Nobody is bothered by one that is only behind.
func TestTheWatchSeesAnArchiveThatStopped(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		what  string
		prep  func(s *archiveServer)
		state string
	}{
		{"nothing waits", func(s *archiveServer) {}, "on"},
		{"it waits for ten minutes", func(s *archiveServer) { s.waits(2, 1, 10*time.Minute) }, "on"},
		{"it is behind", func(s *archiveServer) {
			s.waits(2, 1, time.Hour)
			s.put("now/archived", strconv.FormatInt(now.Unix()-60, 10))
		}, "on"},
		{"the server was off", func(s *archiveServer) {
			s.waits(2, 1, 48*time.Hour)
			s.put("now/started", strconv.FormatInt(now.Unix()-60, 10))
		}, "on"},
		{"it waits for an hour", func(s *archiveServer) { s.waits(2, 1, time.Hour) }, "fails"},
		{"PostgreSQL follows another server", func(s *archiveServer) { s.waits(2, 1, time.Hour); s.put("now/recovery", "t") }, ""},
		{"it is somebody else's", func(s *archiveServer) { s.waits(2, 1, time.Hour); s.put("now/archive_command", "cp %p /mnt/%f") }, "others"},
		{"archiving is off", func(s *archiveServer) { s.waits(2, 1, time.Hour); s.put("now/archive_mode", "off") }, "off"},
		{"it was never set up", func(s *archiveServer) {
			s.waits(2, 1, time.Hour)
			s.put("now/archive_mode", "off")
			os.Remove(ConfPath(s.c))
		}, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			s := newArchiveServer(t)
			s.on()
			s.put("now/archived", "0")
			c.prep(s)
			s.put("wrong-archive-push", "ERROR: [039]: something is wrong\n")
			n := s.waiting()
			a := new(Watch).Look(s.c, now)
			if a.State != c.state || (a.State == "fails") != strings.Contains(a.Why, "something is wrong") || (a.State == "fails") != !a.Since.IsZero() {
				t.Errorf("it says %+v, want %q", a, c.state)
			}
			if s.waiting() != n {
				t.Errorf("%d segments waited, and now %d", n, s.waiting())
			}
			if c.state != "fails" && s.did() != "" {
				t.Error("something was done")
			}
		})
	}
}

// What waits stays within reach as long as there is room: with the cause gone, nothing is
// missing. That is tried once an hour.
func TestAnArchiveThatWorksAgainHasItAll(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	s.put("now/archived", "0")
	s.waits(3, 1, time.Hour)
	s.put("wrong-archive-push", "ERROR: [039]: something is wrong\n")
	if a := w.Look(s.c, now); a.State != "fails" || s.waiting() != 3 {
		t.Fatalf("%+v, %d wait", a, s.waiting())
	}
	s.did()
	os.Remove(s.path("wrong-archive-push"))
	if a := w.Look(s.c, now.Add(59*time.Minute)); a.State != "fails" || a.Why == "" || s.did() != "" {
		t.Errorf("before the hour is over: %+v", a)
	}
	if a := w.Look(s.c, now.Add(time.Hour)); a.State != "on" || a.Begun || s.waiting() != 0 {
		t.Errorf("after an hour: %+v, %d wait", a, s.waiting())
	}
	for i := 1; i <= 3; i++ {
		if n := fmt.Sprintf("repo/archive/dunvex/17-1/0000000100000000/0000000100000000000000%02X-0a.zst", i); s.read(n) == "" && !exists(s.path(n)) {
			t.Errorf("the archive has no %s", n)
		}
	}
	if did := s.did(); strings.Contains(did, "backup") || strings.Contains(did, "restart") {
		t.Errorf("it did %s", did)
	}
}

// The config may hold the key of a bucket by now: PostgreSQL's user gets to read it, others not.
func TestTheWatchOpensTheConfig(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	s.put("now/archived", "0")
	os.Chmod(ConfPath(s.c), 0o600)
	os.Chmod(ConfDir, 0o700)
	s.waits(3, 1, time.Hour)
	if a := new(Watch).Look(s.c, time.Now()); a.State != "on" || a.Begun || s.waiting() != 0 {
		t.Errorf("%+v, %d wait", a, s.waiting())
	}
	if m := mode(t, ConfPath(s.c)); m != 0o640 {
		t.Errorf("the config is %o", m)
	}
}

// Its repository may be closed as well: a pgBackRest that root has called leaves files there.
func TestTheWatchOpensTheRepository(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	s.put("now/archived", "0")
	s.put("repo/closed", "")
	s.waits(3, 1, time.Hour)
	if a := new(Watch).Look(s.c, time.Now()); a.State != "on" || a.Begun || s.waiting() != 0 {
		t.Errorf("%+v, %d wait", a, s.waiting())
	}
}

// The config is gone, and nobody can tell whether for good: the backups are there still. So the WAL that
// waits stays as long as there is room, and with the config back nothing is missing.
func TestAnArchiveWhoseConfigIsAway(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	s.put("now/archived", "0")
	os.Rename(ConfPath(s.c), ConfPath(s.c)+".away")
	s.waits(3, 1, time.Hour)
	if a := w.Look(s.c, now); a.State != "fails" || !strings.Contains(a.Why, "pgbackrest.conf is gone") || s.waiting() != 3 {
		t.Errorf("%+v, %d wait", a, s.waiting())
	}
	os.Rename(ConfPath(s.c)+".away", ConfPath(s.c))
	if a := w.Look(s.c, now.Add(time.Hour)); a.State != "on" || a.Begun || s.waiting() != 0 || strings.Contains(s.did(), "backup") {
		t.Errorf("it is back: %+v, %d wait", a, s.waiting())
	}
}

// The owner took pgBackRest and its config away to be rid of it: PostgreSQL would keep all of
// its WAL for that from then on, until the disk is full.
func TestAnArchiveWithoutItsConfig(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	s.put("now/archived", "0")
	os.Remove(ConfPath(s.c))
	s.waits(3, huge, time.Hour)
	if !s.c.PITRSetUp() {
		t.Error("nobody sees that PostgreSQL still archives")
	}
	if a := w.Look(s.c, now); a.State != "paused" || !strings.Contains(a.Why, "pgbackrest.conf is gone") || s.waiting() != 0 {
		t.Errorf("%+v, %d wait", a, s.waiting())
	}
	if a := w.Look(s.c, now.Add(time.Hour)); a.State != "paused" || exists(ConfPath(s.c)) || s.did() != "" {
		t.Errorf("an hour later: %+v", a)
	}
	if _, err := s.c.DisablePITR(); err != nil || s.c.PITRSetUp() {
		t.Errorf("switched off: %v, set up: %v", err, s.c.PITRSetUp())
	}
}

// PostgreSQL starts again only when its owner says so.
func TestTheWatchDoesNotRestartPostgreSQL(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	s.c.letGo()
	s.did()
	s.put("now/max_wal_senders", "0")
	if a := new(Watch).Look(s.c, time.Now()); a.State != "paused" || !strings.Contains(a.Why, "dunvex db pitr enable") || s.did() != "stanza-create" || !s.c.Paused() {
		t.Errorf("%+v, paused: %v", a, s.c.Paused())
	}
}

// Another pgBackRest that is at work may be about to do the same.
func TestASetUpWhileAnotherIsAtWork(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	s.put("backups", "")
	s.put("wrong-stanza-create", "ERROR: [050]: unable to acquire lock on file\n")
	if err := s.c.EnablePITR(io.Discard); err == nil || s.c.Paused() {
		t.Errorf("%v, and its archive is given up: %v", err, s.c.Paused())
	}
}

// pgBackRest's config may have got a bucket, a key or another retention since: that stays. Where
// the database lies is ours to say.
func TestTheConfigOfTheOwnerStays(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	b, _ := os.ReadFile(ConfPath(s.c))
	mine := strings.Replace(string(b), "repo1-retention-full=2", "repo1-retention-full=9\nrepo1-s3-key-secret=K", 1)
	os.WriteFile(ConfPath(s.c), []byte(mine), 0o644)
	os.Chmod(ConfPath(s.c), 0o640)
	s.c.Port = 5433
	if err := s.c.WritePITRConf(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(ConfPath(s.c))
	if string(b) != strings.Replace(mine, "pg1-port=5432", "pg1-port=5433", 1) || mode(t, ConfPath(s.c)) != 0o640 {
		t.Errorf("it is %o and says\n%s", mode(t, ConfPath(s.c)), b)
	}
	os.WriteFile(ConfPath(s.c), []byte(strings.Replace(s.c.conf(), "5433", "5432", 1)), 0o640)
	if s.c.WritePITRConf(); mode(t, ConfPath(s.c)) != 0o644 {
		t.Error("one that is as Dunvex wrote it stays closed")
	}
}

// The key in it may be nowhere else. A disk that is full takes the old text and does not give the new one:
// so it is not written where nothing changes, and else beside it first.
func TestTheConfigOfTheOwnerIsNeverCutShort(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	b, _ := os.ReadFile(ConfPath(s.c))
	mine := strings.Replace(string(b), "repo1-retention-full=2", "repo1-retention-full=9\nrepo1-cipher-pass=KEY", 1)
	os.WriteFile(ConfPath(s.c), []byte(mine), 0o640)
	was, _ := os.Stat(ConfPath(s.c))
	if err := os.MkdirAll(ConfPath(s.c)+".part/x", 0o755); err != nil { // nothing can be written beside it
		t.Fatal(err)
	}
	if err := s.c.WritePITRConf(); err != nil {
		t.Errorf("nothing changes: %v", err)
	}
	if is, _ := os.Stat(ConfPath(s.c)); !os.SameFile(was, is) || !is.ModTime().Equal(was.ModTime()) {
		t.Error("it was written over, and nothing had changed")
	}
	s.c.Port = 5433
	if err := s.c.WritePITRConf(); err == nil {
		t.Error("it was written in place")
	}
	if b, _ := os.ReadFile(ConfPath(s.c)); string(b) != mine {
		t.Errorf("it says\n%s", b)
	}
	// one that cannot be read may be such a one as well: it is not taken for that of Dunvex
	os.Remove(ConfPath(s.c))
	os.Mkdir(ConfPath(s.c), 0o755)
	if _, err := s.c.putAway(); err == nil || !exists(ConfPath(s.c)) {
		t.Errorf("one that cannot be read: %v, and it is there: %v", err, exists(ConfPath(s.c)))
	}
}

// A page of the database is damaged, and pgBackRest finds that in each backup from then on. Taken again every
// hour, two of them would have the good ones go: they count for the schedule like any other.
func TestADamagedDatabaseIsNotBackedUpEveryHour(t *testing.T) {
	s, now := newArchiveServer(t), time.Now()
	s.on()
	day := func(n int) int64 { return now.Unix() - int64(n)*86400 }
	for _, c := range []struct {
		what      string
		full, bad int64
		kind      string
	}{
		{"the good one is a week old", day(7), 0, "full"},
		{"the damaged one is an hour old", day(7), now.Unix() - 3600, ""},
		{"the damaged one is a day old", day(8), day(1), "diff"},
		{"the damaged one is a week old", day(14), day(7), "full"},
	} {
		b := func(at int64, bad bool) string {
			return fmt.Sprintf(`{"database":{"id":1},"label":"%d","type":"full","error":%v,"archive":{"start":"000000010000000000000001"},"timestamp":{"start":%d,"stop":%d}}`, at, bad, at, at)
		}
		list := b(c.full, false)
		if c.bad > 0 {
			list += "," + b(c.bad, true)
		}
		s.put("info", `[{"archive":[{"database":{"id":1},"id":"17-1"}],"backup":[`+list+`],"status":{"code":0,"message":"ok"}}]`)
		s.put("bin/pgbackrest", "#!/bin/sh\nfor a; do case $a in info) cat "+s.path("info")+" ;; --type=*) type=${a#*=} ;; backup) echo backup $type >>"+s.path("did")+" ;; esac; done\n")
		s.did()
		kind, err := s.c.BackupTick(now)
		if did := s.did(); err != nil || kind != c.kind || (did == "") != (kind == "") {
			t.Errorf("%s: %q, want %q; it did %q (%v)", c.what, kind, c.kind, did, err)
		}
	}
}

// Where v1.46 was installed by a shell that keeps new files to their owner: the archive never
// began, and all WAL since then lies there. No backup needs it.
func TestAnArchiveThatNeverBeganBegins(t *testing.T) {
	s := newArchiveServer(t)
	s.on()
	os.RemoveAll(s.path("repo/archive"))
	s.put("backups", "")
	s.put("now/archived", "0")
	os.Chmod(ConfPath(s.c), 0o600)
	os.Chmod(ConfDir, 0o700)
	s.waits(200, 1, 48*time.Hour)
	if a := new(Watch).Look(s.c, time.Now()); a.State != "on" || !a.Begun {
		t.Errorf("%+v", a)
	}
	if did := s.did(); did != "stanza-create, check, backup diff" { // and no restart of PostgreSQL
		t.Errorf("it did %s", did)
	}
	if cmd := s.read("auto/archive_command"); cmd != s.c.archiveCommand() || s.waiting() != 0 || !strings.HasPrefix(s.read("backups"), "full") {
		t.Errorf("%q, %d wait, backups %q", cmd, s.waiting(), s.read("backups"))
	}
	if l, _ := filepath.Glob(s.path("repo/archive/dunvex/17-1/*/*")); len(l) != 1 {
		t.Errorf("%d segments are in the archive", len(l))
	}
	if l, _ := filepath.Glob(s.path("data/pg_wal/0*")); len(l) > 1 {
		t.Errorf("%d segments still lie there", len(l))
	}
}

// Nobody has asked for that first backup now: it does not come where it would fill the disk, or
// while another pgBackRest is at work. What waited lies there no more in any case.
func TestAnArchiveBeginsOnlyWithRoom(t *testing.T) {
	for _, c := range []struct {
		what, why, did string
		size           int64
		prep           func(s *archiveServer)
	}{
		{"a database that is too large", "free", "", 1, func(s *archiveServer) { s.put("now/size", strconv.Itoa(huge)) }},
		{"another pgBackRest at work, and a disk that gets full", "", "stanza-create", huge, func(s *archiveServer) {
			s.put("wrong-stanza-create", "ERROR: [050]: unable to acquire lock on file\n")
			s.put("wrong-archive-push", "ERROR: [039]: something is wrong\n")
		}},
	} {
		t.Run(c.what, func(t *testing.T) {
			s, w, now := newArchiveServer(t), new(Watch), time.Now()
			s.on()
			s.put("backups", "")
			s.put("now/archived", "0")
			s.waits(3, c.size, time.Hour)
			c.prep(s)
			if a := w.Look(s.c, now); a.State != "paused" || a.Begun || !strings.Contains(a.Why, c.why) || s.waiting() != 0 {
				t.Errorf("%+v, %d wait", a, s.waiting())
			}
			if did := s.did(); did != c.did {
				t.Errorf("it did %s", did)
			}
			s.put("now/size", "1000")
			os.Remove(s.path("wrong-stanza-create"))
			os.Remove(s.path("wrong-archive-push"))
			if a := w.Look(s.c, now.Add(time.Hour)); a.State != "on" || !a.Begun || s.did() != "stanza-create, check, backup diff" {
				t.Errorf("with the cause gone: %+v", a)
			}
		})
	}
}

// A repository in a bucket, or on another server, is away now and then: pgBackRest says that with
// status 99 and an empty list of backups. That is no reason to let go of the WAL.
func TestARepositoryThatIsAway(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	tool := s.read("bin/pgbackrest")
	s.put("bin/pgbackrest", strings.Replace(tool, "\ninfo) ", "\ninfo) echo '"+`[{"archive":[],"backup":[],"repo":[{"key":1,"status":{"code":99,"message":"[HostConnectError] unable to get address"}}],"status":{"code":99,"message":"other"}}]`+"'; exit ;;\nold-info) ", 1))
	for _, f := range []string{"stanza-create", "archive-push", "check"} {
		s.put("wrong-"+f, "ERROR: [049]: unable to get address\n")
	}
	s.put("now/archived", "0")
	s.waits(3, 1, time.Hour)
	if info, err := s.c.PITRInfo(); err == nil || !strings.Contains(err.Error(), "unable to get address") {
		t.Errorf("it says %+v, %v", info, err)
	}
	if a := w.Look(s.c, now); a.State != "fails" || !strings.Contains(a.Why, "unable to get address") || s.waiting() != 3 {
		t.Errorf("%+v, %d wait", a, s.waiting())
	}
	s.put("bin/pgbackrest", tool)
	for _, f := range []string{"stanza-create", "archive-push", "check"} {
		os.Remove(s.path("wrong-" + f))
	}
	if a := w.Look(s.c, now.Add(time.Hour)); a.State != "on" || a.Begun || s.waiting() != 0 {
		t.Errorf("it is back: %+v, %d wait", a, s.waiting())
	}
}

// The room for a new backup is that of its repository: a bucket needs none on this disk.
func TestAPausedArchiveWithItsRepositoryElsewhere(t *testing.T) {
	s, now := newArchiveServer(t), time.Now()
	s.on()
	if err := s.c.letGo(); err != nil {
		t.Fatal(err)
	}
	s.put("now/size", strconv.Itoa(huge))
	s.put("backups", "")
	s.did()
	if a := new(Watch).Look(s.c, now); a.State != "paused" || !strings.Contains(a.Why, "free") {
		t.Errorf("on this disk: %+v", a)
	}
	b, _ := os.ReadFile(ConfPath(s.c))
	os.WriteFile(ConfPath(s.c), []byte(strings.Replace(string(b), "start-fast", "repo1-type=s3\nstart-fast", 1)), 0o644)
	if a := new(Watch).Look(s.c, now); a.State != "on" || !a.Begun {
		t.Errorf("in a bucket: %+v", a)
	}
}

// Before the disk is full, PostgreSQL lets go of the WAL. The archive begins again by itself.
func TestTheWALDoesNotFillTheDisk(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	s.put("now/archived", "0")
	s.waits(3, huge, time.Hour)
	s.put("wrong-archive-push", "ERROR: [039]: something is wrong\n")
	s.put("wrong-check", "ERROR: [082]: still wrong\n")
	a := w.Look(s.c, now)
	if a.State != "paused" || !strings.Contains(a.Why, "something is wrong") || s.waiting() != 0 || !s.c.Paused() {
		t.Fatalf("%+v, %d wait, paused: %v", a, s.waiting(), s.c.Paused())
	}
	if l, _ := filepath.Glob(s.path("data/pg_wal/0*")); len(l) != 0 {
		t.Errorf("%d segments still lie there", len(l))
	}
	if s.read("auto/archive_mode") != "on" || !s.c.PITREnabled() {
		t.Error("it is switched off for good")
	}
	s.did()
	if a := w.Look(s.c, now.Add(30*time.Minute)); a.State != "paused" || a.Why == "" || s.did() != "" {
		t.Errorf("before the hour is over: %+v", a)
	}
	if a := w.Look(s.c, now.Add(time.Hour)); a.State != "paused" || !strings.Contains(a.Why, "still wrong") || !s.c.Paused() || s.did() != "stanza-create, check" {
		t.Errorf("after an hour, with the cause still there: %+v", a)
	}
	os.Remove(s.path("wrong-archive-push"))
	os.Remove(s.path("wrong-check"))
	s.put("now/size", strconv.Itoa(huge))
	if a := w.Look(s.c, now.Add(2*time.Hour)); a.State != "paused" || !strings.Contains(a.Why, "free") || s.did() != "" {
		t.Errorf("without room for a backup: %+v", a)
	}
	info := s.read("bin/pgbackrest") // with one to go on from, it is as much as that at most
	s.put("bin/pgbackrest", strings.Replace(info, `"timestamp":`, `"info":{"repository":{"delta":1000}},"timestamp":`, 1))
	if a := new(Watch).Look(s.c, now.Add(2*time.Hour)); a.State != "on" || !a.Begun || s.c.Paused() { // another start of the panel
		t.Errorf("with the cause gone: %+v", a)
	}
	if did := s.did(); did != "stanza-create, check, backup diff" {
		t.Errorf("it did %s", did)
	}
}

// Also where PostgreSQL still gives it some, but not all that comes.
func TestAnArchiveThatIsTooSlow(t *testing.T) {
	s, now := newArchiveServer(t), time.Now()
	s.on()
	s.put("now/archived", strconv.FormatInt(now.Unix(), 10))
	s.waits(3, huge, time.Minute)
	if a := new(Watch).Look(s.c, now); a.State != "on" || s.waiting() != 0 || s.c.Paused() {
		t.Errorf("it catches up: %+v, %d wait", a, s.waiting())
	}
	s.waits(3, huge, time.Minute)
	for _, f := range []string{"now/archive_command", "auto/archive_command"} { // PostgreSQL does not get on with it
		s.put(f, "false "+s.c.archiveCommand())
	}
	if a := new(Watch).Look(s.c, now); a.State != "paused" || s.waiting() != 0 {
		t.Errorf("it does not: %+v, %d wait", a, s.waiting())
	}
}

// Another pgBackRest at work is no reason to give up.
func TestTheWatchComesBackWhenABackupIsAtWork(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	if err := s.c.letGo(); err != nil {
		t.Fatal(err)
	}
	s.did()
	s.put("wrong-stanza-create", "ERROR: [050]: unable to acquire lock on file\n")
	if a := w.Look(s.c, now); a.State != "paused" {
		t.Errorf("%+v", a)
	}
	os.Remove(s.path("wrong-stanza-create"))
	if a := w.Look(s.c, now.Add(ArchiveTimeout)); a.State != "on" {
		t.Errorf("five minutes later: %+v", a)
	}
}

// PostgreSQL is down for a moment: that says nothing about the archive.
func TestTheWatchWithoutAnAnswer(t *testing.T) {
	s, w, now := newArchiveServer(t), new(Watch), time.Now()
	s.on()
	s.put("now/archived", "0")
	s.waits(3, 1, time.Hour)
	s.put("wrong-archive-push", "ERROR: [039]: something is wrong\n")
	was := w.Look(s.c, now)
	s.put("down", "")
	if a := w.Look(s.c, now.Add(2*time.Hour)); a != was || a.State != "fails" {
		t.Errorf("%+v, and before %+v", a, was)
	}
}

// No restore gets over a part of the WAL that the archive does not have: that is said before
// PostgreSQL is stopped for it. And while no backup was taken since, one that fails could not
// be undone.
func TestNoRestoreOverAHole(t *testing.T) {
	s, now := newArchiveServer(t), time.Now().Unix()
	s.on()
	seg := func(n int, ago int64) {
		dir := s.path("repo/archive/dunvex/17-1/0000000100000000")
		os.MkdirAll(dir, 0o755)
		f, at := filepath.Join(dir, fmt.Sprintf("0000000100000000000000%02X-0a.zst", n)), time.Unix(now-ago, 0)
		os.WriteFile(f, []byte("wal"), 0o644)
		os.Chtimes(f, at, at)
	}
	backup := func(first int, ago int64) string {
		return fmt.Sprintf(`{"label":"%d","type":"full","archive":{"start":"0000000100000000000000%02X"},"timestamp":{"start":%d,"stop":%d}}`, ago, first, now-ago, now-ago)
	}
	has := func(backups ...string) {
		s.put("info", `[{"archive":[{"id":"17-1"}],"backup":[`+strings.Join(backups, ",")+`],"status":{"code":0,"message":"ok"}}]`)
	}
	tool, _ := os.ReadFile(s.path("bin/pgbackrest"))
	s.put("bin/pgbackrest", strings.Replace(string(tool), "\ninfo) ", "\ninfo) cat $S/info; exit ;;\nold-info) ", 1))
	s.waits(1, 1, 0) // PostgreSQL has a segment there, which says how large they are
	os.RemoveAll(s.path("repo/archive"))
	for n, ago := range map[int]int64{1: 7600, 2: 7300, 3: 7000, 9: 1000, 10: 700} {
		seg(n, ago)
	}
	has(backup(1, 7600), backup(9, 1000))
	reaches := func(what string, moments map[int64]bool) {
		t.Helper()
		for ago, ok := range moments {
			if err := s.c.Room(now - ago); (err == nil) != ok || err != nil && !strings.Contains(err.Error(), "the archive has no WAL from ") {
				t.Errorf("%s, %d seconds ago: %v, want %v", what, ago, err, ok)
			}
		}
	}
	reaches("a hole", map[int64]bool{7500: true, 7100: true, 6000: false, 2000: false, 800: true})
	// The archive took some of what had waited, late, before PostgreSQL let go of the rest: when
	// they were archived says nothing about what is in them.
	seg(3, 1500)
	seg(4, 1490)
	reaches("a hole after some that waited", map[int64]bool{7500: true, 7100: false, 6000: false, 2000: false, 1200: false, 800: true})
	seg(5, 1200) // which was written since then: so the archive had them all
	reaches("a hole after all of them", map[int64]bool{7500: true, 7100: true, 6000: true, 1600: true, 1100: false, 800: true})
	os.Remove(s.path("repo/archive/dunvex/17-1/0000000100000000/000000010000000000000004-0a.zst"))
	os.Remove(s.path("repo/archive/dunvex/17-1/0000000100000000/000000010000000000000005-0a.zst"))
	seg(3, 7000)
	has(backup(1, 7600))
	if err := s.c.Room(now - 7500); err == nil || !strings.Contains(err.Error(), "take a new backup first") {
		t.Errorf("with no backup since: %v", err)
	}
	// another server was the primary from 3 to 9: its WAL is not here
	os.Rename(s.path("repo/archive/dunvex/17-1/0000000100000000"), s.path("repo/archive/dunvex/17-1/0000000300000000"))
	for n, ago := range map[int]int64{1: 7600, 2: 7300, 3: 7000} {
		f := fmt.Sprintf("0000000100000000000000%02X-0a.zst", n)
		os.Remove(s.path("repo/archive/dunvex/17-1/0000000300000000/" + f))
		seg(n, ago)
	}
	for n, ago := range map[int]int64{9: 1000, 10: 700} {
		dir := s.path("repo/archive/dunvex/17-1/0000000300000000/")
		os.Remove(dir + fmt.Sprintf("0000000100000000000000%02X-0a.zst", n))
		f, at := dir+fmt.Sprintf("0000000300000000000000%02X-0a.zst", n), time.Unix(now-ago, 0)
		os.WriteFile(f, []byte("wal"), 0o644)
		os.Chtimes(f, at, at)
	}
	s.put("repo/archive/dunvex/17-1/00000003.history", "1\t0/3FFFFFF\tno recovery target specified\n")
	at := time.Unix(now-1100, 0)
	os.Chtimes(s.path("repo/archive/dunvex/17-1/00000003.history"), at, at)
	has(backup(1, 7600), strings.Replace(backup(9, 1000), "0000000100000000000000", "0000000300000000000000", 1))
	reaches("after another server was the primary", map[int64]bool{7500: true, 1050: false, 800: true})
	has(backup(1, 7600))
	// the clock says that none is due yet, but nothing after the hole is within reach
	s.did()
	if kind, err := s.c.BackupTick(time.Now()); kind != "diff" || err != nil || s.did() != "backup diff" {
		t.Errorf("the panel takes no backup: %q, %v", kind, err)
	}
	has(backup(1, 7600), strings.Replace(backup(9, 1000), "0000000100000000000000", "0000000300000000000000", 1))
	if kind, err := s.c.BackupTick(time.Now()); kind != "" || err != nil {
		t.Errorf("and with one: %q, %v", kind, err)
	}
}
