#!/usr/bin/env bash
# Dunvex installer — by Pedram
# Copyright (C) 2026 Pedram
# SPDX-License-Identifier: AGPL-3.0-only
# Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.
#
#   bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
# Commands: install (default) | update | uninstall
# Optional env: DUNVEX_VERSION=v1.47.0  DUNVEX_PORT=2096  DUNVEX_USER=admin  DUNVEX_PASS=secret
#                 (that version, also when it is older than the one here; up to v1.46.2 they are not signed)
#               DUNVEX_GITHUB_PROXY=https://mirror.example/  (prefix for github.com downloads)
#               DUNVEX_PLAIN=1 or NO_COLOR=1  (plain output, no animation)
#               DUNVEX_BINARY=/root/dunvex  (install a binary already on this server, no download)
#               DUNVEX_DB=postgres://user:pass@host:5432/dunvex  (an empty PostgreSQL database elsewhere;
#                 by default PostgreSQL is installed here: 17 on a panel, the system's on a node or relay)
# Data: PostgreSQL, password generated here and kept only in /usr/local/dunvex/db.dsn (root only).
#   An update from a version on SQLite sets PostgreSQL up and moves data.db into it before the new
#   binary takes over; when that fails, nothing changes and the old version keeps running.
set -euo pipefail
umask 022 # apt, PostgreSQL and pgBackRest read, as users of their own, what is written here; the secret files have their own mode

# the database choice is the installer's: the dunvex binary reads DUNVEX_DB as an address
DB_CHOICE="${DUNVEX_DB:-}"
unset DUNVEX_DB

REPO="pedramrj/Dunvex"
HOME_DIR="/usr/local/dunvex"
BIN="/usr/local/bin/dunvex"
UNIT="/etc/systemd/system/dunvex.service"
LOG="$(mktemp /tmp/dunvex-install.XXXXXX)"
if ! head -c 65536 /dev/zero >"$LOG" 2>/dev/null; then
  rm -f "$LOG"
  echo "No space left in /tmp: make some room there, and run this again." >&2
  exit 1
fi
: >"$LOG"

# ================================================================= terminal look
# Fancy mode needs a real terminal with 256 colours and a UTF-8 locale.
FANCY=0
if [ -t 1 ] && [ "${TERM:-dumb}" != "dumb" ] && [ -z "${NO_COLOR:-}" ] && [ -z "${DUNVEX_PLAIN:-}" ]; then
  for loc in C.UTF-8 C.utf8 en_US.UTF-8; do
    if LC_ALL=$loc bash -c 's="█"; [ ${#s} -eq 1 ]' 2>/dev/null; then export LC_ALL=$loc; break; fi
  done
  _s="█"
  if [ ${#_s} -eq 1 ] && [ "$(tput colors 2>/dev/null || echo 256)" -ge 256 ]; then FANCY=1; fi
fi
COLS=$( (tput cols || stty size 2>/dev/null | awk '{print $2}') 2>/dev/null || echo 80)
ROWS=$( (tput lines || stty size 2>/dev/null | awk '{print $1}') 2>/dev/null || echo 24)
[ "${COLS:-0}" -gt 20 ] 2>/dev/null || COLS=80
[ "${ROWS:-0}" -gt 10 ] 2>/dev/null || ROWS=24

if [ "$FANCY" = 1 ]; then
  R=$'\e[0m'; BD=$'\e[1m'
  C1=$'\e[38;5;48m'; C2=$'\e[38;5;41m'; C3=$'\e[38;5;35m'; C4=$'\e[38;5;34m'; C5=$'\e[38;5;28m'
  G=$'\e[38;5;48m'; RED=$'\e[38;5;203m'
  DIM=$'\e[38;5;65m'; W=$'\e[39m'; GR=$'\e[38;5;246m'
  SP='⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏'; OK='✔'; NO='✖'; AR='⟩'
else
  R=; BD=; C1=; C2=; C3=; C4=; C5=; G=; RED=; DIM=; W=; GR=
  SP='|/-\'; OK='ok'; NO='FAIL'; AR='>'
fi

cursor_off() { [ "$FANCY" = 1 ] && printf '\e[?25l' || true; }
cursor_on() { [ "$FANCY" = 1 ] && printf '\e[?25h%s' "$R" || true; }
cleanup() {
  local rc=$? tag=""
  set +e # a terminal that is gone takes no more words, and the rest is still to be done
  trap '' INT TERM HUP # nothing breaks into this
  if [ "${CON:-0}" = 1 ]; then # it ends in the middle of a step
    [ "$NOW" -lt 0 ] || tag=" at ${TAGS[NOW]}"
    con_close || true
    if [ $rc -lt 129 ]; then printf '\n'; log_show; fi # not by a signal: the reason is there
    printf '\n  %s%s Stopped%s.%s Run the same command again to go on.\n\n' "$RED" "$NO" "$tag" "$R"
  fi
  cursor_on
  [ -z "$FETCHING" ] || kill "$FETCHING" 2>/dev/null || true
  rm -f "$LOG" "$LOG.out"
  [ -z "$TMP" ] || rm -rf "$TMP"
}
FETCHING="" TMP="" # the download that runs, and its folder
trap cleanup EXIT
stops() { trap 'cursor_on; echo; exit 130' INT TERM; trap 'exec >/dev/null 2>&1; exit 129' HUP; }
stops

SKIP=0 STOP=0
key_pressed() { # any key skips the animations
  [ "$SKIP" = 1 ] && return 0
  if [ -r /dev/tty ] && read -rsn1 -t 0.005 _ </dev/tty 2>/dev/null; then SKIP=1; return 0; fi
  return 1
}
nap() { [ "$SKIP" = 1 ] || sleep "$1"; }
pad_to() { # pad_to <visible width>: spaces that centre a block of that width
  local n=$(((COLS - $1) / 2)); [ $n -lt 0 ] && n=0; printf '%*s' "$n" ''
}

# An SSH app on a phone has 40 to 56 columns. Below 110 columns each part that does not fit takes
# a narrow form: its text goes on in the next line between two words, never inside one.
narrow() { [ "$FANCY" = 1 ] && [ "$COLS" -lt 110 ]; }

# flow <lead> <colour> <text> [lead of the first line]: text over as many lines as it needs. It
# breaks between the parts of a note (at " · "), or else between two words. A link, a token or a
# path longer than a line stands alone from the first column, so that it can be copied whole.
flow() {
  local lead=$1 c=$2 rest="$3 · " first=${4:-$1} room=$((COLS - ${#1})) line="" part word
  while [ -n "$rest" ]; do
    part=${rest%% · *}; rest=${rest#* · }
    if [ -n "$line" ] && [ $((${#line} + 3 + ${#part})) -le "$room" ]; then line+=" · $part"; continue; fi
    flow_line
    while [ -n "$part" ]; do
      word=${part%% *}; part=${part#"$word"}; part=${part# }
      [ -n "$word" ] || continue
      [ -n "$line" ] && [ $((${#line} + 1 + ${#word})) -gt "$room" ] && flow_line
      line+="${line:+ }$word"
    done
  done
  flow_line
}
flow_line() { # what flow has gathered, as one line
  [ -n "$line" ] || return 0
  if [ ${#line} -gt "$room" ]; then printf '%s%s%s\n' "$c" "$line" "${c:+$R}"
  else printf '%s%s%s%s\n' "$c" "$first" "$line" "${c:+$R}"; first=$lead; fi
  line=""
}

red() { printf '%s%s%s\n' "$RED" "$*" "$R"; }
green() { printf '%s%s%s\n' "$G" "$*" "$R"; }
die() {
  [ "${CON:-0}" = 0 ] || con_close
  if narrow; then printf '\n'; flow '    ' "$RED" "$*" "  $NO "; printf '\n'
  else printf '\n  %s%s %s%s\n\n' "$RED" "$NO" "$*" "$R"; fi
  exit 1
}

# >>> emblem
# generated by scripts/gen_terminal_logo.py from the Dunvex logo
EMBLEM=(
  $'\e[38;5;242m▄\e[38;5;253m▄\e[38;5;254m▄▄\e[38;5;253m▄▄▄\e[38;5;188m▄\e[38;5;252m▄\e[38;5;251m▄▄\e[38;5;250m▄▄\e[38;5;249m▄▄▄▄\e[38;5;250m▄\e[38;5;251m▄\e[38;5;152m▄\e[38;5;74m▄\e[0m\e[0m'
  $' \e[38;5;243m▀\e[38;5;254m\e[48;5;243m▀\e[0m\e[38;5;254m█\e[38;5;253m██\e[38;5;188m█\e[38;5;252m█\e[38;5;251m██\e[38;5;250m█\e[38;5;249m█\e[38;5;145m█\e[38;5;248m███\e[48;5;145m▀\e[38;5;145m\e[48;5;249m▀\e[0m\e[38;5;249m█\e[38;5;250m\e[48;5;249m▀\e[38;5;152m▀\e[38;5;81m\e[48;5;152m▀\e[0m\e[38;5;74m▄\e[0m             \e[38;5;246m▄▄\e[38;5;247m▄\e[38;5;152m▄▄\e[38;5;153m▄▄\e[0m'
  $'   \e[38;5;242m▀\e[38;5;254m\e[48;5;245m▀\e[0m\e[38;5;253m█\e[38;5;188m\e[48;5;252m▀\e[38;5;252m\e[48;5;251m▀\e[0m\e[38;5;251m█\e[48;5;250m▀\e[38;5;250m\e[48;5;249m▀\e[38;5;249m\e[48;5;145m▀\e[48;5;248m▀\e[38;5;145m▀\e[38;5;248m\e[48;5;247m▀\e[0m\e[38;5;145m█\e[38;5;249m\e[48;5;250m▀\e[0m\e[38;5;250m██\e[48;5;249m▀\e[38;5;145m\e[48;5;248m▀\e[38;5;247m\e[48;5;246m▀\e[38;5;110m\e[48;5;102m▀\e[0m\e[38;5;66m▄\e[0m          \e[38;5;243m▄\e[38;5;246m\e[48;5;145m▀\e[0m\e[38;5;249m█\e[38;5;250m█\e[38;5;251m\e[48;5;250m▀\e[38;5;152m\e[48;5;251m▀\e[0m\e[38;5;152m█\e[38;5;153m\e[48;5;152m▀\e[0m\e[38;5;110m▀\e[0m'
  $'    \e[38;5;245m\e[48;5;254m▀\e[38;5;234m\e[48;5;245m▀\e[38;5;16m\e[48;5;233m▀\e[48;5;232m▀▀▀▀▀▀▀▀\e[0m\e[38;5;232m█\e[38;5;239m\e[48;5;234m▀\e[38;5;250m\e[48;5;238m▀\e[48;5;249m▀\e[0m\e[38;5;145m█\e[38;5;247m\e[48;5;246m▀\e[38;5;102m\e[48;5;244m▀\e[0m\e[38;5;242m█\e[38;5;241m\e[48;5;240m▀\e[48;5;239m▀\e[0m\e[38;5;237m▄\e[0m       \e[38;5;247m▄\e[38;5;249m\e[48;5;248m▀\e[0m\e[38;5;248m█\e[38;5;145m\e[48;5;248m▀\e[38;5;249m\e[48;5;145m▀\e[38;5;250m\e[48;5;249m▀\e[0m\e[38;5;152m█\e[38;5;153m\e[48;5;67m▀\e[0m\e[38;5;67m▀\e[0m\e[0m'
  $'    \e[38;5;254m\e[48;5;253m▀\e[38;5;255m\e[48;5;254m▀\e[38;5;243m▀\e[38;5;233m\e[48;5;242m▀\e[0m\e[38;5;233m█\e[38;5;232m\e[48;5;233m▀▀▀\e[0m\e[38;5;233m█████\e[38;5;238m\e[48;5;234m▀\e[38;5;240m\e[48;5;23m▀\e[38;5;249m\e[48;5;60m▀\e[38;5;246m\e[48;5;109m▀\e[0m\e[38;5;243m█\e[38;5;241m\e[48;5;59m▀\e[0m\e[38;5;239m█\e[38;5;238m\e[48;5;237m▀\e[38;5;237m\e[48;5;236m▀\e[38;5;235m▀\e[0m    \e[38;5;238m▄\e[38;5;243m\e[48;5;247m▀\e[38;5;247m\e[48;5;246m▀\e[0m\e[38;5;246m█\e[38;5;247m\e[48;5;246m▀\e[38;5;248m\e[48;5;247m▀▀\e[38;5;249m\e[48;5;109m▀\e[0m\e[38;5;109m▀\e[0m\e[0m'
  $'    \e[38;5;253m█\e[38;5;254m█\e[38;5;253m\e[48;5;188m▀\e[38;5;254m▀\e[38;5;59m\e[48;5;252m▀\e[38;5;233m\e[48;5;239m▀\e[0m\e[38;5;233m██\e[48;5;234m▀▀▀\e[0m\e[38;5;234m██\e[48;5;235m▀\e[38;5;237m▀\e[38;5;24m\e[48;5;60m▀\e[38;5;67m\e[48;5;31m▀\e[38;5;66m\e[48;5;67m▀\e[0m\e[38;5;59m█\e[38;5;238m█\e[38;5;237m\e[48;5;236m▀\e[38;5;236m\e[48;5;235m▀\e[38;5;235m\e[48;5;234m▀▀\e[0m\e[38;5;235m▄\e[0m \e[38;5;244m▄\e[38;5;247m\e[48;5;245m▀\e[38;5;245m\e[48;5;244m▀\e[38;5;102m▀\e[38;5;245m▀▀\e[38;5;246m\e[48;5;245m▀\e[38;5;109m\e[48;5;242m▀\e[0m\e[38;5;239m▀\e[0m\e[0m'
  $'    \e[38;5;253m\e[48;5;188m▀▀\e[38;5;188m\e[48;5;252m▀\e[38;5;252m\e[48;5;251m▀▀\e[0m\e[38;5;246m█\e[38;5;234m▀█\e[48;5;235m▀▀\e[38;5;235m\e[48;5;236m▀▀\e[48;5;237m▀\e[38;5;236m▀▀\e[38;5;237m\e[48;5;238m▀\e[38;5;74m\e[48;5;60m▀\e[38;5;25m\e[48;5;75m▀\e[38;5;67m\e[48;5;25m▀\e[38;5;238m\e[48;5;240m▀\e[0m\e[38;5;236m█\e[38;5;235m\e[48;5;234m▀\e[0m\e[38;5;234m█\e[48;5;233m▀\e[38;5;233m\e[48;5;235m▀\e[38;5;242m\e[48;5;245m▀\e[38;5;246m\e[48;5;243m▀\e[38;5;243m\e[48;5;242m▀▀\e[48;5;241m▀▀\e[48;5;242m▀\e[38;5;66m\e[48;5;235m▀\e[0m\e[0m'
  $'    \e[38;5;188m\e[48;5;252m▀\e[38;5;252m\e[48;5;251m▀\e[38;5;251m\e[48;5;250m▀\e[38;5;250m\e[48;5;249m▀\e[38;5;249m\e[48;5;248m▀\e[38;5;245m\e[48;5;102m▀\e[0m  \e[38;5;236m▀\e[48;5;237m▀\e[38;5;237m\e[48;5;238m▀▀\e[38;5;238m\e[48;5;239m▀▀\e[48;5;240m▀\e[38;5;239m\e[48;5;241m▀\e[38;5;241m\e[48;5;242m▀\e[38;5;110m\e[48;5;103m▀\e[38;5;39m\e[48;5;153m▀\e[38;5;24m\e[48;5;25m▀\e[38;5;237m\e[48;5;23m▀\e[38;5;234m\e[48;5;235m▀\e[0m\e[38;5;234m█\e[38;5;240m▄\e[38;5;244m\e[48;5;243m▀\e[38;5;242m\e[48;5;241m▀\e[38;5;241m\e[48;5;59m▀\e[48;5;240m▀\e[38;5;59m▀▀\e[48;5;239m▀\e[0m\e[38;5;238m▀\e[0m\e[0m'
  $'    \e[38;5;252m\e[48;5;152m▀\e[38;5;251m\e[48;5;250m▀\e[38;5;249m\e[48;5;145m▀\e[38;5;248m\e[48;5;247m▀\e[38;5;247m\e[48;5;245m▀\e[38;5;244m\e[48;5;243m▀\e[0m   \e[38;5;235m▀\e[38;5;239m\e[48;5;237m▀\e[38;5;240m\e[48;5;242m▀▀\e[38;5;241m\e[48;5;243m▀\e[38;5;242m\e[48;5;244m▀\e[38;5;243m\e[48;5;102m▀\e[38;5;244m\e[48;5;245m▀\e[38;5;246m\e[48;5;247m▀\e[38;5;250m\e[48;5;249m▀\e[38;5;117m\e[48;5;188m▀\e[38;5;24m\e[48;5;68m▀\e[38;5;237m\e[48;5;24m▀\e[38;5;238m\e[48;5;243m▀\e[38;5;243m\e[48;5;240m▀\e[38;5;59m\e[48;5;239m▀\e[38;5;240m\e[48;5;238m▀\e[38;5;239m▀▀▀\e[48;5;235m▀\e[0m\e[0m'
  $'    \e[38;5;152m\e[48;5;146m▀\e[38;5;249m\e[48;5;248m▀\e[38;5;247m\e[48;5;246m▀\e[38;5;246m\e[48;5;102m▀\e[38;5;244m\e[48;5;243m▀\e[0m\e[38;5;241m█\e[0m     \e[38;5;59m▀\e[38;5;244m█\e[48;5;246m▀\e[38;5;245m\e[48;5;247m▀\e[38;5;246m\e[48;5;248m▀\e[38;5;247m\e[48;5;145m▀\e[38;5;248m\e[48;5;249m▀\e[0m\e[38;5;250m█\e[38;5;251m\e[48;5;252m▀\e[0m\e[38;5;253m█\e[38;5;24m\e[48;5;245m▀\e[38;5;240m\e[48;5;236m▀\e[38;5;238m\e[48;5;237m▀▀\e[38;5;237m\e[48;5;236m▀▀\e[0m\e[38;5;237m█▀\e[0m\e[0m'
  $'    \e[38;5;146m\e[48;5;110m▀\e[38;5;247m\e[48;5;246m▀\e[38;5;245m\e[48;5;244m▀\e[38;5;243m\e[48;5;242m▀\e[38;5;242m\e[48;5;240m▀\e[38;5;59m▀\e[0m      \e[38;5;235m▀\e[38;5;248m\e[48;5;239m▀\e[48;5;250m▀\e[38;5;249m▀▀\e[38;5;250m\e[48;5;251m▀\e[38;5;251m\e[48;5;252m▀\e[0m\e[38;5;252m█\e[38;5;253m\e[48;5;188m▀\e[38;5;254m▀\e[38;5;237m\e[48;5;250m▀\e[38;5;236m\e[48;5;234m▀\e[48;5;235m▀▀▀\e[0m\e[38;5;234m▀\e[0m\e[0m'
  $'    \e[38;5;110m\e[48;5;109m▀\e[38;5;245m\e[48;5;244m▀\e[38;5;243m\e[48;5;241m▀\e[38;5;59m\e[48;5;239m▀\e[38;5;239m\e[48;5;238m▀\e[38;5;240m\e[48;5;246m▀\e[0m\e[38;5;249m▄\e[38;5;248m▄\e[38;5;247m▄\e[38;5;246m▄\e[38;5;102m▄\e[38;5;243m▄\e[38;5;59m▄\e[38;5;238m▄\e[38;5;245m\e[48;5;233m▀\e[38;5;251m\e[48;5;248m▀\e[48;5;252m▀\e[0m\e[38;5;252m███\e[48;5;251m▀\e[38;5;251m\e[48;5;250m▀▀\e[38;5;243m\e[48;5;249m▀\e[38;5;233m\e[48;5;236m▀\e[38;5;235m\e[48;5;233m▀\e[0m\e[0m'
  $'    \e[38;5;109m\e[48;5;103m▀\e[38;5;243m\e[48;5;241m▀\e[38;5;240m\e[48;5;238m▀\e[38;5;238m\e[48;5;246m▀\e[38;5;246m\e[48;5;250m▀\e[38;5;250m\e[48;5;145m▀\e[38;5;145m\e[48;5;247m▀\e[38;5;247m\e[48;5;245m▀\e[38;5;245m\e[48;5;244m▀\e[38;5;243m\e[48;5;242m▀\e[38;5;241m\e[48;5;59m▀\e[38;5;240m\e[48;5;239m▀\e[0m\e[38;5;238m█\e[38;5;236m█\e[38;5;234m\e[48;5;235m▀\e[0m\e[38;5;233m█\e[38;5;251m\e[48;5;237m▀\e[38;5;188m\e[48;5;252m▀\e[38;5;252m\e[48;5;251m▀\e[38;5;251m\e[48;5;250m▀\e[38;5;250m\e[48;5;249m▀\e[38;5;249m\e[48;5;248m▀\e[38;5;145m\e[48;5;247m▀\e[38;5;247m\e[48;5;243m▀\e[0m\e[38;5;240m▀\e[0m\e[0m'
  $'    \e[38;5;66m█\e[38;5;239m\e[48;5;247m▀\e[38;5;246m\e[48;5;146m▀\e[38;5;250m\e[48;5;145m▀\e[38;5;145m\e[48;5;109m▀\e[38;5;247m\e[48;5;246m▀\e[38;5;246m\e[48;5;102m▀\e[38;5;244m\e[48;5;243m▀\e[38;5;242m\e[48;5;241m▀\e[38;5;59m\e[48;5;240m▀\e[38;5;240m\e[48;5;239m▀\e[0m\e[38;5;238m█\e[38;5;237m█\e[38;5;236m█\e[38;5;235m█\e[38;5;234m█\e[38;5;232m\e[48;5;233m▀\e[38;5;243m\e[48;5;232m▀\e[38;5;251m\e[48;5;247m▀\e[38;5;250m\e[48;5;145m▀\e[38;5;248m\e[48;5;247m▀\e[38;5;247m\e[48;5;246m▀\e[38;5;245m\e[48;5;238m▀\e[0m\e[38;5;235m▀\e[0m\e[0m'
  $'    \e[38;5;242m▀\e[38;5;66m▀▀▀\e[38;5;60m▀\e[38;5;241m▀\e[38;5;240m▀\e[38;5;239m▀\e[38;5;238m▀\e[38;5;237m▀▀\e[38;5;236m▀\e[38;5;235m▀▀\e[38;5;234m▀▀\e[38;5;233m▀▀\e[38;5;235m▀\e[38;5;247m\e[48;5;238m▀\e[38;5;246m\e[48;5;244m▀\e[0m\e[38;5;242m▀\e[0m\e[0m'
)
EMBLEM_S=(
  $'\e[38;5;239m\e[48;5;244m▀\e[48;5;254m▀\e[48;5;253m▀\e[48;5;188m▀\e[48;5;252m▀\e[48;5;251m▀\e[48;5;250m▀\e[38;5;238m\e[48;5;145m▀\e[48;5;248m▀▀\e[38;5;247m\e[48;5;145m▀\e[0m\e[38;5;249m▄\e[38;5;152m▄\e[38;5;74m▄\e[0m\e[0m'
  $' \e[38;5;245m▀\e[38;5;253m\e[48;5;248m▀\e[0m\e[38;5;188m█\e[38;5;252m\e[48;5;251m▀\e[38;5;251m\e[48;5;250m▀\e[38;5;250m\e[48;5;249m▀\e[38;5;249m\e[48;5;145m▀\e[0m\e[38;5;248m█\e[38;5;145m█\e[38;5;249m\e[48;5;250m▀▀\e[48;5;248m▀\e[38;5;110m\e[48;5;246m▀\e[0m\e[38;5;66m▄\e[0m      \e[38;5;238m▄\e[38;5;243m\e[48;5;249m▀\e[38;5;247m\e[48;5;250m▀\e[38;5;250m\e[48;5;251m▀\e[0m\e[38;5;152m█\e[38;5;153m\e[48;5;74m▀\e[0m'
  $'  \e[38;5;102m\e[48;5;251m▀\e[38;5;233m\e[48;5;246m▀\e[38;5;16m\e[48;5;233m▀\e[48;5;232m▀▀\e[0m\e[38;5;232m██\e[48;5;233m▀\e[38;5;243m\e[48;5;235m▀\e[38;5;250m\e[48;5;102m▀\e[0m\e[38;5;247m█\e[38;5;244m\e[48;5;243m▀\e[38;5;241m\e[48;5;240m▀\e[38;5;237m\e[48;5;238m▀\e[0m    \e[38;5;242m▄\e[38;5;247m█\e[38;5;248m\e[48;5;247m▀\e[38;5;249m\e[48;5;248m▀\e[38;5;146m\e[48;5;110m▀\e[0m\e[38;5;110m▀\e[0m\e[0m'
  $'  \e[38;5;250m█\e[38;5;254m\e[48;5;253m▀\e[38;5;244m\e[48;5;188m▀\e[38;5;233m\e[48;5;241m▀\e[0m\e[38;5;233m██\e[48;5;234m▀▀▀\e[38;5;23m\e[48;5;237m▀\e[38;5;67m\e[48;5;31m▀\e[38;5;243m\e[48;5;66m▀\e[38;5;239m\e[48;5;238m▀\e[38;5;237m\e[48;5;236m▀\e[38;5;235m\e[48;5;234m▀\e[0m\e[38;5;234m▄\e[0m \e[38;5;237m\e[48;5;245m▀\e[38;5;246m\e[48;5;244m▀▀\e[48;5;102m▀\e[38;5;109m\e[48;5;242m▀\e[0m\e[38;5;240m▀\e[0m\e[0m'
  $'  \e[38;5;250m█\e[38;5;188m\e[48;5;252m▀\e[38;5;252m\e[48;5;250m▀\e[38;5;248m\e[48;5;247m▀\e[0m\e[38;5;234m▀\e[48;5;235m▀\e[38;5;235m\e[48;5;236m▀\e[48;5;237m▀\e[38;5;236m▀\e[48;5;238m▀\e[38;5;67m\e[48;5;240m▀\e[38;5;31m\e[48;5;74m▀\e[38;5;240m\e[48;5;24m▀\e[0m\e[38;5;235m█\e[38;5;234m█\e[38;5;233m\e[48;5;237m▀\e[0m\e[38;5;243m█\e[48;5;242m▀\e[38;5;242m\e[48;5;59m▀\e[48;5;241m▀\e[38;5;243m\e[48;5;236m▀\e[0m\e[0m'
  $'  \e[38;5;249m\e[48;5;145m▀\e[38;5;251m\e[48;5;249m▀\e[38;5;145m\e[48;5;247m▀\e[38;5;246m\e[48;5;244m▀\e[0m  \e[38;5;238m▀\e[48;5;241m▀\e[38;5;239m\e[48;5;242m▀\e[38;5;59m\e[48;5;243m▀\e[38;5;242m\e[48;5;245m▀\e[38;5;109m\e[48;5;248m▀\e[38;5;68m\e[48;5;152m▀\e[38;5;237m\e[48;5;24m▀\e[38;5;235m\e[48;5;60m▀\e[38;5;243m\e[48;5;240m▀\e[38;5;59m\e[48;5;239m▀\e[38;5;240m\e[48;5;238m▀\e[38;5;239m▀\e[0m\e[38;5;238m▀\e[0m\e[0m'
  $'  \e[38;5;109m█\e[38;5;248m\e[48;5;247m▀\e[38;5;245m\e[48;5;244m▀\e[38;5;242m\e[48;5;241m▀\e[0m   \e[38;5;238m▀\e[38;5;102m\e[48;5;244m▀\e[38;5;246m\e[48;5;248m▀\e[38;5;247m\e[48;5;249m▀\e[38;5;145m\e[48;5;250m▀\e[38;5;251m\e[48;5;252m▀\e[38;5;109m\e[48;5;253m▀\e[38;5;239m\e[48;5;238m▀\e[38;5;238m\e[48;5;236m▀\e[38;5;237m▀\e[48;5;235m▀\e[0m\e[38;5;234m▀\e[0m\e[0m'
  $'  \e[38;5;103m\e[48;5;67m▀\e[38;5;102m\e[48;5;243m▀\e[38;5;241m\e[48;5;239m▀\e[38;5;240m\e[48;5;242m▀\e[0m\e[38;5;245m▄\e[38;5;244m▄\e[38;5;102m▄\e[38;5;240m▄\e[38;5;237m▄\e[38;5;145m\e[48;5;239m▀\e[38;5;251m\e[48;5;252m▀▀\e[0m\e[38;5;252m█\e[48;5;251m▀\e[38;5;145m\e[48;5;250m▀\e[38;5;234m\e[48;5;241m▀\e[38;5;235m\e[48;5;233m▀\e[0m\e[0m'
  $'  \e[38;5;66m\e[48;5;60m▀\e[38;5;59m\e[48;5;241m▀\e[48;5;249m▀\e[38;5;250m\e[48;5;248m▀\e[38;5;248m\e[48;5;246m▀\e[38;5;245m\e[48;5;243m▀\e[38;5;242m\e[48;5;59m▀\e[38;5;239m\e[48;5;238m▀\e[0m\e[38;5;237m█\e[38;5;234m\e[48;5;235m▀\e[38;5;243m\e[48;5;233m▀\e[38;5;252m\e[48;5;248m▀\e[38;5;251m\e[48;5;250m▀\e[38;5;249m\e[48;5;248m▀\e[38;5;248m\e[48;5;245m▀\e[0m\e[38;5;242m▀\e[0m\e[0m'
  $'  \e[38;5;243m▀\e[38;5;146m▀\e[38;5;110m▀\e[38;5;247m▀\e[38;5;244m▀\e[38;5;241m▀\e[38;5;240m▀\e[38;5;238m▀\e[38;5;237m▀\e[38;5;235m▀\e[38;5;234m▀\e[38;5;235m▀\e[38;5;248m\e[48;5;238m▀\e[38;5;246m\e[48;5;241m▀\e[0m\e[38;5;237m▀\e[0m\e[0m'
)
# <<< emblem

WORD=(
  "██████╗ ██╗   ██╗███╗   ██╗██╗   ██╗███████╗██╗  ██╗"
  "██╔══██╗██║   ██║████╗  ██║██║   ██║██╔════╝╚██╗██╔╝"
  "██║  ██║██║   ██║██╔██╗ ██║██║   ██║█████╗   ╚███╔╝ "
  "██║  ██║██║   ██║██║╚██╗██║╚██╗ ██╔╝██╔══╝   ██╔██╗ "
  "██████╔╝╚██████╔╝██║ ╚████║ ╚████╔╝ ███████╗██╔╝ ██╗"
  "╚═════╝  ╚═════╝ ╚═╝  ╚═══╝  ╚═══╝  ╚══════╝╚═╝  ╚═╝"
)
WGRAD=("$C5" "$C4" "$C3" "$C2" "$C1" "$C2")
WORD_S=( # for a screen narrower than that
  "██▀█▄ ██ ██ ██▄ ██ ██ ██ ██▀▀▀ ▀█▄█▀"
  "██ ██ ██ ██ ██▀▄██ ██ ██ ██▀▀   ▄█▄ "
  "██▄█▀ ▀███▀ ██ ▀██  ▀█▀  ██▄▄▄ ██ ██"
)
WGRAD_S=("$C4" "$C2" "$C1")

show_emblem() { # the logo, drawn line by line
  [ ${#EMBLEM[@]} -gt 0 ] || return 0
  local p row w=44 art=("${EMBLEM[@]}")
  if narrow && { [ "$COLS" -lt 46 ] || [ "$ROWS" -lt 24 ]; }; then w=28; art=("${EMBLEM_S[@]}"); fi
  p=$(pad_to "$w")
  for row in "${art[@]}"; do printf '%s%s\n' "$p" "$row"; nap 0.025; done
}

word_frame() { # word_frame <noise>: the wordmark once; of 8 blocks that many are noise, 0 is the clean one
  local f=$1 p noise='█▓▒░#%&@01' i k line out ch w=52 word=("${WORD[@]}") grad=("${WGRAD[@]}")
  if narrow && [ "$COLS" -lt 52 ]; then w=36; word=("${WORD_S[@]}"); grad=("${WGRAD_S[@]}"); fi
  p=$(pad_to "$w")
  for ((i = 0; i < ${#word[@]}; i++)); do
    line=${word[i]}
    if [ "$f" -gt 0 ]; then
      out=""
      for ((k = 0; k < ${#line}; k++)); do
        ch=${line:k:1}
        if [ "$ch" != " " ] && ((RANDOM % 8 < f)); then ch=${noise:RANDOM%${#noise}:1}; fi
        out+=$ch
      done
    else out=$line; fi
    printf '%s%s%s%s\n' "$p" "${grad[i]}" "$out" "$R"
  done
}

show_word() { # the wordmark, decrypting out of noise
  local f rows=6
  if narrow && [ "$COLS" -lt 36 ]; then type_line "$C1$BD" "D U N V E X"; return 0; fi
  if narrow && [ "$COLS" -lt 52 ]; then rows=3; fi
  for f in 6 5 4 3 2 1 0; do
    [ "$SKIP" = 1 ] && f=0
    word_frame "$f"
    [ "$f" -eq 0 ] && break
    nap 0.07
    printf '\e[%dA' "$rows"
  done
}

type_line() { # type_line <colour> <text>: letters appear one by one, centred
  local c=$1 t=$2 i
  if narrow && [ ${#t} -gt "$COLS" ] && [ "$t" != "${t% *}" ]; then # over several lines
    while IFS= read -r t; do type_line "$c" "$t"; done < <(flow '' '' "$t")
    return 0
  fi
  printf '%s%s' "$(pad_to ${#t})" "$c"
  for ((i = 0; i < ${#t}; i++)); do printf '%s' "${t:i:1}"; nap 0.012; done
  printf '%s\n' "$R"
}

banner() { # the logo, the name and whose server it is
  if [ "$FANCY" != 1 ]; then
    printf '\n  DUNVEX — VPN control panel — Powered by Pedram\n\n'
    return
  fi
  cursor_off
  printf '\n'
  show_emblem
  banner_text
  cursor_on
}

banner_text() {
  printf '\n'
  show_word
  printf '\n'
  type_line "$W$BD" "P O W E R E D   B Y   P E D R A M"
  type_line "$DIM" "VPN CONTROL PANEL  ·  github.com/$REPO"
  printf '\n'
  session_line
}

session_line() { # ┌─[ root@host ]─[ OS ]─[ time ]
  local os="linux" who now
  [ -r /etc/os-release ] && os=$(. /etc/os-release && echo "${ID:-linux} ${VERSION_ID:-}")
  who="$(id -un)@$(hostname)"
  now=$(date -u '+%Y-%m-%d %H:%M UTC')
  if narrow && [ $((18 + ${#who} + ${#os} + ${#now})) -gt "$COLS" ]; then # one below the other
    [ $((8 + ${#who})) -gt "$COLS" ] && who=${who%%.*} # the host's own name, without its domain
    [ $((8 + ${#who})) -gt "$COLS" ] && who="${who:0:COLS-9}…"
    printf '  %s┌─[%s %s%s%s %s]%s\n' "$DIM" "$R" "$G" "$who" "$R" "$DIM" "$R"
    printf '  %s├─[%s %s %s]%s\n' "$DIM" "$R$C2" "$os" "$DIM" "$R" "$DIM" "$R$GR" "$now" "$DIM" "$R"
  else
    printf '  %s┌─[%s %s%s%s %s]─[%s %s %s]─[%s %s %s]%s\n' "$DIM" "$R" "$G" "$who" "$R" "$DIM" "$R$C2" "$os" "$DIM" "$R$GR" "$now" "$DIM" "$R"
  fi
  printf '  %s└─%s%s▸%s %s%s%s\n\n' "$DIM" "$R" "$C1" "$R" "$W" "${MODE_LABEL:-deploying dunvex}" "$R"
}

# ================================================================= step log
STEP_N=0
STEP_T=1
# step_head TAG label [n]: [01/07] ⟩ TAG      label .........
# On a narrow screen the dots end n columns before the line does (2 unless given: a space and the
# mark), and a label that does not fit there is left out: step_ok puts it under the tag.
step_head() {
  local tag=$1 label=$2 dots
  if narrow && [ $((COLS - 22 - ${3:-2})) -lt 36 ]; then
    dots=$((COLS - 22 - ${3:-2}))
    [ ${#label} -gt "$dots" ] && label=""
    dots=$((dots - ${#label})); [ $dots -lt 0 ] && dots=0
  else
    dots=$((36 - ${#label})); [ $dots -lt 2 ] && dots=2
  fi
  printf '  %s[%02d/%02d]%s %s%s%s %s%-7s%s %s%s %s%s%s' "$DIM" "$STEP_N" "$STEP_T" "$R" "$C2" "$AR" "$R" \
    "$G$BD" "$tag" "$R" "$W" "$label" "$DIM" "$(printf '%*s' "$dots" '' | tr ' ' '.')" "$R"
}
step_ok() {
  local note=${3:-} under='            '
  if [ "$CON" = 1 ]; then con_end "$@"; return 0; fi
  if [ "$FANCY" = 1 ] && [ $((60 + ${#note})) -gt "$COLS" ]; then # no room for the note here: it goes under the tag
    [ "$COLS" -lt 36 ] && under='    '
    [ -n "${note//[0-9s]/}" ] || note="" # the seconds alone are not worth a line
    printf '\r\e[K%s %s%s%s\n' "$(step_head "$1" "$2")" "$G" "$OK" "$R"
    [ ${#2} -gt $((COLS - 24)) ] && flow "$under" "$W" "$2"
    flow "$under" "$GR" "$note"
  else printf '\r\e[K%s %s%s%s %s%s%s\n' "$(step_head "$1" "$2")" "$G" "$OK" "$R" "$GR" "$note" "$R"; fi
}
# step_bad TAG label: the step is done, but not all of it: what is missing (in BROKEN) stands below it
BROKEN=()
step_bad() {
  local p under='            '
  [ "$COLS" -ge 36 ] || under='    '
  printf '\r\e[K%s %s%s%s\n' "$(step_head "$1" "$2")" "$RED" "$NO" "$R"
  for p in "${BROKEN[@]}"; do flow "$under  " "$RED" "$p" "$under$NO "; done
}
step_fail() {
  if [ "$CON" = 1 ]; then con_alarm "$1" "$2" "${3:-step failed}"; con_close; fi
  printf '\r\e[K%s %s%s%s\n' "$(step_head "$1" "$2")" "$RED" "$NO" "$R"
  log_show
  die "${3:-step failed}"
}
LOG_FROM=0 # where the running step's part of the log begins
log_end() { # its last lines, without what was meant for the console
  tail -c +$((LOG_FROM + 1)) "$LOG" | sed -n $'s/^\036\\$ /$ /; /^\036/!p' | tail -n 15
}
log_show() {
  local l under='  │ '
  narrow || under='      │ '
  log_end | while IFS= read -r l || [ -n "$l" ]; do flow "$under" "$DIM" "${l//[$'\t\r']/ }"; done
}
step_run() { # step_run TAG label mark seconds: the step while it runs, drawn over and over in one line
  local time free=$((COLS - 24))
  if narrow; then
    printf -v time ' %-4s' "${4}s" # one width, so that the mark stays where it is
    [ ${#2} -le "$free" ] && [ ${#2} -gt $((free - 5)) ] && time="" # a long label leaves no room for it
    printf '\r%s %s%s%s%s%s' "$(step_head "$1" "$2" $((2 + ${#time})))" "$C1" "$3" "$R$DIM" "$time" "$R"
  else printf '\r%s %s%s%s %s%ss%s' "$(step_head "$1" "$2")" "$C1" "$3" "$R" "$DIM" "$4" "$R"; fi
}

# task TAG "label" command...   runs the command with a spinner; output goes to the log
task() {
  local tag=$1 label=$2 pid i=0 t0=$SECONDS
  shift 2
  if [ "$CON" = 1 ]; then con_task "$tag" "$label" "$@"; TASK_NOTE=""; return 0; fi
  STEP_N=$((STEP_N + 1))
  : >"$LOG"
  if [ "$FANCY" != 1 ]; then
    printf '  [%02d/%02d] %s %s ... ' "$STEP_N" "$STEP_T" "$tag" "$label"
    if (trap '' HUP; "$@") >>"$LOG" 2>&1; then
      echo "ok"; broken_parts
      if [ ${#BROKEN[@]} -gt 0 ]; then printf "        $NO %s\n" "${BROKEN[@]}"; fi
      return 0
    fi
    echo "FAIL"; log_end; die "$label failed"
  fi
  cursor_off
  (trap '' HUP; "$@") >>"$LOG" 2>&1 & # it goes on to its end when the connection breaks
  pid=$!
  while kill -0 "$pid" 2>/dev/null; do
    step_run "$tag" "$label" "${SP:i++%${#SP}:1}" $((SECONDS - t0))
    sleep 0.08
  done
  cursor_on
  wait "$pid" || step_fail "$tag" "$label" "$label failed"
  broken_parts
  if [ ${#BROKEN[@]} -gt 0 ]; then step_bad "$tag" "$label"
  else t0=$((SECONDS - t0))s; pid=$(task_note); step_ok "$tag" "$label" "${pid:-$t0}"; fi
  TASK_NOTE=""
}
TASK_NOTE=""
task_note() { # the note of a step that is done; "@command" stands for what that command says now
  case $TASK_NOTE in @*) ${TASK_NOTE:1} ;; *) printf '%s' "$TASK_NOTE" ;; esac
}
broken_parts() { # what the last command went on without, in BROKEN: it says so in lines that begin with "  ! "
  local l
  BROKEN=()
  while IFS= read -r l; do BROKEN+=("$l") PROBLEMS+=("$l"); done < <(cat "$LOG" "${INFO:-/dev/null}" 2>/dev/null | sed -n 's/^  ! //p')
}
PROBLEMS=() INFO=""

human() { awk -v b="$1" 'BEGIN{s="B KB MB GB";split(s,u," ");i=1;while(b>=1024&&i<4){b/=1024;i++};printf (i==1?"%d %s":"%.1f %s"),b,u[i]}'; }

file_size() { # how large a file on the internet is, 0 when its server does not say
  curl -fsSIL --max-time 15 "$1" 2>/dev/null | tr -d '\r' | awk 'tolower($1)=="content-length:"{v=$2} END{print v+0}'
}

download() { # download <url> <file> TAG "label": live bar with size and speed
  local url=$1 out=$2 tag=$3 label=$4 total size pid w=22 fill pct t0=$SECONDS bar speed el name=$4 room head rate=1
  if [ "$CON" = 1 ]; then con_download "$@"; return 0; fi
  STEP_N=$((STEP_N + 1))
  total=$(file_size "$url")
  if [ "$FANCY" != 1 ]; then
    printf '  [%02d/%02d] %s %s ... ' "$STEP_N" "$STEP_T" "$tag" "$label"
    curl -fsSL --retry 3 -o "$out" "$url" >>"$LOG" 2>&1 || { echo FAIL; die "download failed: $url"; }
    echo "ok"; return 0
  fi
  if narrow; then # the bar (8 columns or more), the share (5) and the speed (12): as much of it as fits
    room=$((COLS - 22 - ${#label}))
    if [ $room -lt 25 ]; then name=""; room=$((COLS - 22)); fi
    if [ $room -ge 25 ]; then w=$((room - 17)); else w=$((room - 5)); rate=0; fi
    [ $w -gt 22 ] && w=22
    head=$(step_head "$tag" "$name" $room)
  fi
  cursor_off
  curl -fsSL --retry 3 -o "$out" "$url" >>"$LOG" 2>&1 &
  pid=$! FETCHING=$!
  while kill -0 "$pid" 2>/dev/null; do
    size=$(stat -c %s "$out" 2>/dev/null || echo 0)
    el=$((SECONDS - t0)); [ $el -lt 1 ] && el=1
    speed=$((size / el))
    if [ "$total" -gt 0 ]; then
      fill=$((size * w / total)); pct=$((size * 100 / total))
      bar="$C1$(printf '%*s' "$fill" '' | sed 's/ /▰/g')$DIM$(printf '%*s' $((w - fill)) '' | sed 's/ /▱/g')$R"
      if narrow; then
        printf '\r\e[K%s%s %s%3d%%%s' "$head" "$bar" "$W" "$pct" "$R"
        [ $rate = 1 ] && printf ' %s%s/s%s' "$GR" "$(human $speed)" "$R"
      else printf '\r\e[K%s %s %s%3d%%%s %s%s/s%s' "$(step_head "$tag" "$label")" "$bar" "$W" "$pct" "$R" "$GR" "$(human $speed)" "$R"; fi
    else
      printf '\r\e[K%s %s%s%s' "$(step_head "$tag" "$label" 10)" "$GR" "$(human "$size")" "$R"
    fi
    sleep 0.1
  done
  cursor_on
  FETCHING=""
  if wait "$pid"; then step_ok "$tag" "$label" "$(human "$(stat -c %s "$out")") · $((SECONDS - t0))s"
  else step_fail "$tag" "$label" "download failed: $url"; fi
}

# ================================================================= the console
# A first installation has the whole screen, laid out like a workplace: the name, every step with how
# it went (green: done, red: a problem), the code that runs as it is being written, what the commands
# print, and how far everything is. When it closes, the steps are printed as lines, so that they stay
# on the screen. A screen that is too small, or one without colours, gets the lines alone.
CON=0 ALARM=0
SAY=$'\036' # lines that begin with this are for this screen: the dunvex program says there what it does
declare -a LATER MILES NAME TAGS LABELS WEIGHTS STATES NOTES TIMES PARTS CODE CODE_TEXT CODE_WAIT OUTPUT OUTPUT_WAIT ROWS_NOW SPAN_C SPAN_T INK RAMP F
declare -A SYN

con_fits() { # colours, room, a keyboard, and no bash from before 2016
  [ "$FANCY" = 1 ] && [ "$COLS" -ge 36 ] && [ "$ROWS" -ge 16 ] && { : </dev/tty; } 2>/dev/null &&
    ((BASH_VERSINFO[0] * 100 + BASH_VERSINFO[1] >= 404))
}

con_plan() { # con_plan TAG label weight ...: the steps to come, each with its share of the whole
  TAGS=() LABELS=() WEIGHTS=() STATES=() NOTES=() TIMES=()
  while [ $# -gt 0 ]; do
    TAGS+=("$1") LABELS+=("$2") WEIGHTS+=("$3") STATES+=(wait) NOTES+=("") TIMES+=("")
    shift 3
  done
  STEP_T=${#TAGS[@]}
}

con_size() { # where everything goes on a screen of this size
  if [ "$COLS" -ge 60 ] && [ "$ROWS" -ge 30 ]; then NAME=("${WORD[@]}") NW=52 NY=2 HEAD=10
  elif [ "$COLS" -ge 38 ] && [ "$ROWS" -ge 20 ]; then NAME=("${WORD_S[@]}") NW=36 NY=2 HEAD=6
  else NAME=("D U N V E X") NW=11 NY=1 HEAD=2; fi
  NX=$(((COLS - NW) / 2 + 1)) PAD=4
  [ $PAD -lt $NX ] || PAD=$((NX - 1))
  BODY=$((ROWS - HEAD - 4)) # without a line above it, and a line, the bar and the last row below it
  [ $BODY -ge 1 ] || BODY=1
  if [ "$COLS" -ge 76 ]; then # the steps on the left, the code on the right with the output below it
    LW=$((COLS * 42 / 100)); [ $LW -le 48 ] || LW=48
    LH=$BODY RX=$((LW + 5)) RW=$((COLS - LW - 5)) RY=$((HEAD + 2)) RH=$BODY
  else # on a phone: all steps side by side, below them the one that runs with its parts, then the code and the output
    LW=$((COLS - 2)) RX=2 RW=$((COLS - 2)) PER=$(((COLS - 2) / 11))
    LH=$(((${#TAGS[@]} + PER - 1) / PER)); con_lost; LH=$((LH + REPLY))
    if [ $NOW -ge 0 ]; then
      if [ "${WEIGHTS[NOW]}" -lt 30 ]; then LH=$((LH + 2)); elif [ $BODY -lt 36 ]; then LH=$((LH + 5)); else LH=$((LH + 9)); fi
    fi
    [ $LH -le $((BODY - 4)) ] || LH=$((BODY - 4))
    [ $LH -ge 1 ] || LH=1
    RY=$((HEAD + 3 + LH)) RH=$((BODY - LH - 1)); [ $RH -ge 0 ] || RH=0
  fi
  CH=0; [ $RH -lt 10 ] || CH=$((RH * 11 / 20)) # rows for the code; with fewer than 10, code and output share one place
  OY=$((RY + CH + (CH > 0))) OH=$((RH - CH - (CH > 0)))
  printf -v DASH '%*s' "$COLS" ''
  FULL=${DASH// /█} DOTS=${DASH// /·} BLANK=$DASH DASH=${DASH// /─}
}

con_paint() { # its colours: green, and red once it has stopped at a problem
  if [ "$ALARM" = 0 ]; then INK=(255 194 157 120 84 48) RAMP=(22 28 35 41 48 84 121 158)
  else INK=(255 224 217 210 203 196) RAMP=(52 88 124 160 196 203 210 224); fi
}

at() { B+=$'\e['"$1;$2H$3"; } # at row column text: into the next picture

flush() { # the picture goes out in one piece, with a question that the terminal answers once it has it
  [ -n "$B" ] || return 0
  if [ $DEAF -ge 3 ]; then B="" NEW=1; return 0; fi # nobody takes them now (the phone shows another app): the work goes on without pictures
  printf '\e[?2026h%s\e[?2026l' "$B"; B=""
  if [ $ASK = 1 ]; then printf '\e[5n'; ASKED=$((ASKED + 1)); fi
}

con_pause() { # con_pause seconds: the time between two pictures; on a slow line, until it has carried the last ones
  local k rc n=0
  while :; do
    k="" rc=0
    IFS= read -rsd '' -t "$1" k </dev/tty 2>/dev/null || rc=$?
    [ $STOP = 0 ] || exit $STOP
    [ $rc -gt 128 ] || [ -n "$k" ] || sleep "$1"
    KEYS+=$k
    while [[ $KEYS == *$'\e[0n'* ]]; do KEYS=${KEYS/$'\e[0n'/}; ASKED=$((ASKED - 1)) ASK=1 HEARD=1 DEAF=0; done
    case $KEYS in '' | $'\e' | $'\e[' | $'\e[0') ;; *) SKIP=1 KEYS="" ;; esac # any key: no more pauses for the eye
    [ $ASK = 1 ] && [ $ASKED -gt 3 ] || return 0
    n=$((n + 1))
    [ $n -ge 12 ] || continue
    if [ $HEARD = 1 ]; then DEAF=$((DEAF + 1)); else ASK=0; fi
    return 0
  done
}

# ---------------------------------------------------------------- the name
con_name() { # con_name [row]: the name, and its author below it, as wide as the name
  local y=${1:-$NY} i n=${#NAME[@]}
  for ((i = 0; i < n; i++)); do at $((y + i)) $((NX - PAD)) "${BLANK:0:PAD}${F[INK[(2 * i + 1) * 3 / n]]}${NAME[i]}${BLANK:0:PAD}"; done
  con_author $((y + n + (n > 3))) 99
}

con_author() { # con_author row letters: as many letters of the line below the name, with a rule on both sides where there is room
  local t="P O W E R E D   B Y   P E D R A M" x side
  [ ${#NAME[@]} -gt 1 ] || t="POWERED BY PEDRAM"
  x=$(((COLS - ${#t}) / 2 + 1)) side=$((x - NX - 2))
  at "$1" $x "${F[255]}$BD${t:0:$2}$K"
  [ "$2" -ge ${#t} ] && [ $side -gt 2 ] || return 0
  at "$1" "$NX" "${F[RAMP[2]]}${DASH:0:side}"
  at "$1" $((x + ${#t} + 2)) "${DASH:0:NX + NW - x - ${#t} - 2}"
}

con_glitch() { # con_glitch strength [row]: the name as a disturbed screen has it: slices moved, the colours apart
  local s=$1 y=${2:-$NY} i k d g l out c was n=${#NAME[@]} w=$((NW + 2 * PAD)) x='█▓▒░#%&@$<>/\' cy=${F[51]} pk=${F[199]}
  [ "$ALARM" = 0 ] || cy=${F[208]} pk=${F[196]}
  for ((i = 0; i < n; i++)); do
    d=0 g=$((1 + RANDOM % 2)) out="" was=""
    [ $((RANDOM % 3)) = 0 ] || d=$((RANDOM % (2 * s + 1) - s))
    [ $d -ge $((2 - PAD)) ] || d=$((2 - PAD)); [ $d -le $((PAD - 2)) ] || d=$((PAD - 2))
    l="${BLANK:0:PAD + 4 + d}${NAME[i]}${BLANK:0:PAD + 4 - d}"
    for ((k = 4; k < w + 4; k++)); do
      if [ "${l:k:1}" != " " ]; then c=${F[INK[(2 * i + 1) * 3 / n]]}; [ "$c" = "$was" ] || out+=$c; out+=${l:k:1} was=$c
      elif [ "${l:k + g:1}" != " " ]; then [ "$cy" = "$was" ] || out+=$cy; out+=${l:k + g:1} was=$cy
      elif [ "${l:k - g:1}" != " " ]; then [ "$pk" = "$was" ] || out+=$pk; out+=${l:k - g:1} was=$pk
      else out+=" "; fi
    done
    at $((y + i)) $((NX - PAD)) "$out"
    if [ $n -gt 1 ] && [ $((RANDOM % (9 - s))) = 0 ]; then # a torn piece
      out="" k=$((6 + RANDOM % 16)) d=$((RANDOM % (NW - 20)))
      while [ $k -gt 0 ]; do out+=${x:RANDOM % ${#x}:1}; k=$((k - 1)); done
      at $((y + i)) $((NX + d)) "${F[INK[RANDOM % 6]]}$out"
    fi
  done
}

# ---------------------------------------------------------------- the steps
con_mark() { # con_mark state: its sign, in REPLY
  case $1 in
    ok) REPLY="${F[48]}✔" ;; bad | stop) REPLY="${F[203]}✖" ;;
    run) REPLY="${F[194]}${SP:T % 10:1}" ;; *) REPLY="${F[237]}·" ;;
  esac
}

con_short() { # con_short text width: a name that is too long, without what matters least, in REPLY
  REPLY=$1
  [ ${#REPLY} -le "$2" ] || REPLY=${REPLY%% (*}
  [ ${#REPLY} -le "$2" ] || REPLY=${REPLY#*   } # of a file, its size
  [ ${#REPLY} -le "$2" ] || [[ $REPLY != *": "*": "* ]] || REPLY="${REPLY%%: *}: ${REPLY##*: }" # of an error, who and why
  [ ${#REPLY} -le "$2" ] || [ "$2" -ge 24 ] || { REPLY=${REPLY%% *}; REPLY=${REPLY%:}; }
  [ ${#REPLY} -le "$2" ] || REPLY="${REPLY:0:$2 - 1}…"
}

con_lost() { # how many parts of the other steps did not work, in REPLY: a narrow screen keeps them in sight, two at most
  local p n=0
  for p in "${PARTS[@]}"; do case $p in "$NOW|"*) ;; *"|bad|"*) n=$((n + 1)) ;; esac; done
  REPLY=$((n > 2 ? 2 : n))
}

con_step() { # con_step i: that step as one line
  local s=${STATES[$1]} time=${TIMES[$1]} room=$((LW - 16)) c1 c2 text
  case $s in
    ok) c1=${F[48]} c2=${F[250]} ;;
    bad | stop) c1=${F[203]}$BD c2=${F[217]} ;;
    run) c1=${F[231]}$BD c2=${F[255]} time=$((SECONDS - T0))s ;;
    *) c1=${F[241]} c2=${F[238]} ;;
  esac
  [ "$1" != $FLASH ] || [ $T -gt $((FLASHED + 2)) ] || c1=$'\e[48;5;48m'"${F[16]}$BD" # the moment it is done
  con_short "${LABELS[$1]}" $room; text=$REPLY
  con_mark "$s"
  printf -v text '%s %s%-7s%s %s%s%*s%s%6s' "$REPLY" "$c1" "${TAGS[$1]}" "$K" "$c2" "$text" $((room - ${#text})) '' "${F[240]}" "$time"
  rows[r]=$text r=$((r + 1))
}

con_piece() { # con_piece "state|name" width: a part of a step, in REPLY; one that is being fetched with how much of it is here
  local s=${1%%|*} w=$2 time="" c text
  case $s in ok) c=${F[71]} ;; bad) c=${F[203]} ;; *) c=${F[194]}; [ $PCT = 0 ] || time=" $((PCT / 10))%" ;; esac
  con_short "${1#*|}" $((w - ${#time})); text=$REPLY
  con_mark "$s"
  printf -v REPLY '%s %s%s%*s%s%s' "$REPLY" "$c" "$text" $((w - ${#time} - ${#text})) '' "${F[250]}" "$time"
}

con_grid() { # on a phone: all steps side by side, what did not work, and the step that runs with its parts in one column or two
  local i j=0 s c text line="" n=${#TAGS[@]} mine=() lost=0 p w
  for ((i = 0; i < n; i++)); do
    s=${STATES[i]}
    case $s in ok) c=${F[48]} ;; bad | stop) c=${F[203]}$BD ;; run) c=${F[231]}$BD ;; *) c=${F[241]} ;; esac
    [ $i != $FLASH ] || [ $T -gt $((FLASHED + 2)) ] || c=$'\e[48;5;48m'"${F[16]}$BD"
    con_mark "$s"
    printf -v text '%s %s%-7s%s  ' "$REPLY" "$c" "${TAGS[i]}" "$K"
    line+=$text j=$((j + 1))
    if [ $j = $PER ] || [ $i = $((n - 1)) ]; then rows[r]=$line${BLANK:0:LW - j * 11}; r=$((r + 1)) j=0 line=""; fi
  done
  for p in "${PARTS[@]}"; do
    case $p in
      "$NOW|"*) mine+=("${p#*|}") ;;
      *"|bad|"*) if [ $lost -lt 2 ]; then lost=$((lost + 1)); con_piece "${p#*|}" $((LW - 2)); rows[r]=$REPLY r=$((r + 1)); fi ;;
    esac
  done
  [ $NOW -ge 0 ] || return 0
  con_step $NOW
  n=${#mine[@]} i=$((LH - r))
  [ $i -gt 0 ] || return 0
  if [ $n -le $i ] && [ $WANT -le $i ]; then # one below the other
    for p in "${mine[@]}"; do con_piece "$p" $((LW - 4)); rows[r]="  $REPLY" r=$((r + 1)); done
    return 0
  fi
  j=$((n > 2 * i ? n - 2 * i : 0)) w=$((LW / 2 - 3)) n=$i # two columns; without room for all, the first ones go
  for ((; i > 0; i--, j++)); do
    line="" p=${mine[j]:-}
    if [ -n "$p" ]; then con_piece "$p" $w; line=" $REPLY"; else line=${BLANK:0:w + 3}; fi
    p=${mine[j + n]:-}
    if [ -n "$p" ]; then con_piece "$p" $w; line+=" $REPLY"; else line+=${BLANK:0:w + 3}; fi
    rows[r]=$line${BLANK:0:LW - 2 * w - 6} r=$((r + 1))
  done
}

con_steps() { # the steps, each with its parts below it; without room for all of them, those of the oldest steps go
  local i j=0 r=0 n=${#TAGS[@]} m=${#PARTS[@]} rows=() from=0 end=0 text s over
  over=$((n + m - LH))
  if [ $RX = 2 ]; then con_grid; n=0; fi
  for ((i = 0; i < n; i++)); do
    con_step $i
    while [ $j -lt $m ] && [ "${PARTS[j]%%|*}" = "$i" ]; do
      text=${PARTS[j]#*|}; j=$((j + 1)) s=${text%%|*}
      if [ $over -gt 0 ] && [ "$i" != "$NOW" ] && [ "$s" != bad ]; then over=$((over - 1)); continue; fi
      con_piece "$text" $((LW - 4)); rows[r]="  $REPLY" r=$((r + 1))
    done
    [ "$i" != "$NOW" ] || end=$r
  done
  if [ $r -gt "$LH" ]; then # the part of the list around the step that runs
    from=$((end + 1 - LH)); [ $from -le $((r - LH)) ] || from=$((r - LH)); [ $from -ge 0 ] || from=0
  fi
  for ((i = 0; i < LH; i++)); do
    text=${rows[i + from]:-}
    if [ -z "$text" ] || [ $i -ge $OPEN ]; then text=${BLANK:0:LW}; fi
    [ "${ROWS_NOW[i]:-}" = "$text" ] || at $((HEAD + 2 + i)) 2 "$K$text"
    ROWS_NOW[i]=$text
  done
}

# ---------------------------------------------------------------- the code
con_spans() { # con_spans line: its pieces with the colours an editor gives them, in SPAN_T and SPAN_C; its length in REPLY
  local s=$1 t c was="" n=-1
  local blank='^[[:space:]]+' note='^(#|//|--)([[:space:]].*)?$' str='^("([^"\\]|\\.)*"?|'"'[^']*'?"'|`[^`]*`?)' num='^[0-9]+' word='^[A-Za-z_][A-Za-z0-9_]*'
  local var='^\$(\{[^}]*\}|[A-Za-z0-9_]+|[@#?*!$-])' other='^[^][:space:]A-Za-z0-9_"$`'"'"'#/-]+'
  SPAN_T=() SPAN_C=() SPAN_OF=$1
  while [ -n "$s" ]; do
    if [[ $s =~ $blank ]]; then t=${BASH_REMATCH[0]} c=$was
    elif [[ $s =~ $note ]]; then t=$s c=note
    elif [[ $s =~ $str ]]; then t=${BASH_REMATCH[0]} c=text
    elif [[ $s =~ $var ]]; then t=${BASH_REMATCH[0]} c=name
    elif [[ $s =~ $num ]]; then t=${BASH_REMATCH[0]} c=num
    elif [[ $s =~ $word ]]; then
      t=${BASH_REMATCH[0]} c=plain
      case " if then else elif fi for while until do done case esac in local return break continue func range var const type struct switch default defer nil true false import package " in *" $t "*) c=key ;; esac
      if [ $c = plain ] && [ "${s:${#t}:1}" = "(" ]; then c=call; fi
      if [ $c = plain ] && [[ $t =~ ^[A-Z][A-Z]+$ ]]; then c=key; fi # SQL
    elif [[ $s =~ $other ]]; then t=${BASH_REMATCH[0]} c=sign
    else t=${s:0:1} c=sign; fi
    s=${s:${#t}}
    if [ "$c" = "$was" ] && [ $n -ge 0 ]; then SPAN_T[n]+=$t
    else n=$((n + 1)); SPAN_T[n]=$t SPAN_C[n]=${c:-plain} was=${c:-plain}; fi
  done
  REPLY=${#1}
}

con_line() { # con_line letters width: the line of con_spans up to that letter, as wide as that, in REPLY
  local i left=$1 out="" t
  [ "$left" -le "$2" ] || left=$2
  local room=$(($2 - left))
  for ((i = 0; i < ${#SPAN_T[@]} && left > 0; i++)); do
    t=${SPAN_T[i]:0:left}
    out+=${SYN[${SPAN_C[i]}]}$t left=$((left - ${#t}))
  done
  REPLY=$out${BLANK:0:left + room}
}

con_text() { # con_text line letters width: a line of code up to that letter, in REPLY
  [ "$1" = "$SPAN_OF" ] || con_spans "$1"
  con_line "$2" "$3"
}
con_open_code() { # con_open_code file what: another piece of code comes into the editor
  CODE=() CODE_TEXT=() CODE_WAIT=() LINE="" LINE_AT=0 LINE_LEN=-1 CODE_TOP=0 CODE_NAME=$1 CODE_WHAT=${2:-}
  [ $CH = 0 ] || CODE_NEW=1
}

con_title() { # con_title row column width name what: a line across with a name in it
  local t="$4" w=$3 u=${5:+ › $5}
  [ $((${#t} + ${#u} + 5)) -le $w ] || u=""
  at "$1" "$2" "${F[238]}─ ${F[250]}$t${F[242]}$u ${F[238]}${DASH:0:w - ${#t} - ${#u} - 3}"
}

con_write() { # the code is written: fast while much is waiting, then at the speed of a hand
  local n=$((12 + ${#CODE_WAIT[@]} * 3)) from=${#CODE[@]} g=5 w i row k
  [ $CH -gt 0 ] || return 0
  [ $CALM = 0 ] || n=$((4 + RANDOM % 8))
  [ $NOW -lt 0 ] || [ "${WEIGHTS[NOW]}" -gt 3 ] || n=$((n * 3)) # a short step
  w=$((RW - g))
  while [ $n -gt 0 ]; do
    if [ $LINE_LEN -lt 0 ]; then
      [ ${#CODE_WAIT[@]} -gt 0 ] || break
      LINE=${CODE_WAIT[0]} LINE_LEN=${#CODE_WAIT[0]} LINE_AT=0 CODE_WAIT=("${CODE_WAIT[@]:1}")
    fi
    k=$((LINE_LEN - LINE_AT)); [ $k -le $n ] || k=$n
    LINE_AT=$((LINE_AT + k)) n=$((n - k - 1))
    if [ $LINE_AT -ge $LINE_LEN ] && { [ ${#CODE_WAIT[@]} -gt 0 ] || [ $LINE_LEN = 0 ]; }; then # the last line stays under the cursor
      con_text "$LINE" $LINE_LEN $w; CODE+=("$REPLY") CODE_TEXT+=("$LINE") LINE_LEN=-1
    elif [ $LINE_AT -ge $LINE_LEN ]; then break; fi
  done
  row=$((${#CODE[@]} - CODE_TOP)) # where the cursor is
  if [ $row -ge $CH ]; then CODE_TOP=$((${#CODE[@]} - CH / 2)) CODE_NEW=1; fi
  if [ $CODE_NEW = 1 ]; then
    CODE_NEW=0 from=$CODE_TOP; con_code_frame
    if [ $w != $CODE_W ]; then # they were made for another width
      CODE_W=$w
      for ((i = from; i < ${#CODE[@]}; i++)); do con_text "${CODE_TEXT[i]}" ${#CODE_TEXT[i]} $w; CODE[i]=$REPLY; done
    fi
  fi
  for ((i = from; i < ${#CODE[@]}; i++)); do
    printf -v k '%3d  ' $((i + 1))
    at $((RY + i - CODE_TOP)) $RX "${F[238]}$k${CODE[i]}"
  done
  row=$((RY + ${#CODE[@]} - CODE_TOP))
  printf -v k '%3d  ' $((${#CODE[@]} + 1))
  if [ $LINE_LEN -ge 0 ]; then con_text "$LINE" $LINE_AT $w; else REPLY=${BLANK:0:w} LINE_AT=0; fi
  row="$row;$RX;$K${F[250]}$k$REPLY"
  if [ "$row" != "$CURSOR_ROW" ]; then at $((RY + ${#CODE[@]} - CODE_TOP)) $RX "${row#*;*;}"; CURSOR_ROW=$row BLINK=0; fi
  BLINK=$((BLINK + 1)) i=$((LINE_AT < w ? LINE_AT : w - 1)) # the cursor stands while it writes and blinks while it waits
  if [ $((BLINK / 5 % 2)) = 0 ]; then k=$'\e[48;5;48m '"$K"; else k=" "; fi
  at $((RY + ${#CODE[@]} - CODE_TOP)) $((RX + g + i)) "$k"
}

con_code_frame() { # an empty editor with the name of what is in it
  local i
  con_title $((RY - 1)) $RX $RW "$CODE_NAME" "$CODE_WHAT"
  for ((i = 0; i < CH; i++)); do at $((RY + i)) $RX "$K${BLANK:0:RW}"; done
  CURSOR_ROW=""
}

# ---------------------------------------------------------------- the output
con_say() { # con_say c|o|$|e|g text: a line of code, of output, a command, an error, or good news
  local l=${2//$'\t'/  }
  l=${l//[^[:print:]]/}
  if [ "$1" = c ] && [ $CH -gt 0 ]; then CODE_WAIT+=("$l"); else OUTPUT_WAIT+=("$1$l"); fi
}

con_later() { # con_later function ...: what to write when a step takes longer than its own code
  local f l
  for f; do
    LATER+=("@install.sh $f")
    while IFS= read -r l; do LATER+=("|$l"); done < <(declare -f "$f")
  done
}
con_more() { # the code goes on for as long as the work does
  local l
  [ ${#LATER[@]} -gt 0 ] && [ $NOW -ge 0 ] && [ "${STATES[NOW]}" = run ] || return 0
  if [ $CH -gt 0 ]; then [ ${#CODE_WAIT[@]} = 0 ] && [ $LINE_AT -ge $LINE_LEN ] || return 0
  elif [ ${#OUTPUT_WAIT[@]} -gt 0 ] || [ -n "$LIVE$TYPING" ]; then STILL=0; return 0; fi
  l=${LATER[LATER_AT]}
  if [ "${l:0:1}" = "@" ]; then # the next function, after a moment; below this one when it is of the same file
    STILL=$((STILL + 1))
    [ $STILL -ge $((CH > 0 ? 9 : 25)) ] || return 0
    STILL=0 CALM=1 l=${l:1}
    if [ "${l%% *}" = "$CODE_NAME" ]; then
      CODE_WHAT=${l#* }
      con_say c ""
      [ $CH = 0 ] || con_title $((RY - 1)) $RX $RW "$CODE_NAME" "$CODE_WHAT"
    else con_open_code "${l%% *}" "${l#* }"; fi
  else con_say c "${l:1}"; fi
  LATER_AT=$(((LATER_AT + 1) % ${#LATER[@]}))
}
con_type() { # code in the place of the output is written there too, letter by letter; the line under the cursor in TYPING
  local l n=$((14 + ${#OUTPUT_WAIT[@]} * 4))
  [ $CALM = 0 ] || n=$((4 + RANDOM % 8))
  [ $NOW -lt 0 ] || [ "${WEIGHTS[NOW]}" -gt 3 ] || n=$((n * 3))
  TYPING=""
  while [ $n -gt 0 ] && [ ${#OUTPUT_WAIT[@]} -gt 0 ] && [ "${OUTPUT_WAIT[0]:0:1}" = c ]; do
    l=${OUTPUT_WAIT[0]:1}
    if [ $((${#l} - TYPED)) -gt $n ]; then TYPED=$((TYPED + n)) TYPING=$l; return 0; fi
    n=$((n - ${#l} + TYPED - 1)) TYPED=0
    OUTPUT+=("c$l") OUTPUT_WAIT=("${OUTPUT_WAIT[@]:1}")
  done
}

con_output() { # what the commands print comes in below, the newest line at the bottom
  local i a l t n=${#OUTPUT_WAIT[@]} live=0 title=output
  if [ $n = 0 ] && [ "$LIVE" = "$LIVE_WAS" ] && [ "${1:-}" != all ]; then return 0; fi
  LIVE_WAS=$LIVE
  if [ $n -gt 0 ] && [ "${OUTPUT_WAIT[0]:0:1}" = c ]; then con_type
  elif [ $n -gt 0 ]; then
    n=$((1 + n / 5)); [ $n -le $((OH + 1)) ] || { OUTPUT_WAIT=("${OUTPUT_WAIT[@]:n - OH - 1}"); n=$((OH + 1)); }
    for ((i = 0; i < n && ${#OUTPUT_WAIT[@]} > 0; i++)); do
      [ "${OUTPUT_WAIT[0]:0:1}" != c ] || break
      OUTPUT+=("${OUTPUT_WAIT[0]}") OUTPUT_WAIT=("${OUTPUT_WAIT[@]:1}")
    done
  fi
  [ ${#OUTPUT[@]} -le 120 ] || OUTPUT=("${OUTPUT[@]: -60}")
  [ -z "$LIVE$TYPING" ] || live=1
  n=${#OUTPUT[@]}
  for ((i = 0; i < OH; i++)); do
    a=$((n - 1 - i + live)) t=o l=""
    if [ $i = 0 ] && [ -n "$TYPING" ]; then t=t l=$TYPING
    elif [ $i = 0 ] && [ $live = 1 ]; then t=l l=$LIVE
    elif [ $a -ge 0 ] && [ $a -lt $n ]; then t=${OUTPUT[a]:0:1} l=${OUTPUT[a]:1}; fi
    case $t in
      '$' | '>') l="$t $l"; l=${l:0:RW}; l="${F[48]}$t ${F[255]}${l:2}${BLANK:0:RW - ${#l}}" ;;
      e) l=${l:0:RW}; l="${F[203]}$l${BLANK:0:RW - ${#l}}" ;;
      g) l=${l:0:RW}; l="${F[48]}$l${BLANK:0:RW - ${#l}}" ;;
      l) l=${l:0:RW}; l="${F[194]}$l${BLANK:0:RW - ${#l}}" ;;
      c) con_text "$l" ${#l} $RW; l=$REPLY ;;
      t) con_text "$l" $TYPED $RW; l=$REPLY$'\e['"$((OY + OH - 1));$((RX + (TYPED < RW ? TYPED : RW - 1)))H"$'\e[48;5;48m '"$K" ;;
      *) l=${l:0:RW}; l="${F[i < 2 ? 194 : i < 4 ? 151 : i < 7 ? 108 : 65]}$l${BLANK:0:RW - ${#l}}" ;;
    esac
    at $((OY + OH - 1 - i)) $RX "$l"
  done
  if [ $CH = 0 ] && [ $OH -gt 0 ]; then # its title says what it holds now
    if [ -n "$TYPING" ] || { [ $n -gt 0 ] && [ "${OUTPUT[n - 1]:0:1}" = c ] && [ -z "$LIVE" ]; }; then title="$CODE_NAME|$CODE_WHAT"; fi
    if [ "$title" = "$TITLE" ]; then :; elif [ "$title" = output ]; then con_title $((OY - 1)) $RX $RW output; else con_title $((OY - 1)) $RX $RW "$CODE_NAME" "$CODE_WHAT"; fi
    TITLE=$title
  fi
}

# ---------------------------------------------------------------- how far it is
con_share() { # how far everything is, in thousandths, in REPLY
  local i sum=0 all=0 t
  for ((i = 0; i < ${#TAGS[@]}; i++)); do
    all=$((all + WEIGHTS[i]))
    case ${STATES[i]} in
      ok | bad) sum=$((sum + WEIGHTS[i] * 1000)) ;;
      run) # what it says of itself; or else its time, which comes nearer to the end but not to it
        t=$((SECONDS - T0))
        if [ $PART -ge 0 ]; then sum=$((sum + WEIGHTS[i] * PART))
        elif [ ${#MILES[@]} -gt 0 ]; then # its parts are known, and about how long each of them takes
          local at=${MILES[MILE]} to=${MILES[MILE + 1]:-1000}
          t=$((SECONDS - MILE_T0))
          sum=$((sum + WEIGHTS[i] * (at + (to - at) * 9 * t / (10 * (t + 1 + (to - at) / 20)))))
        else sum=$((sum + WEIGHTS[i] * 900 * t / (t + 1 + WEIGHTS[i]))); fi ;;
    esac
  done
  REPLY=$((all ? sum / all : 0))
}

con_bar() { # the bar moves up to where the work is, and never back
  local w=$((COLS - 9)) fill i c s="" was=$SHARE
  con_share; [ "$REPLY" -le $GOAL ] || GOAL=$REPLY
  [ $SHARE -ge $GOAL ] || SHARE=$((SHARE + (GOAL - SHARE + 6) / 7))
  [ $was != $SHARE ] || [ "${1:-}" = all ] || return 0
  fill=$((w * SHARE / 1000))
  for ((i = 0; i < 8; i++)); do c=$((fill * (i + 1) / 8 - fill * i / 8)); s+=${F[RAMP[i]]}${FULL:0:c}; done
  for c in "${F[RAMP[5]]}▓" "${F[RAMP[3]]}▒" "${F[RAMP[1]]}░"; do
    if [ $fill -lt $w ]; then s+=$c fill=$((fill + 1)); fi
  done
  printf -v c '%4d%%' $((SHARE / 10))
  at $((ROWS - 1)) 2 "$s${F[236]}${DOTS:0:w - fill} ${F[255]}$BD$c$K"
}

con_foot() { # the last row, like an editor's: what it does, whose server, how many steps, how long
  local t=$((SECONDS - BEGAN)) left=$WHERE right n=0 i mode=" INSTALL " c=48
  for i in "${STATES[@]}"; do [ "$i" = wait ] || n=$((n + 1)); done
  printf -v right '%d/%d   %02d:%02d ' $n ${#TAGS[@]} $((t / 60)) $((t % 60))
  [ "$right" != "$FOOT" ] || [ "${1:-}" = all ] || return 0
  [ "$ALARM" = 0 ] || mode=" STOPPED " c=196
  FOOT=$right i=$((COLS - 13 - ${#right}))
  while [ ${#left} -gt $i ] && [[ $left == *"   "* ]]; do left=${left%   *}; done
  [ $i -ge 1 ] || i=1
  left=${left:0:i}
  i=$((COLS - 11 - ${#left} - ${#right})); [ $i -ge 0 ] || i=0
  at "$ROWS" 1 $'\e[48;5;'"${c}m${F[16]}$BD$mode"$'\e[0;48;5;235m'"${F[248]}  $left${BLANK:0:i}${F[255]}$right"$'\e[K'"$K"
}

# ---------------------------------------------------------------- the whole
con_all() { # the picture from nothing
  local i
  ROWS_NOW=() FOOT="" CODE_NEW=1
  con_size; con_paint
  B+=$K$'\e[2J'
  con_name
  at $((HEAD + 1)) 2 "${F[238]}${DASH:0:COLS - 2}"; at $((ROWS - 2)) 2 "${DASH:0:COLS - 2}"
  if [ $RX -gt 2 ]; then
    for ((i = 0; i < BODY; i++)); do at $((HEAD + 2 + i)) $((LW + 3)) "│"; done
    at $((HEAD + 1)) $((LW + 3)) "┬─"; at $((ROWS - 2)) $((LW + 3)) "┴"
    [ $CH = 0 ] || at $((OY - 1)) $((LW + 3)) "├─"
  fi
  if [ $OH -gt 0 ]; then con_title $((OY - 1)) $RX $RW output; TITLE=output; con_output all; fi
  con_steps; con_bar all; con_foot all
}

con_part() { # "• a part ..." begins one, "  ✓ what" ends it well and "  ! why" does not; false for any other line
  local n=${#PARTS[@]} l=$1 was="" i
  case $l in '• '*' ...' | '  ✓ '* | '  ! '*) ;; *) return 1 ;; esac
  if [ $n -gt 0 ] && [[ ${PARTS[n - 1]} == "$NOW|run|"* ]]; then n=$((n - 1)); was=${PARTS[n]#*|run|}; fi
  case $l in
    '• '*)
      if [ -n "$was" ]; then PARTS[n]="$NOW|ok|$was" n=$((n + 1)); fi
      if [ $BEGUN -gt 0 ] && [ $((MILE + 1)) -lt ${#MILES[@]} ]; then MILE=$((MILE + 1)) MILE_T0=$SECONDS; fi
      BEGUN=$((BEGUN + 1))
      con_say o "${l#• }"
      l=${l#• }; l=${l% ...}; l=${l#Downloading }; l=${l#Turning on the }; l=${l#Waiting for }
      PARTS[n]="$NOW|run|${l#the }" ;;
    '  ✓ '*)
      l=${l:4}; con_say g "$OK $l"; l=${l%%, *} l=${l%% · *}
      if [ -z "$was" ]; then # of a part that seemed over: it was the first one that has this name
        for ((i = 0; i < n; i++)); do [[ ${PARTS[i]} != "$NOW|ok|"*"${l%% *}"* ]] || { n=$i; break; }; done
      elif [[ $l == [[:lower:]]*' '*' '* ]]; then l=$was; fi # a sentence: the part's own name says more
      PARTS[n]="$NOW|ok|$l" DONE=$((DONE + 1)) ;;
    *) l=${l:4}; con_say e "$NO $l"
      PARTS[n]="$NOW|bad|$l" PROBLEMS+=("$l") DONE=$((DONE + 1)) SHOCK=5 ;;
  esac
  PCT=0 LIVE=""
}

con_forget() { LATER=() LATER_AT=0 LATE=0 STILL=0 CALM=0; } # another part has its own code
con_told() { # con_told line: what the dunvex program says for this screen: a command, code, or how much of a file is here
  local l=$1 t
  case $l in
    '$ '*) con_say '$' "${l:2}" ;;
    '> '*)
      l=${l:2}
      if [ $((${#l} + 2)) -gt $RW ]; then t=${l#*://}; l="GET ${t%%/*}/…/${l##*/}"; fi # the name of the file says the most
      con_say '>' "$l" ;;
    '@ '*) l=${l:2}; con_forget; con_open_code "${l%% *}" "${l#* }" ;;
    '+ '*) LATE=1; LATER+=("@${l:2}") ;; # for later
    '| '*) if [ $LATE = 1 ]; then LATER+=("|${l:2}"); else con_say c "${l:2}"; fi ;;
    '%'*)
      [[ $l =~ ^'% '([0-9]+)' '([1-9][0-9]*)$ ]] || return 0
      PCT=$((BASH_REMATCH[1] * 1000 / BASH_REMATCH[2])); con_live "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" ;;
  esac
}

con_live() { # con_live got total: a download as a line that changes
  local w=$((RW - 26)) f t
  [ $w -le 30 ] || w=30
  [ $w -ge 6 ] || w=6
  f=$(($1 * w / $2)); [ $f -le $w ] || f=$w; [ $f -ge 0 ] || f=0
  con_mb "$1"; t=${REPLY% MB}; con_mb "$2"
  printf -v LIVE '[%s%s]%4d%%  %s/%s' "${FULL:0:f}" "${DOTS:0:w - f}" $(($1 * 100 / $2)) "$t" "$REPLY"
  LIVE=${LIVE//█/=}
}

con_read() { # what the running command has written since the last picture
  local l
  if [ -n "$INFO" ] && [ $INFO_OPEN = 0 ] && [ -r "$INFO" ]; then exec 8<"$INFO"; INFO_OPEN=1; fi
  if [ $INFO_OPEN = 1 ]; then # the page with the login data: its parts are shown, and nothing else of it
    while IFS= read -r -u 8 l || { INFO_REST+=$l; false; }; do con_part "$INFO_REST$l" || true; INFO_REST=""; done
  fi
  while IFS= read -r -u 7 l || { LOG_REST+=$l; false; }; do
    l=$LOG_REST$l LOG_REST=""; l=${l%$'\r'}; l=${l##*$'\r'}
    if [[ $l == "$SAY"* ]]; then con_told "${l:1}"
    elif ! con_part "$l" && [ -n "${l// /}" ]; then
      case $l in # the mirror's address and words that are always the same take the room of what differs
        'Get:'* | 'Hit:'* | 'Ign:'*) l="${l%% *} ${l#* * }" ;;
        'Selecting previously unselected package '*) l="Selecting ${l##* }" l=${l%.} ;;
      esac
      case $l in '(Reading database ...'* | '• Nothing to move'*) ;; E:* | Err:* | [Ee]rror* | [Ff]atal* | FATAL* | dpkg:\ error*) con_say e "$l" ;; *) con_say o "$l" ;; esac
    fi
  done
  [ $WANT = 0 ] || PART=$(((DONE * 1000 + PCT) / WANT))
  [ $PART -le 990 ] || PART=990
}

con_turned() { # the window may have another size now, or the phone was turned; a trap for that would end a "wait" as if its command had failed
  local r c
  read -r r c < <(stty size </dev/tty 2>/dev/null) || return 0
  [ "$r $c" != "$ROWS $COLS" ] && [ "${c:-0}" -gt 20 ] && [ "$r" -gt 5 ] || return 0
  ROWS=$r COLS=$c NEW=1
}

con_tick() { # one more picture
  T=$((T + 1))
  [ $((T % 5)) != 0 ] || con_turned
  [ $OPEN -ge 99 ] || OPEN=$((OPEN + 2)) # at first the steps come one after another
  con_read
  if [ $NEW = 1 ]; then NEW=0; con_all; fi
  con_more; con_write; con_output; con_steps; con_bar; con_foot
  if [ $SHOCK -gt 0 ]; then con_glitch $((SHOCK > 3 ? 4 : 2)); SHOCK=$((SHOCK - 1)); [ $SHOCK -gt 0 ] || QUIET=$((T + 45 + RANDOM % 60))
  elif [ $SHOCK = 0 ]; then con_name; SHOCK=-1
  elif [ $T -ge $QUIET ]; then SHOCK=$((2 + RANDOM % 2)); fi # now and then the picture shakes
  flush; con_pause 0.08
}

alive() { # alive pid: it still runs; now and then bash does not notice that one has ended, and kill -0 finds it for ever
  local s=""
  kill -0 "$1" 2>/dev/null || return 1
  read -r _ _ s _ 2>/dev/null <"/proc/$1/stat" || return 0
  [ "$s" != Z ]
}
con_wait() { while alive "$1"; do con_tick; done; } # until that command has ended

con_source() { # the code of a step, as it runs here
  local f l
  case $1 in
    PROBE) f=host_line ;; DEPS) f=install_deps ;; RELEASE) f=latest_tag ;; FETCH) f=fetch_binary ;; UNPACK) f=keep_previous ;;
    DB) f=db_step ;; TUNE) f=tune_network ;; SHIELD) f=open_firewall ;; SERVICE) f=write_unit ;;
    VERIFY) con_say '$' "sha256sum -c dunvex-linux-$ARCH.tar.gz.sha256"; return 0 ;;
    CORES) if [ "${MODE:-}" = node ]; then con_say '$' "dunvex node init"; else con_say '$' "dunvex setup"; fi; return 0 ;;
    *) return 0 ;;
  esac
  con_open_code install.sh "$f"
  while IFS= read -r l; do con_say c "$l"; done < <(declare -f "$f")
  case $1 in # these can take their time
    DEPS) con_later need_deps task con_task log_end step_fail ;;
    FETCH) con_later download con_download file_size con_hear con_live ;;
    DB) con_later db_note con_task con_part con_share ;;
    SERVICE) con_later wait_active finale_install ;;
  esac
}

con_begin() { # con_begin TAG label: this step runs now
  local i n=${#TAGS[@]}
  for ((i = 0; i < n; i++)); do [ "${TAGS[i]}" != "$1" ] || [ "${STATES[i]}" != wait ] || break; done
  if [ $i = $n ]; then TAGS+=("$1") WEIGHTS+=(1) NOTES+=("") TIMES+=(""); fi
  NOW=$i STATES[i]=run LABELS[i]=$2 T0=$SECONDS BORN=$T PART=-1 DONE=0 PCT=0 WANT=0 LIVE=""
  LOG_FROM=$(stat -c %s "$LOG" 2>/dev/null) || LOG_FROM=0
  BEGUN=0 MILE=0 MILE_T0=$SECONDS MILES=()
  [ "$1" != DB ] || MILES=(0 600 610 850) # PostgreSQL, its tuning, TimescaleDB, point-in-time recovery
  con_forget
  [ $RX -gt 2 ] || NEW=1
  con_source "$1"
}
con_runs() { [ $NOW -ge 0 ] && [ "${TAGS[NOW]}" = "$1" ] && [ "${STATES[NOW]}" = run ]; }

con_end() { # con_end TAG label [note]: the step is over; a part that did not work makes it red
  local k p s=ok
  con_runs "$1" || con_begin "$1" "$2"
  while [ "$SKIP" = 0 ] && [ $((T - BORN)) -lt 7 ]; do con_tick; done # long enough to be seen
  con_read
  for ((k = 0; k < ${#PARTS[@]}; k++)); do
    p=${PARTS[k]}
    case $p in "$NOW|run|"*) PARTS[k]="$NOW|ok|${p#*|run|}" ;; "$NOW|bad|"*) s=bad ;; esac
  done
  LABELS[NOW]=$2 STATES[NOW]=$s NOTES[NOW]=${3:-} TIMES[NOW]=$((SECONDS - T0))s PCT=0 INFO="" LIVE=""
  if [ $INFO_OPEN = 1 ]; then exec 8<&-; INFO_OPEN=0; fi
  if [ $s = ok ]; then FLASH=$NOW FLASHED=$T; con_say g "$OK $1  ${3:-}"; else con_say e "$NO $1"; SHOCK=5; fi
  con_tick
}

con_task() { # con_task TAG label command...
  local tag=$1 label=$2 pid
  shift 2
  con_runs "$tag" || con_begin "$tag" "$label"
  [ "$tag" != CORES ] || WANT=$CORE_PARTS
  (trap '' HUP; DUNVEX_SHOW=1 "$@") >>"$LOG" 2>&1 7<&- 9>&- & # it goes on to its end when the connection breaks
  pid=$!
  con_wait "$pid"
  wait "$pid" || step_fail "$tag" "$label" "$label failed"
  con_end "$tag" "$label" "$(task_note)"
}

con_hear() { # con_hear VAR command...: what a command says, while the screen lives on
  local var=$1 pid rc=0
  shift
  "$@" >"$LOG.out" 2>>"$LOG" 7<&- 9>&- &
  pid=$!
  con_wait "$pid"
  wait "$pid" || rc=$?
  printf -v "$var" '%s' "$(<"$LOG.out")"
  return $rc
}

con_mb() { printf -v REPLY '%d.%d MB' $(($1 / 1048576)) $(($1 % 1048576 * 10 / 1048576)); }

con_download() { # con_download url file TAG label
  local url=$1 out=$2 tag=$3 label=$4 total="" size=0 pid t el n=${#PARTS[@]}
  con_begin "$tag" "$label"
  con_say '$' "curl -fLO $url"
  con_hear total file_size "$url" || true
  curl -fsSL --retry 3 -o "$out" "$url" >>"$LOG" 2>&1 7<&- 9>&- &
  pid=$! FETCHING=$!
  while alive "$pid"; do
    if [ $((T % 3)) = 0 ]; then
      size=$(stat -c %s "$out" 2>/dev/null || echo 0)
      el=$((SECONDS - T0)); [ $el -ge 1 ] || el=1
      con_mb "$size"; t=$REPLY
      if [ "${total:-0}" -gt 0 ]; then PART=$((size * 1000 / total)); con_live "$size" "$total"; con_mb "$total"; t+=" of $REPLY"; fi
      con_mb $((size / el)); PARTS[n]="$NOW|run|$t   $REPLY/s"
    fi
    con_tick
  done
  FETCHING=""
  wait "$pid" || step_fail "$tag" "$label" "download failed: $url"
  con_mb "$(stat -c %s "$out")"; t=$REPLY
  PARTS[n]="$NOW|ok|${url##*/}   $t"
  con_end "$tag" "$label" "$t · $((SECONDS - T0))s"
}

# ---------------------------------------------------------------- the opening and the end
con_tear() { # con_tear rows: for one picture, some rows of the code that fills the screen jump aside
  local i y d c
  for ((i = 0; i < $1; i++)); do
    y=$((RANDOM % (${#PLAIN[@]} > 0 ? ${#PLAIN[@]} : 1) + 1)) d=$((RANDOM % 9)) c=$((RANDOM % 4))
    case $c in 0) c=51 ;; 1) c=199 ;; 2) c=255 ;; *) c=48 ;; esac
    at $y 1 "${BLANK:0:d}${F[c]}${PLAIN[y]:0:COLS - d}"$'\e[K'
  done
}

con_intro() { # the installer's own code is written over the whole screen; the picture breaks, and the name comes out of it
  local -a PLAIN=() lines=()
  local i k l y=1 f n=${#NAME[@]} from g h
  while IFS= read -r l; do lines+=("${l//$'\t'/  }"); done < <(if [ "${MODE:-}" = node ]; then declare -f do_node; else declare -f do_install; fi; declare -f fetch_binary db_step write_unit)
  con_foot all
  for ((i = 0; i < ${#lines[@]} && y < ROWS; )); do
    for ((k = 0; k < 2 && y < ROWS && i < ${#lines[@]}; k++)); do
      l=${lines[i]:0:COLS - 8} i=$((i + 1))
      con_spans "$l"; con_line "$REPLY" ${#l}
      printf -v g '%4d  ' $i
      PLAIN[y]="$g$l"
      at $y 1 "${F[238]}$g$REPLY"; y=$((y + 1))
    done
    if [ $y -lt $ROWS ]; then at $y 1 "${F[250]}"; at $y 7 $'\e[48;5;48m '"$K"; fi
    con_foot; flush; con_pause 0.025
    [ "$SKIP" = 0 ] || return 0
  done
  h=$((n + 2 + (n > 3))) from=$(((ROWS - h) / 2)); [ $from -ge 2 ] || from=2
  for ((f = 0; f < 9; f++)); do # it breaks
    con_tear $((4 + f * 2))
    if [ $f -ge 4 ]; then for ((i = from - 1; i <= from + n + (n > 3); i++)); do at $i 1 $'\e[2K'; done; con_glitch $((9 - f)) $from; fi
    flush; con_pause 0.045
    [ "$SKIP" = 0 ] || return 0
  done
  for ((i = 1; i < ROWS; i++)); do # the code steps back
    if [ $i -ge $((from - 1)) ] && [ $i -le $((from + n + (n > 3) + 1)) ]; then at $i 1 $'\e[2K'; else at $i 1 "${F[235]}${PLAIN[i]:-}"$'\e[K'; fi
  done
  for ((f = 1; f <= 24; f++)); do
    if [ $f = 1 ] || [ $f = 17 ]; then con_name $from; fi
    if [ $f -le 14 ]; then con_author $((from + n + (n > 3))) $((f * 5 / 2)); fi
    if [ $f = 15 ] || [ $f = 16 ]; then con_glitch 3 $from; fi
    flush; con_pause 0.035
    [ "$SKIP" = 0 ] || return 0
  done
  for f in 4 3 2; do B+=$K$'\e[2J'; con_glitch $f; con_foot all; flush; con_pause 0.045; done
}

con_open() { # the screen opens; without room for it, the banner and the lines are the look
  local i
  con_fits || { banner; return 0; }
  CON=1 ALARM=0 T=0 NOW=-1 SHARE=0 GOAL=0 PART=-1 WANT=0 DONE=0 PCT=0 T0=$SECONDS BEGAN=$SECONDS BORN=0 OPEN=0 NEW=1
  ASK=1 ASKED=0 HEARD=0 DEAF=0 KEYS="" B="" FOOT="" INFO="" INFO_OPEN=0 INFO_REST="" LOG_REST="" LIVE="" LIVE_WAS="" FLASH=-1 FLASHED=0
  SHOCK=-1 QUIET=60 BLINK=0 CURSOR_ROW="" CODE_NEW=0 CODE_W=0 SPAN_OF="" CH=0 TYPED=0 TYPING="" TITLE="" LOG_FROM=0
  PARTS=() OUTPUT=() OUTPUT_WAIT=() MILES=() MILE=0 MILE_T0=$SECONDS BEGUN=0
  con_forget
  K=$'\e[0;48;5;16m'
  for ((i = 0; i < 256; i++)); do F[i]=$'\e[38;5;'"${i}m"; done
  SYN=([plain]=${F[151]} [key]=${F[48]} [text]=${F[72]} [name]=${F[122]} [num]=${F[157]} [call]=${F[231]} [sign]=${F[65]} [note]=${F[59]})
  WHERE="$(id -un)@$(hostname)"
  if [ -r /etc/os-release ]; then WHERE+="   $(. /etc/os-release && echo "${ID:-linux} ${VERSION_ID:-}")"; fi
  WHERE+="   $ARCH"
  con_size; con_paint; con_open_code install.sh
  exec 7<"$LOG" 9>&2 2>>"$LOG" # what goes wrong in the installer itself is not lost with the screen
  TTY=$(stty -g </dev/tty 2>/dev/null) || TTY=""
  stty -echo -icanon -ixon susp undef quit undef </dev/tty 2>/dev/null || true # Ctrl+S and Ctrl+Z would leave a picture that stands still
  # a trap that ends the script in the middle of its work can bring bash down: they only take a note, and con_pause ends it
  trap 'STOP=130' INT TERM
  trap 'exec >/dev/null 2>&1; STOP=129' HUP
  printf '\e[?1049h\e[?25l%s\e[2J' "$K"
  con_intro
}

con_word() { # con_word colour title text [more]: the last word, in the place of the code, out of a broken picture
  local t="" i f x=$RX y=$RY w=$RW h=$CH out z='█▓▒░#%&@$<>/' b=$'\e[48;5;'"$1"$'m\e[38;5;16m' slab=0
  if [ $h = 0 ]; then y=$OY h=$OH; con_title $((OY - 1)) $RX $RW dunvex "${TAG:-}"; else con_title $((RY - 1)) $RX $RW dunvex "${TAG:-}"; fi
  [ $h -ge 3 ] || return 0
  for ((i = 0; i < h; i++)); do at $((y + i)) $x "$K${BLANK:0:w}"; done
  for ((i = 0; i < ${#2}; i++)); do t+="${2:i:1} "; done
  t="    $t   "; [ ${#t} -le $w ] || t="  $2  "
  [ ${#t} -le $w ] || t=$2
  [ $h -lt 7 ] || slab=1
  x=$((x + (w - ${#t}) / 2)) y=$((y + (h - 3 - 2 * slab) / 2 + slab))
  for f in 6 5 4 3 2 1 0; do
    out=""
    for ((i = 0; i < ${#t}; i++)); do if [ $f -gt 0 ] && ((RANDOM % 7 < f)); then out+=${z:RANDOM % ${#z}:1}; else out+=${t:i:1}; fi; done
    if [ $slab = 1 ]; then at $((y - 1)) $x "$b${BLANK:0:${#t}}"; at $((y + 1)) $x "${BLANK:0:${#t}}"; fi
    at $y $x "$b$BD$out$K"
    [ $f = 0 ] || con_glitch $((f > 3 ? 4 : 2))
    flush; con_pause 0.05
  done
  con_name
  y=$((y + 2 + slab))
  for out in "${F[255]}$3" "${F[203]}${4:-}"; do
    t=${out#*m}; t=${t:0:RW}
    [ -z "$t" ] || at $y $((RX + (RW - ${#t}) / 2)) "${out%%m*}m$t"
    y=$((y + 1))
  done
  flush
}

con_finish() { # con_finish title text: everything is done
  local i more=""
  [ "$CON" = 1 ] || return 0
  NOW=-1
  trap 'SKIP=1' INT TERM # there is nothing left to stop
  [ $RX -gt 2 ] || con_all # the steps alone need less of a phone's screen
  case ${#PROBLEMS[@]} in 0) ;; 1) more="one part is missing" ;; *) more="${#PROBLEMS[@]} parts are missing" ;; esac
  for ((i = 0; i < 14 && SKIP == 0 && SHARE < 1000; i++)); do T=$((T + 1)); con_steps; con_bar; con_foot; flush; con_pause 0.05; done
  SHARE=1000; con_bar all
  con_word 48 "$1" "$2" "$more"
  for ((i = 0; i < 16 && SKIP == 0; i++)); do con_pause 0.08; done
  con_close
  stops
}

con_alarm() { # con_alarm TAG label why: the step that everything stops at
  local i
  con_runs "$1" || con_begin "$1" "$2"
  con_read
  STATES[NOW]=stop TIMES[NOW]=$((SECONDS - T0))s ALARM=1 LIVE=""
  for ((i = 0; i < ${#PARTS[@]}; i++)); do case ${PARTS[i]} in "$NOW|run|"*) PARTS[i]="$NOW|bad|${PARTS[i]#*|run|}" ;; esac; done
  con_all; flush
  for ((i = 0; i < 8 && SKIP == 0; i++)); do con_write; con_output; con_glitch 4; flush; con_pause 0.05; done
  con_word 196 "STOPPED" "$3"
  for ((i = 0; i < 18 && SKIP == 0; i++)); do con_pause 0.08; done
}

con_close() { # back to the normal screen, where the steps stay as lines
  local i p n=0
  [ "$CON" = 1 ] || return 0
  trap '' INT TERM HUP
  CON=0 SKIP=1 STOP=0
  while [ $HEARD = 1 ] && [ $ASKED -gt 0 ] && [ $n -lt 12 ]; do n=$((n + 1)); con_pause 0.08; done # no answer may end up in the shell's line
  printf '\e[0m\e[2J\e[H\e[?1049l\e[?25h' # a terminal without a second screen has the picture on its only one
  [ -z "$TTY" ] || stty "$TTY" </dev/tty 2>/dev/null || true
  exec 7<&- 2>&9 9>&-
  if [ $INFO_OPEN = 1 ]; then exec 8<&-; INFO_OPEN=0; fi
  banner_text
  for ((i = 0; i < ${#TAGS[@]}; i++)); do
    STEP_N=$((i + 1))
    case ${STATES[i]} in
      ok) step_ok "${TAGS[i]}" "${LABELS[i]}" "${NOTES[i]:-${TIMES[i]}}" ;;
      bad)
        BROKEN=()
        for p in "${PARTS[@]}"; do case $p in "$i|bad|"*) BROKEN+=("${p#*|bad|}") ;; esac; done
        step_bad "${TAGS[i]}" "${LABELS[i]}" ;;
    esac
  done
  [ $NOW -lt 0 ] || STEP_N=$((NOW + 1))
}

# ================================================================= platform
[ "$(id -u)" -eq 0 ] || die "Run as root (sudo -i)."
command -v systemctl >/dev/null 2>&1 || die "systemd is required."
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) die "Unsupported CPU: $(uname -m) (amd64 and arm64 are supported)" ;;
esac

host_line() {
  local os="Linux" mem cpu
  [ -r /etc/os-release ] && os=$(. /etc/os-release && echo "${PRETTY_NAME:-$NAME}")
  cpu=$(nproc 2>/dev/null || echo "?")
  mem=$(awk '/MemTotal/{printf "%.1f GB", $2/1048576}' /proc/meminfo 2>/dev/null || echo "?")
  echo "$os · $ARCH · $cpu vCPU · $mem"
}

need_deps() {
  NEED=()
  for c in curl tar; do command -v "$c" >/dev/null 2>&1 || NEED+=("$c"); done
  # it reads the signature of a release; where Dunvex is already, that one can too
  command -v openssl >/dev/null 2>&1 || [ -x "$BIN" ] || NEED+=(openssl)
  [ -e /etc/ssl/certs/ca-certificates.crt ] || [ -e /etc/pki/tls/certs/ca-bundle.crt ] || NEED+=(ca-certificates)
  # AmneziaWG (on by default) sends its clients out through NAT
  command -v iptables >/dev/null 2>&1 || command -v nft >/dev/null 2>&1 || NEED+=(nftables)
}
apt_update() { # a new server may be fetching the lists of packages itself just now: it waits for that
  local i said rc
  for ((i = 0; i < 200; i++)); do
    rc=0; said=$(apt-get update -q 2>&1) || rc=$?
    if [ "$rc" = 0 ] || [[ $said != */lists/lock* ]]; then break; fi
    [ "$i" != 0 ] || echo "This server is updating its own list of packages. Waiting for it ..."
    sleep 3
  done
  printf '%s\n' "$said"
  return "$rc"
}
install_deps() {
  if command -v apt-get >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    apt_update && apt-get install -y -q -o DPkg::Lock::Timeout=600 "${NEED[@]}"
  elif command -v dnf >/dev/null 2>&1; then dnf install -y -q "${NEED[@]}"
  elif command -v yum >/dev/null 2>&1; then yum install -y -q "${NEED[@]}"
  elif command -v pacman >/dev/null 2>&1; then pacman -Sy --noconfirm "${NEED[@]}"
  elif command -v apk >/dev/null 2>&1; then apk add --no-cache "${NEED[@]}" bash
  elif command -v zypper >/dev/null 2>&1; then zypper -q install -y "${NEED[@]}"
  else echo "Install ${NEED[*]} manually and run again." && return 1
  fi
}

gh_url() { # prefix github.com downloads with an optional mirror
  if [ -n "${DUNVEX_GITHUB_PROXY:-}" ]; then echo "${DUNVEX_GITHUB_PROXY%/}/$1"; else echo "$1"; fi
}

latest_tag() {
  if [ -n "${DUNVEX_BINARY:-}" ]; then "$DUNVEX_BINARY" version 2>/dev/null | awk '{print $2}'; return; fi
  if [ -n "${DUNVEX_VERSION:-}" ]; then echo "$DUNVEX_VERSION"; return; fi
  curl -fsSL --max-time 20 "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1
}

find_release() { # find_release [the version that is here]: the one to install, in TAG
  if [ "$CON" = 1 ]; then con_begin RELEASE "latest release"; con_hear TAG latest_tag || true
  else STEP_N=$((STEP_N + 1)); TAG=$(latest_tag) || true; fi
  [ -n "${TAG:-}" ] || step_fail RELEASE "latest release" "Could not read the latest release from GitHub."
  if [ -z "${DUNVEX_BINARY:-}" ]; then
    is_version "$TAG" || step_fail RELEASE "latest release" "${DUNVEX_VERSION:+DUNVEX_VERSION: }${TAG:0:40} is no version of Dunvex. They are written like v1.47.0. Nothing was changed."
    # whoever has the account at GitHub could point to an old version; only a person goes back to one
    if [ -z "${DUNVEX_VERSION:-}" ] && is_version "${1:-}" && older "$TAG" "$1"; then
      step_fail RELEASE "latest release" "GitHub names $TAG as the newest version, and it is older than $1, which is here. Nothing was changed."
    fi
  fi
  step_ok RELEASE "latest release" "${1:+$1 → }$TAG"
}
is_version() { [[ $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; }
older() { [ "$1" != "$2" ] && [ "$(printf '%s\n' "$1" "$2" | sort -V | tail -n1)" = "$2" ]; } # older A B: A came before B

# keep_previous: the binary being replaced stays as $BIN.previous, with the marker
# the new version clears once it has run for a while; one that keeps failing to
# come up puts the previous one back by itself (internal/selfupdate). While the one
# that is here is itself still on trial, the one before it stays the kept one.
keep_previous() {
  [ -x "$BIN" ] || return 0
  local from trial
  from=$("$BIN" version 2>/dev/null | awk '{print $2}') || true
  trial=$(cat "$BIN.rollback" 2>/dev/null) || trial=""
  if [ -e "$BIN.previous" ] && [[ $trial == *"\"to\":\"$from\""* || $trial == *"\"to\":\"${TAG:-}\""* ]]; then
    trial=${trial#*'"from":"'} from=${trial%%'"'*}
  else cp -p "$BIN" "$BIN.previous"; fi
  printf '{"from":"%s","to":"%s","at":%s,"starts":0}' "$from" "${TAG:-}" "$(date +%s)" > "$BIN.rollback"
  chmod 600 "$BIN.rollback"
}

# A release carries a list of its files and the signature of that list, made with a key that GitHub never sees. These
# are the public halves (internal/release/keys): the key in use and the reserve.
SIGNERS=("MCowBQYDK2VwAyEAQ1WJijtAz51Uig3Jr95jpFpQO9+GnhQxw6bVBO/AfBI=" "MCowBQYDK2VwAyEA3UD1hDsTfCSdd0rPpz9wYYTmnyAwWCdWArwq1TYbs7k=")
reader() { # reader folder: who can read the signature in it: openssl from 3.0 on, else the Dunvex that is here, if it knows how
  if [[ $(openssl pkeyutl -help 2>&1) == *-rawin* ]]; then echo openssl
  elif [ -x "$BIN" ]; then
    case $("$BIN" signed "$TAG" "$1/RELEASE-LIST.txt" "$1/RELEASE-LIST.txt.sig" 2>/dev/null) in signed | "not signed") echo dunvex ;; esac
  fi
}
good_signature() { # good_signature folder reader: the signature file holds one to four of 64 bytes, one after another, and one of them is ours
  local d=$1 list="$1/RELEASE-LIST.txt" k i n
  if [ "$2" = dunvex ]; then [ "$("$BIN" signed "$TAG" "$list" "$list.sig" 2>/dev/null)" = signed ]; return; fi
  n=$(($(wc -c <"$list.sig")))
  [ $((n % 64)) = 0 ] && [ $n -ge 64 ] && [ $n -le 256 ] || return 1
  for k in "${SIGNERS[@]}"; do
    printf -- '-----BEGIN PUBLIC KEY-----\n%s\n-----END PUBLIC KEY-----\n' "$k" >"$d/signer.pem"
    for ((i = 0; i < n / 64; i++)); do
      dd if="$list.sig" of="$d/one.sig" bs=64 skip=$i count=1 2>/dev/null
      openssl pkeyutl -verify -pubin -inkey "$d/signer.pem" -rawin -in "$list" -sigfile "$d/one.sig" >/dev/null 2>&1 && return 0
    done
  done
  return 1
}
fetch_small() { # fetch_small name folder: a small file of the release
  local url
  url=$(gh_url "https://github.com/$REPO/releases/download/$TAG/$1")
  if [ "$CON" = 1 ]; then con_hear _ curl -fsSL --max-time 20 -o "$2/$1" "$url"
  else curl -fsSL --max-time 20 -o "$2/$1" "$url" 2>>"$LOG"; fi
}
check_files() { # check_files folder name [reader]: the checksum and, for a signed release, that its list names this very file
  local d=$1 list="$1/RELEASE-LIST.txt"
  (cd "$d" && sha256sum -c "$2.sha256") || return 1
  [ -n "${3:-}" ] || return 0
  [ "$3" = nobody ] || good_signature "$d" "$3" || { echo "The signature of $TAG is not Dunvex's. Nothing of it is installed."; return 1; }
  grep -qxF "version $TAG" "$list" && grep -qxF "$(sha256sum "$d/$2" | cut -d' ' -f1)  $2" "$list" ||
    { echo "$2 is not on the signed list of $TAG. It is not installed."; return 1; }
}

fetch_binary() { # download, verify and install the dunvex binary for $TAG ("stage": leave it as $BIN.new)
  local place="&& mv -f '$BIN.new' '$BIN'"
  [ "${1:-}" = stage ] && place=""
  if [ -n "${DUNVEX_BINARY:-}" ]; then # offline: a binary already on this server
    STEP_N=$((STEP_N + 1)); step_ok FETCH "local binary" "$DUNVEX_BINARY"
    STEP_N=$((STEP_N + 1)); step_ok VERIFY "checksum" "skipped for a local file"
    [ "${1:-}" = stage ] || keep_previous
    task UNPACK "install binary" bash -c "install -m 0755 '$DUNVEX_BINARY' '$BIN.new' $place"
    return
  fi
  TMP=$(mktemp -d)
  local name="dunvex-linux-$ARCH.tar.gz" url note="sha256 match" by="" why="is not signed, so it is not installed."
  url=$(gh_url "https://github.com/$REPO/releases/download/$TAG/$name")
  download "$url" "$TMP/$name" FETCH "dunvex $TAG ($ARCH)"
  # a release without its checksum is not installed: a damaged or altered file would go unseen
  [ "$CON" = 0 ] || con_begin VERIFY "checksum"
  fetch_small "$name.sha256" "$TMP" || step_fail VERIFY "checksum" "No checksum is published for $name in $TAG; not installing it."
  # nor is one without its signed list. The versions before v1.47.0 have none: such a one goes in only where a person named it
  if ! older "$TAG" v1.47.0 || [ "$TAG" != "${DUNVEX_VERSION:-}" ]; then
    older "$TAG" v1.47.0 || why="is not signed yet, so it is not installed. Run this again in a few minutes."
    fetch_small RELEASE-LIST.txt "$TMP" && fetch_small RELEASE-LIST.txt.sig "$TMP" || step_fail VERIFY "checksum" "$TAG $why"
    by=$(reader "$TMP")
    if [ -n "$by" ]; then note="signed, sha256 match"
    else by=nobody note="sha256 match, on its list; the signature could not be checked (openssl here is too old)"; fi
  fi
  TASK_NOTE=$note task VERIFY "checksum" check_files "$TMP" "$name" $by
  [ "${1:-}" = stage ] || keep_previous
  task UNPACK "install binary" bash -c "tar -xzf '$TMP/$name' -C '$TMP' && install -m 0755 '$TMP/dunvex' '$BIN.new' $place"
  rm -rf "$TMP"; TMP=""
}

run_cmd() { # what the service runs: the panel, or a node for another panel
  if [ "${MODE:-}" = node ] || grep -qs ' node serve' "$UNIT"; then echo "node serve"; else echo "serve"; fi
}

write_unit() {
  local what="panel"
  [ "${RUN:-serve}" = "node serve" ] && what="node"
  cat >"$UNIT" <<EOF
[Unit]
Description=Dunvex VPN $what (by Pedram)
After=network-online.target postgresql.service
Wants=network-online.target postgresql.service
StartLimitIntervalSec=0

[Service]
Type=simple
Environment=DUNVEX_HOME=$HOME_DIR
ExecStart=$BIN ${RUN:-serve}
Restart=always
RestartSec=2
LimitNOFILE=1048576
KillMode=control-group

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
}

tune_network() {
  # BBR + larger buffers: noticeably better speeds on long-distance links
  cat >/etc/sysctl.d/99-dunvex.conf <<'EOF'
net.core.default_qdisc=fq
net.ipv4.tcp_congestion_control=bbr
net.core.rmem_max=16777216
net.core.wmem_max=16777216
net.ipv4.tcp_fastopen=3
net.ipv4.ip_forward=1
EOF
  sysctl --system >/dev/null 2>&1 || true
}

open_firewall() {
  local ports=("$@")
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    for p in "${ports[@]}"; do ufw allow "$p" >/dev/null 2>&1 || true; done
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    for p in "${ports[@]}"; do firewall-cmd -q --permanent --add-port="$p/tcp" --add-port="$p/udp" || true; done
    firewall-cmd -q --reload || true
  fi
}

wait_active() { # the service is up and answering
  local i
  for i in $(seq 1 20); do systemctl is-active --quiet dunvex && return 0; sleep 0.5; done
  return 1
}

# ================================================================= final screens
box() { # box <title colour> <title> then "KEY|value" lines on stdin
  local tc=$1 title=$2 lines=() k v w=58 l
  while IFS= read -r l; do lines+=("$l"); done
  for l in "${lines[@]}"; do v=${l#*|}; [ $((${#v} + 17)) -gt $w ] && w=$((${#v} + 17)); done
  local p bar
  if narrow && [ $((w + 4)) -gt "$COLS" ]; then # no walls: each value below its key, with air around it
    w=$((COLS - 4)); [ $w -gt 58 ] && w=58
    bar=$(printf '%*s' "$w" '' | sed 's/ /═/g')
    printf '  %s%s%s\n' "$tc$BD" "${title%%  *}" "$R"
    [ "${title#*  }" != "$title" ] && flow '  ' "$W" "${title#*  }"
    printf '  %s%s%s\n' "$C3" "$bar" "$R"
    for l in "${lines[@]}"; do
      [ -n "${k:-}" ] && printf '\n'
      k=${l%%|*}
      printf '  %s%s%s\n' "$DIM" "$k" "$R"
      flow '  ' "$W$BD" "${l#*|}"
    done
    printf '  %s%s%s\n' "$C3" "$bar" "$R"
    return 0
  fi
  p=$(pad_to $((w + 4)))
  bar=$(printf '%*s' "$w" '' | sed 's/ /═/g')
  printf '%s%s╔%s╗%s\n' "$p" "$C3" "$bar" "$R"
  printf '%s%s║%s %s%s%s%*s%s║%s\n' "$p" "$C3" "$R" "$tc$BD" "$title" "$R" $((w - ${#title} - 1)) '' "$C3" "$R"
  printf '%s%s╠%s╣%s\n' "$p" "$C3" "$bar" "$R"
  for l in "${lines[@]}"; do
    k=${l%%|*}; v=${l#*|}
    printf '%s%s║%s %s%-11s%s %s%s%s%*s%s║%s\n' "$p" "$C3" "$R" "$DIM" "$k" "$R" "$W$BD" "$v" "$R" $((w - 13 - ${#v})) '' "$C3" "$R"
  done
  printf '%s%s╚%s╝%s\n' "$p" "$C3" "$bar" "$R"
}

tip() { # tip <mark> <label> <colour> <value>: a line under the card; a value that does not fit goes below
  if narrow && [ $((23 + ${#4})) -gt "$COLS" ]; then
    printf '  %s%s %s\n' "$1" "$R" "$2"
    flow '    ' "$3" "${4#·  }"
  else printf '  %s%s %-19s%s%s%s\n' "$1" "$R" "$2" "$3" "$4" "${3:+$R}"; fi
}

missing_parts() { # how to get what an installation went on without
  local p cores=""
  for p in ${PROBLEMS[@]+"${PROBLEMS[@]}"}; do
    case $p in Xray:* | sing-box:* | mtg:* | amneziawg-go:* | mita:* | trusttunnel:*) cores+="${cores:+, }${p%%:*}" ;; esac
  done
  [ -z "$cores" ] || tip "$RED$NO" "missing: $cores" "$W$BD" "dunvex core install"
}

LOGIN="" # how to get in, as the program says it
info_value() { sed -n "s/.*$1: *//p" <<<"$LOGIN" | head -n1 | tr -d ' '; }

clock_note() { # NTP gets no answer here: say once that Dunvex keeps the clock (nothing is installed for it)
  local note
  note=$("$BIN" clock --install-note 2>/dev/null) || return 0
  [ -n "$note" ] || return 0
  if [ "$FANCY" = 1 ] && [ $((4 + ${#note})) -gt "$COLS" ]; then flow '    ' '' "$note" "  $C2⟩$R "; printf '\n'
  else printf '  %s⟩%s %s\n\n' "$C2" "$R" "$note"; fi
}

finale_install() {
  local url user pass ready setup qr_target code="" qrw=33
  con_finish "ACCESS GRANTED" "Dunvex is online"
  LOGIN+=$'\n'$(cat "$HOME_DIR/install-info.txt" 2>/dev/null) || true
  url=$(info_value Panel); user=$(info_value Username); pass=$(info_value Password); setup=$(info_value Setup)
  ready=$(sed -n 's/.*starter inbounds: *//p' <<<"$LOGIN" | head -n1 | sed 's/ *( */ :/g; s/ *)//g; s/port //g')
  narrow && ready=${ready// + / · } # so that it breaks between two protocols
  qr_target=${setup:-$url}
  printf '\n'
  if [ "$FANCY" = 1 ] && [ "$ROWS" -ge 26 ] && [ "$COLS" -ge 50 ]; then
    code=$("$BIN" qr "$qr_target" 2>/dev/null) || code=""
    if narrow && [ -n "$code" ]; then # a code wider than the screen would be no code
      qrw=${code%%$'\n'*}; qrw=${qrw//[^▀]/}; qrw=${#qrw}
      [ "$qrw" -le "$COLS" ] || code=""
    fi
  fi
  if [ -n "$code" ]; then
    if [ -n "$setup" ]; then
      printf '%s%sscan to finish the setup on your phone%s\n' "$(pad_to 38)" "$DIM" "$R"
    else
      printf '%s%sscan to open the panel on your phone%s\n' "$(pad_to 36)" "$DIM" "$R"
    fi
    sed "s/^/$(pad_to "$qrw")/" <<<"$code"
    printf '\n'
  fi
  {
    echo "PANEL|$url"
    if [ -n "$setup" ]; then
      echo "SETUP LINK|$setup"
      echo "ACCOUNT|open the setup link and choose your own username + password"
    else
      echo "USERNAME|$user"
      echo "PASSWORD|$pass"
    fi
    [ -n "$ready" ] && echo "READY|$ready"
    echo "VERSION|Dunvex $TAG"
  } | box "$G" "▓▓ ACCESS GRANTED ▓▓  Dunvex is online"
  printf '\n'
  missing_parts
  tip "$C2$AR" "manage from SSH:" "$W$BD" "dunvex menu"
  tip "$C2$AR" "login details:" "$GR" "$HOME_DIR/install-info.txt"
  tip "$C2$AR" "crafted by Pedram" "$DIM" "·  github.com/$REPO"
  printf '\n'
  clock_note
}

# ================================================================= commands
into() { # into file command...: what that command prints goes to a file that only root can read
  local f=$1
  shift
  (umask 077; "$@" >"$f")
}

installed() { [ -x "$BIN" ] && [ -f "$UNIT" ] && { [ -f "$HOME_DIR/data.db" ] || [ -f "$HOME_DIR/db.dsn" ]; }; }

move_data() { # data.db into PostgreSQL with the service stopped; on a failure the old version starts again
  systemctl stop dunvex >/dev/null 2>&1 || true
  if "$BIN.new" db migrate-to-postgres; then return 0; fi
  rm -f "$BIN.new"
  systemctl start dunvex >/dev/null 2>&1 || true
  echo "The data did not move: data.db is unchanged and the old version runs on as before."
  return 1
}

db_note() { # what this step has done, as the program said it
  printf 'PostgreSQL · 127.0.0.1'
  ! grep -q '^• Tuning PostgreSQL' "$LOG" || printf ' · tuned for a %s' "$1"
  ! grep -q ' a new password' "$LOG" || printf ' · new password in db.dsn'
  ! grep -q '^  ✓ TimescaleDB' "$LOG" || printf ' · TimescaleDB'
  ! grep -q '^  ✓ every change archived' "$LOG" || printf ' · point-in-time recovery'
}

db_step() { # db_step <role>: the database before anything uses it
  case "$DB_CHOICE" in
    "")
      TASK_NOTE="@db_note $1" task DB "database" "$BIN" db install-postgres --role "$1" ;;
    postgres://* | postgresql://*)
      TASK_NOTE="PostgreSQL · $(printf '%s' "$DB_CHOICE" | sed 's#^[a-z]*://.*@##')" task DB "database" "$BIN" db migrate-to-postgres "$DB_CHOICE" ;;
    *) die "DUNVEX_DB: use postgres://user:password@host:5432/database (or leave it out to install PostgreSQL here)" ;;
  esac
}

steps_ahead() { # the steps of a first installation; the weights are about their seconds
  local deps=() cores="cores and admin"
  need_deps
  [ ${#NEED[@]} = 0 ] || deps=(DEPS "system packages" 8)
  CORE_PARTS=7
  if [ "${MODE:-}" = node ]; then cores="cores and agent" CORE_PARTS=6; fi
  con_plan PROBE "host" 1 ${deps[@]+"${deps[@]}"} RELEASE "latest release" 1 FETCH "dunvex" 8 VERIFY "checksum" 1 UNPACK "install binary" 1 \
    DB "database" 60 CORES "$cores" 25 TUNE "network tuning" 1 SHIELD "firewall" 1 SERVICE "start service" 3
}

# still_open what command...: an installation may have ended unseen, its connection broken. As long as nobody has used the way
# into the new panel, or the new server's token, the same command shows it again.
still_open() {
  LOGIN=$(DUNVEX_HOME="$HOME_DIR" "$BIN" "${@:2}" 2>/dev/null) || LOGIN=""
  [[ $LOGIN == *"$1: "* ]]
}

do_install() {
  if installed; then
    do_update
    if still_open Setup info; then finale_install; fi
    return
  fi
  steps_ahead
  con_open
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  if [ ${#NEED[@]} -gt 0 ]; then TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; fi
  find_release
  fetch_binary
  mkdir -p "$HOME_DIR"
  chmod 700 "$HOME_DIR"
  export DUNVEX_HOME="$HOME_DIR"
  db_step panel
  local args=()
  [ -n "${DUNVEX_PORT:-}" ] && args+=(--port "$DUNVEX_PORT")
  [ -n "${DUNVEX_USER:-}" ] && args+=(--user "$DUNVEX_USER")
  [ -n "${DUNVEX_PASS:-}" ] && args+=(--pass "$DUNVEX_PASS")
  export DUNVEX_HOME="$HOME_DIR"
  INFO="$HOME_DIR/install-info.txt"; rm -f "$INFO"
  TASK_NOTE="cores + geoip + 8 protocols" task CORES "cores and admin" into "$INFO" "$BIN" setup ${args[@]+"${args[@]}"}
  INFO=""
  chmod 600 "$HOME_DIR/install-info.txt"
  TASK_NOTE="bbr · fq · fast open" task TUNE "network tuning" tune_network
  # open the panel's port and the starter protocols' ports (443 TCP for the panel,
  # Reality, XHTTP, TrustTunnel and the Telegram proxy; 443 UDP for Hysteria2; one
  # each for AmneziaWG and Mieru), each once
  local panel_port fw_ports=() p
  panel_port=$(sed -n 's/.*Panel: *http[^:]*:\/\/[^:]*:\([0-9]*\)\/.*/\1/p' "$HOME_DIR/install-info.txt" | head -n1)
  for p in "${panel_port:-2096}" $(grep 'starter inbounds' "$HOME_DIR/install-info.txt" | grep -o '(port [0-9]*' | grep -o '[0-9]*$'); do
    [[ " ${fw_ports[*]} " == *" $p "* ]] || fw_ports+=("$p")
  done
  TASK_NOTE="$(IFS=' '; echo "${fw_ports[*]}") · tcp + udp" task SHIELD "firewall" open_firewall "${fw_ports[@]}"
  TASK_NOTE="systemd · dunvex.service" task SERVICE "start service" bash -c "$(declare -f write_unit wait_active); UNIT='$UNIT' HOME_DIR='$HOME_DIR' BIN='$BIN' RUN=serve; write_unit && systemctl enable --now dunvex && wait_active"
  finale_install
}

finale_node() {
  local agent token
  con_finish "NODE READY" "waiting for its panel"
  LOGIN+=$'\n'$(cat "$HOME_DIR/node-info.txt" 2>/dev/null) || true
  agent=$(info_value Agent); token=$(info_value Token)
  printf '\n'
  {
    echo "AGENT|$agent (mutual TLS)"
    echo "NEXT|panel › Servers › Add server, paste the token"
    echo "VERSION|Dunvex $TAG"
  } | box "$G" "▓▓ NODE READY ▓▓  waiting for its panel"
  if narrow && [ "$COLS" -lt 43 ]; then
    printf '\n  %s%sTOKEN%s\n' "$C3" "$BD" "$R"
    flow '  ' "$DIM" "(copy all of it; it works once)"
  else printf '\n  %s%sTOKEN%s %s(copy all of it; it works once)%s\n' "$C3" "$BD" "$R" "$DIM" "$R"; fi
  printf '\n%s\n\n' "$token"
  tip "$C2⟩" "show it again:" '' "dunvex node token"
  tip "$C2⟩" "crafted by Pedram" '' "·  github.com/$REPO"
  printf '\n'
  clock_note
}

# finale_join: a node that joins its panel by itself (install.sh node <join code>)
finale_join() {
  con_finish "NODE READY" "joining its panel"
  printf '\n'
  {
    echo "PANEL|joining by itself, through any firewall"
    echo "NEXT|panel › Servers: it shows up in a moment"
    echo "VERSION|Dunvex $TAG"
  } | box "$G" "▓▓ NODE READY ▓▓  joining its panel"
  printf '\n'
  tip "$C2⟩" "crafted by Pedram" '' "·  github.com/$REPO"
  printf '\n'
  clock_note
}

do_node() { # a server that runs protocols for a panel elsewhere
  # a join code from the panel (Servers › Add server): the server adds itself
  # through its link, so no port has to be open to it
  local join="${1:-${DUNVEX_JOIN:-}}"
  case "$join" in ''|dvxjoin1.*) ;; *) die "That is not a join code from the panel (it starts with dvxjoin1.)." ;; esac
  if installed; then
    grep -qs ' node serve' "$UNIT" || die "This server runs a Dunvex panel. A node needs a server of its own."
    do_update
    if [ -n "$join" ]; then
      DUNVEX_HOME="$HOME_DIR" "$BIN" node init --no-cores --join "$join" >/dev/null || die "The join code was not accepted (see above)."
      systemctl restart dunvex
      finale_join
    elif still_open Token node token; then finale_node; fi
    return
  fi
  MODE=node
  MODE_LABEL="deploying dunvex node"
  steps_ahead
  con_open
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  if [ ${#NEED[@]} -gt 0 ]; then TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; fi
  find_release
  fetch_binary
  mkdir -p "$HOME_DIR"
  chmod 700 "$HOME_DIR"
  export DUNVEX_HOME="$HOME_DIR"
  DB_CHOICE="" db_step node
  local port="${DUNVEX_NODE_PORT:-62050}" args=()
  args+=(--port "$port")
  [ -n "${DUNVEX_NODE_HOST:-}" ] && args+=(--host "$DUNVEX_NODE_HOST")
  [ -n "$join" ] && args+=(--join "$join")
  export DUNVEX_HOME="$HOME_DIR"
  INFO="$HOME_DIR/node-info.txt"; rm -f "$INFO"
  TASK_NOTE="xray + sing-box + agent certificate" task CORES "cores and agent" into "$INFO" "$BIN" node init "${args[@]}"
  INFO=""
  chmod 600 "$HOME_DIR/node-info.txt"
  TASK_NOTE="bbr · fq · fast open" task TUNE "network tuning" tune_network
  TASK_NOTE="$port agent · 443 · tcp + udp" task SHIELD "firewall" open_firewall "$port" 443
  TASK_NOTE="systemd · dunvex.service" task SERVICE "start service" bash -c "$(declare -f write_unit wait_active); UNIT='$UNIT' HOME_DIR='$HOME_DIR' BIN='$BIN' RUN='node serve'; write_unit && systemctl enable --now dunvex && wait_active"
  if [ -n "$join" ]; then finale_join; else finale_node; fi
}

do_update() {
  MODE_LABEL="updating dunvex"
  local old
  old=$("$BIN" version 2>/dev/null | awk '{print $2}' || true)
  banner
  STEP_T=6
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  need_deps
  [ ${#NEED[@]} -gt 0 ] && { STEP_T=7; TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; }
  find_release "${old:-?}"
  local run role=panel
  run=$(run_cmd)
  [ "$run" = "node serve" ] && role=node
  if [ -f "$HOME_DIR/data.db" ]; then
    # from a version on SQLite: PostgreSQL first, then the data, then the new binary.
    # On a failure nothing changes: data.db stays, and the old version keeps running.
    STEP_T=$((STEP_T + 2))
    fetch_binary stage
    export DUNVEX_HOME="$HOME_DIR"
    TASK_NOTE="@db_note $role" task DB "database" "$BIN.new" db install-postgres --role "$role" --setup-only
    TASK_NOTE="data.db → PostgreSQL, counts checked, a copy kept" task MOVE "move the data" move_data
    keep_previous
    mv -f "$BIN.new" "$BIN"
  else
    fetch_binary
  fi
  TASK_NOTE="restarted" task SERVICE "restart service" bash -c "$(declare -f write_unit wait_active); UNIT='$UNIT' HOME_DIR='$HOME_DIR' BIN='$BIN' RUN='$run'; write_unit && systemctl restart dunvex && wait_active"
  printf '\n'
  printf '%s\n' "VERSION|${old:-?} → $TAG" "SERVICE|$(systemctl is-active dunvex)" | box "$G" "▓▓ UPDATED ▓▓  Dunvex $TAG"
  printf '\n  %s%s%s Updated to %s\n' "$G" "$OK" "$R" "$TAG"
  [ $role = node ] || tip "$C2$AR" "panel address:" "$W$BD" "dunvex info"
  printf '\n'
}

copy_data() { # copy_data file: data.db is whole only while nothing writes to it
  systemctl stop dunvex >/dev/null 2>&1 || true
  cp -f "$HOME_DIR/data.db" "$1" && return 0
  systemctl start dunvex >/dev/null 2>&1 || true
  return 1
}

stop_archive() { # nobody clears the archive of point-in-time recovery away any more: nothing goes there from now on
  local port
  port=$(sed -nE 's#^postgres(ql)?://[^/]*@(127\.0\.0\.1|localhost)(:([0-9]+))?/.*#p\4#p' "$HOME_DIR/db.dsn")
  [ -n "$port" ] || return 0 # the database is elsewhere
  port=${port#p}
  as_postgres() { runuser -u postgres -- psql -X -q -p "${port:-5432}" "$@"; }
  [[ "$(as_postgres -t -A -c "SHOW archive_command")" == *" --stanza=dunvex "* ]] || return 0
  as_postgres -c "ALTER SYSTEM SET archive_command = '/bin/true'" -c "ALTER SYSTEM SET archive_mode = 'off'" -c "SELECT pg_reload_conf()"
}

do_uninstall() {
  MODE_LABEL="removing dunvex"
  banner
  STEP_T=3
  local backup="" # first: when no copy can be made, Dunvex runs on as before
  if [ -f "$HOME_DIR/db.dsn" ] && [ -x "$BIN" ]; then # PostgreSQL: a pg_dump file (the database itself stays)
    backup="/root/dunvex-backup-$(date +%Y%m%d-%H%M%S).dump"
    TASK_NOTE="$backup · PostgreSQL, its database and point-in-time backups are left in place" task BACKUP "save database" env DUNVEX_HOME="$HOME_DIR" "$BIN" db backup "$backup"
  elif [ -f "$HOME_DIR/data.db" ]; then
    backup="/root/dunvex-backup-$(date +%Y%m%d-%H%M%S).db"
    TASK_NOTE="$backup" task BACKUP "save database" copy_data "$backup"
  else STEP_N=$((STEP_N + 1)); step_ok BACKUP "save database" "nothing to save"; fi
  task STOP "stop service" bash -c "systemctl disable --now dunvex >/dev/null 2>&1 || true; rm -f '$UNIT' '$UNIT.d/starts.conf' /etc/sysctl.d/99-dunvex.conf /etc/profile.d/dunvex.sh; rmdir '$UNIT.d' 2>/dev/null; systemctl daemon-reload"
  [ ! -f "$HOME_DIR/db.dsn" ] || stop_archive >>"$LOG" 2>&1 || true
  task WIPE "remove files" rm -rf "$HOME_DIR" "$BIN"
  finale_uninstall "$backup"
}

finale_uninstall() { # finale_uninstall <the backup file, if there is one>
  local text="Dunvex removed.${1:+ Database backed up to $1}"
  printf '\n'
  if narrow; then flow '    ' '' "$text" "  $G$OK$R "
  else printf '  %s%s%s %s\n' "$G" "$OK" "$R" "$text"; fi
  printf '\n'
}

[ -z "${DUNVEX_BINARY:-}" ] || [ -x "$DUNVEX_BINARY" ] || die "DUNVEX_BINARY is not an executable file: $DUNVEX_BINARY"
case "${1:-install}" in
  install) do_install ;;
  update) do_update ;;
  node) do_node "${2:-}" ;;
  uninstall) do_uninstall ;;
  *) die "Usage: install.sh [install|node|update|uninstall]" ;;
esac
