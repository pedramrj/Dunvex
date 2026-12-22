#!/usr/bin/env bash
# Dunvex installer — by Pedram
# Copyright (C) 2026 Pedram
# SPDX-License-Identifier: AGPL-3.0-or-later
# Additional terms under section 7 of the license: see NOTICE. The author's credit below is one of them.
#
#   bash <(curl -Ls https://raw.githubusercontent.com/pedramrj/Dunvex/main/install.sh)
# Commands: install (default) | update | uninstall
# Optional env: DUNVEX_VERSION=v1.0.0  DUNVEX_PORT=2096  DUNVEX_USER=admin  DUNVEX_PASS=secret
#               DUNVEX_GITHUB_PROXY=https://mirror.example/  (prefix for github.com downloads)
#               DUNVEX_PLAIN=1 or NO_COLOR=1  (plain output, no animation)
#               DUNVEX_BINARY=/root/dunvex  (install a binary already on this server, no download)
#               DUNVEX_DB=postgres://user:pass@host:5432/dunvex  (an empty PostgreSQL database elsewhere;
#                 by default PostgreSQL is installed here: 17 on a panel, the system's on a node or relay)
# Data: PostgreSQL, password generated here and kept only in /usr/local/dunvex/db.dsn (root only).
#   An update from a version on SQLite sets PostgreSQL up and moves data.db into it before the new
#   binary takes over; when that fails, nothing changes and the old version keeps running.
set -euo pipefail

# the database choice is the installer's: the dunvex binary reads DUNVEX_DB as an address
DB_CHOICE="${DUNVEX_DB:-}"
unset DUNVEX_DB

REPO="pedramrj/Dunvex"
HOME_DIR="/usr/local/dunvex"
BIN="/usr/local/bin/dunvex"
UNIT="/etc/systemd/system/dunvex.service"
LOG="$(mktemp /tmp/dunvex-install.XXXXXX)"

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
  C1=$'\e[38;5;51m'; C2=$'\e[38;5;45m'; C3=$'\e[38;5;39m'; C4=$'\e[38;5;33m'; C5=$'\e[38;5;27m'
  G=$'\e[38;5;48m'; G2=$'\e[38;5;35m'; G3=$'\e[38;5;22m'
  M=$'\e[38;5;141m'; RED=$'\e[38;5;204m'
  DIM=$'\e[38;5;60m'; W=$'\e[38;5;255m'; GR=$'\e[38;5;246m'
  SP='⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏'; OK='✔'; NO='✖'; AR='⟩'
else
  R=; BD=; C1=; C2=; C3=; C4=; C5=; G=; G2=; G3=; M=; RED=; DIM=; W=; GR=
  SP='|/-\'; OK='ok'; NO='FAIL'; AR='>'
fi

cursor_off() { [ "$FANCY" = 1 ] && printf '\e[?25l' || true; }
cursor_on() { [ "$FANCY" = 1 ] && printf '\e[?25h%s' "$R" || true; }
cleanup() { cursor_on; rm -f "$LOG"; }
trap cleanup EXIT
trap 'cursor_on; echo; exit 130' INT TERM

SKIP=0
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

matrix_rain() { # a short rain of hex glyphs falling down the screen
  local frames=$1 glyphs='0123456789ABCDEF<>/\\=+*#$' x y f buf ch
  local -a drop
  for ((x = 0; x < COLS; x += 2)); do drop[x]=$((-(RANDOM % ROWS))); done
  for ((f = 0; f < frames; f++)); do
    buf=""
    for ((x = 0; x < COLS; x += 2)); do
      y=${drop[x]}
      if ((y >= 0 && y < ROWS)); then
        ch=${glyphs:RANDOM%${#glyphs}:1}
        buf+=$'\e['"$((y + 1));$((x + 1))H${W}${ch}"
        ((y > 0)) && buf+=$'\e['"$y;$((x + 1))H${G}${glyphs:RANDOM%${#glyphs}:1}"
        ((y > 3)) && buf+=$'\e['"$((y - 2));$((x + 1))H${G2}${glyphs:RANDOM%${#glyphs}:1}"
        ((y > 6)) && buf+=$'\e['"$((y - 5));$((x + 1))H${G3}${glyphs:RANDOM%${#glyphs}:1}"
      fi
      ((y > 8)) && buf+=$'\e['"$((y - 8));$((x + 1))H "
      drop[x]=$((y + 1))
      ((y > ROWS + 9)) && drop[x]=$((-(RANDOM % 6)))
    done
    printf '%s' "$buf"
    key_pressed && break
    sleep 0.035
  done
  printf '%s\e[2J\e[H' "$R"
}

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
  if narrow && [ "$COLS" -lt 36 ]; then type_line "$C1$BD" "D U N V E X"; return; fi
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
    return
  fi
  printf '%s%s' "$(pad_to ${#t})" "$c"
  for ((i = 0; i < ${#t}; i++)); do printf '%s' "${t:i:1}"; nap 0.012; done
  printf '%s\n' "$R"
}

banner() { # intro screen; $1 = full (with rain) or short
  if [ "$FANCY" != 1 ]; then
    printf '\n  DUNVEX — VPN control panel — Powered by Pedram\n\n'
    return
  fi
  cursor_off
  if [ "${1:-full}" = full ]; then
    printf '\e[?1049h\e[2J\e[H'
    matrix_rain 34
    printf '\e[?1049l'
  fi
  printf '\n'
  show_emblem
  printf '\n'
  show_word
  printf '\n'
  type_line "$M$BD" "P O W E R E D   B Y   P E D R A M"
  type_line "$DIM" "VPN CONTROL PANEL  ·  github.com/$REPO"
  printf '\n'
  session_line
  cursor_on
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
    "$M$BD" "$tag" "$R" "$W" "$label" "$DIM" "$(printf '%*s' "$dots" '' | tr ' ' '.')" "$R"
}
step_ok() {
  local note=${3:-} under='            '
  if [ "$FANCY" = 1 ] && [ $((60 + ${#note})) -gt "$COLS" ]; then # no room for the note here: it goes under the tag
    [ "$COLS" -lt 36 ] && under='    '
    [ -n "${note//[0-9s]/}" ] || note="" # the seconds alone are not worth a line
    printf '\r\e[K%s %s%s%s\n' "$(step_head "$1" "$2")" "$G" "$OK" "$R"
    [ ${#2} -gt $((COLS - 24)) ] && flow "$under" "$W" "$2"
    flow "$under" "$GR" "$note"
  else printf '\r\e[K%s %s%s%s %s%s%s\n' "$(step_head "$1" "$2")" "$G" "$OK" "$R" "$GR" "$note" "$R"; fi
}
step_fail() {
  local l
  printf '\r\e[K%s %s%s%s\n' "$(step_head "$1" "$2")" "$RED" "$NO" "$R"
  if narrow; then tail -n 15 "$LOG" | while IFS= read -r l || [ -n "$l" ]; do flow '  │ ' "$DIM" "${l//[$'\t\r']/ }"; done
  else printf '%s' "$DIM"; tail -n 15 "$LOG" | sed 's/^/      │ /'; printf '%s' "$R"; fi
  die "${3:-step failed}"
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
  STEP_N=$((STEP_N + 1))
  if [ "$FANCY" != 1 ]; then
    printf '  [%02d/%02d] %s %s ... ' "$STEP_N" "$STEP_T" "$tag" "$label"
    if "$@" >>"$LOG" 2>&1; then echo "ok"; return 0; fi
    echo "FAIL"; tail -n 15 "$LOG"; die "$label failed"
  fi
  cursor_off
  "$@" >>"$LOG" 2>&1 &
  pid=$!
  while kill -0 "$pid" 2>/dev/null; do
    step_run "$tag" "$label" "${SP:i++%${#SP}:1}" $((SECONDS - t0))
    sleep 0.08
  done
  cursor_on
  if wait "$pid"; then step_ok "$tag" "$label" "${TASK_NOTE:-$((SECONDS - t0))s}"; TASK_NOTE=""
  else step_fail "$tag" "$label" "$label failed"; fi
}
TASK_NOTE=""

human() { awk -v b="$1" 'BEGIN{s="B KB MB GB";split(s,u," ");i=1;while(b>=1024&&i<4){b/=1024;i++};printf (i==1?"%d %s":"%.1f %s"),b,u[i]}'; }

download() { # download <url> <file> TAG "label": live bar with size and speed
  local url=$1 out=$2 tag=$3 label=$4 total size pid w=22 fill pct t0=$SECONDS bar speed el name=$4 room head rate=1
  STEP_N=$((STEP_N + 1))
  total=$(curl -fsSIL --max-time 15 "$url" 2>/dev/null | tr -d '\r' | awk 'tolower($1)=="content-length:"{v=$2} END{print v+0}')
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
  pid=$!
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
  if wait "$pid"; then step_ok "$tag" "$label" "$(human "$(stat -c %s "$out")") · $((SECONDS - t0))s"
  else step_fail "$tag" "$label" "download failed: $url"; fi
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
  [ -e /etc/ssl/certs/ca-certificates.crt ] || [ -e /etc/pki/tls/certs/ca-bundle.crt ] || NEED+=(ca-certificates)
  # AmneziaWG (on by default) sends its clients out through NAT
  command -v iptables >/dev/null 2>&1 || command -v nft >/dev/null 2>&1 || NEED+=(iptables)
}
install_deps() {
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "${NEED[@]}"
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

TMP=""
# keep_previous: the binary being replaced stays as $BIN.previous, with the marker
# the new version clears once it has run for a while; one that keeps failing to
# come up puts the previous one back by itself (internal/selfupdate)
keep_previous() {
  [ -x "$BIN" ] || return 0
  cp -p "$BIN" "$BIN.previous"
  printf '{"from":"%s","to":"%s","at":%s,"starts":0}' "$("$BIN" version 2>/dev/null | awk '{print $2}')" "${TAG:-}" "$(date +%s)" > "$BIN.rollback"
  chmod 600 "$BIN.rollback"
}

fetch_binary() { # download, verify and install the dunvex binary for $TAG ("stage": leave it as $BIN.new)
  local place="&& mv -f '$BIN.new' '$BIN'"
  [ "${1:-}" = stage ] && place=""
  if [ -n "${DUNVEX_BINARY:-}" ]; then # offline: a binary already on this server
    [ -x "$DUNVEX_BINARY" ] || die "DUNVEX_BINARY is not an executable file: $DUNVEX_BINARY"
    STEP_N=$((STEP_N + 1)); step_ok FETCH "local binary" "$DUNVEX_BINARY"
    STEP_N=$((STEP_N + 1)); step_ok VERIFY "checksum" "skipped for a local file"
    [ "${1:-}" = stage ] || keep_previous
    task UNPACK "install binary" bash -c "install -m 0755 '$DUNVEX_BINARY' '$BIN.new' $place"
    return
  fi
  TMP=$(mktemp -d)
  local name="dunvex-linux-$ARCH.tar.gz" url sum
  url=$(gh_url "https://github.com/$REPO/releases/download/$TAG/$name")
  download "$url" "$TMP/$name" FETCH "dunvex $TAG ($ARCH)"
  sum=$(gh_url "https://github.com/$REPO/releases/download/$TAG/$name.sha256")
  # a release without its checksum is not installed: a damaged or altered file would go unseen
  curl -fsSL --max-time 20 -o "$TMP/$name.sha256" "$sum" 2>>"$LOG" ||
    step_fail VERIFY "checksum" "No checksum is published for $name in $TAG; not installing it."
  TASK_NOTE="sha256 match" task VERIFY "checksum" bash -c "cd '$TMP' && sha256sum -c '$name.sha256'"
  [ "${1:-}" = stage ] || keep_previous
  task UNPACK "install binary" bash -c "tar -xzf '$TMP/$name' -C '$TMP' && install -m 0755 '$TMP/dunvex' '$BIN.new' $place"
  rm -rf "$TMP"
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

info_value() { sed -n "s/.*$1: *//p" "$HOME_DIR/install-info.txt" | head -n1 | tr -d ' '; }

clock_note() { # NTP gets no answer here: say once that Dunvex keeps the clock (nothing is installed for it)
  local note
  note=$("$BIN" clock --install-note 2>/dev/null) || return 0
  [ -n "$note" ] || return 0
  if [ "$FANCY" = 1 ] && [ $((4 + ${#note})) -gt "$COLS" ]; then flow '    ' '' "$note" "  $C2⟩$R "; printf '\n'
  else printf '  %s⟩%s %s\n\n' "$C2" "$R" "$note"; fi
}

finale_install() {
  local url user pass ready setup qr_target code="" qrw=33
  url=$(info_value Panel); user=$(info_value Username); pass=$(info_value Password); setup=$(info_value Setup)
  ready=$(sed -n 's/.*starter inbounds: *//p' "$HOME_DIR/install-info.txt" | head -n1 | sed 's/ *( */ :/g; s/ *)//g; s/port //g')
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
  tip "$C2$AR" "manage from SSH:" "$W$BD" "dunvex menu"
  tip "$C2$AR" "login details:" "$GR" "$HOME_DIR/install-info.txt"
  tip "$M$AR" "crafted by Pedram" "$DIM" "·  github.com/$REPO"
  printf '\n'
  clock_note
}

# ================================================================= commands
installed() { [ -x "$BIN" ] && { [ -f "$HOME_DIR/data.db" ] || [ -f "$HOME_DIR/db.dsn" ]; }; }

move_data() { # data.db into PostgreSQL with the service stopped; on a failure the old version starts again
  systemctl stop dunvex >/dev/null 2>&1 || true
  if "$BIN.new" db migrate-to-postgres; then return 0; fi
  rm -f "$BIN.new"
  systemctl start dunvex >/dev/null 2>&1 || true
  echo "The data did not move: data.db is unchanged and the old version runs on as before."
  return 1
}

db_extras() { [ "$1" = panel ] && printf ' · TimescaleDB · point-in-time recovery'; return 0; }

db_step() { # db_step <role>: the database before anything uses it
  case "$DB_CHOICE" in
    "")
      TASK_NOTE="PostgreSQL · 127.0.0.1 · tuned for a $1 · new password in db.dsn$(db_extras "$1")" task DB "database" "$BIN" db install-postgres --role "$1" ;;
    postgres://* | postgresql://*)
      TASK_NOTE="PostgreSQL · $(printf '%s' "$DB_CHOICE" | sed 's#^[a-z]*://.*@##')" task DB "database" "$BIN" db migrate-to-postgres "$DB_CHOICE" ;;
    *) die "DUNVEX_DB: use postgres://user:password@host:5432/database (or leave it out to install PostgreSQL here)" ;;
  esac
}

do_install() {
  if installed; then
    do_update
    return
  fi
  banner full
  need_deps
  STEP_T=10
  [ ${#NEED[@]} -gt 0 ] && STEP_T=11
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  if [ ${#NEED[@]} -gt 0 ]; then TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; fi
  STEP_N=$((STEP_N + 1))
  TAG=$(latest_tag) || true
  [ -n "${TAG:-}" ] || step_fail RELEASE "latest release" "Could not read the latest release from GitHub."
  step_ok RELEASE "latest release" "$TAG"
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
  TASK_NOTE="cores + geoip + 8 protocols" task CORES "cores and admin" bash -c "umask 077; '$BIN' setup ${args[*]:-} > '$HOME_DIR/install-info.txt'"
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
  agent=$(sed -n 's/.*Agent: *//p' "$HOME_DIR/node-info.txt" | head -n1 | tr -d ' ')
  token=$(sed -n 's/.*Token: *//p' "$HOME_DIR/node-info.txt" | head -n1 | tr -d ' ')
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
    fi
    return
  fi
  MODE=node
  MODE_LABEL="deploying dunvex node"
  banner full
  need_deps
  STEP_T=10
  [ ${#NEED[@]} -gt 0 ] && STEP_T=11
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  if [ ${#NEED[@]} -gt 0 ]; then TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; fi
  STEP_N=$((STEP_N + 1))
  TAG=$(latest_tag) || true
  [ -n "${TAG:-}" ] || step_fail RELEASE "latest release" "Could not read the latest release from GitHub."
  step_ok RELEASE "latest release" "$TAG"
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
  TASK_NOTE="xray + sing-box + agent certificate" task CORES "cores and agent" bash -c "umask 077; '$BIN' node init ${args[*]} > '$HOME_DIR/node-info.txt'"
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
  banner short
  STEP_T=6
  STEP_N=1; step_ok PROBE "host" "$(host_line)"
  need_deps
  [ ${#NEED[@]} -gt 0 ] && { STEP_T=7; TASK_NOTE="${NEED[*]}" task DEPS "system packages" install_deps; }
  STEP_N=$((STEP_N + 1))
  TAG=$(latest_tag) || true
  [ -n "${TAG:-}" ] || step_fail RELEASE "latest release" "Could not read the latest release from GitHub."
  step_ok RELEASE "latest release" "${old:-?} → $TAG"
  local run role=panel
  run=$(run_cmd)
  [ "$run" = "node serve" ] && role=node
  if [ -f "$HOME_DIR/data.db" ]; then
    # from a version on SQLite: PostgreSQL first, then the data, then the new binary.
    # On a failure nothing changes: data.db stays, and the old version keeps running.
    STEP_T=$((STEP_T + 2))
    fetch_binary stage
    export DUNVEX_HOME="$HOME_DIR"
    TASK_NOTE="PostgreSQL · tuned for a $role$(db_extras "$role")" task DB "database" "$BIN.new" db install-postgres --role "$role" --setup-only
    TASK_NOTE="data.db → PostgreSQL, counts checked, a copy kept" task MOVE "move the data" move_data
    keep_previous
    mv -f "$BIN.new" "$BIN"
  else
    fetch_binary
  fi
  TASK_NOTE="restarted" task SERVICE "restart service" bash -c "$(declare -f write_unit wait_active); UNIT='$UNIT' HOME_DIR='$HOME_DIR' BIN='$BIN' RUN='$run'; write_unit && systemctl restart dunvex && wait_active"
  printf '\n'
  printf '%s\n' "VERSION|${old:-?} → $TAG" "SERVICE|$(systemctl is-active dunvex)" | box "$G" "▓▓ UPDATED ▓▓  Dunvex $TAG"
  printf '\n  %s%s%s Updated to %s\n\n' "$G" "$OK" "$R" "$TAG"
}

do_uninstall() {
  MODE_LABEL="removing dunvex"
  banner short
  STEP_T=3
  task STOP "stop service" bash -c "systemctl disable --now dunvex >/dev/null 2>&1 || true; rm -f '$UNIT' /etc/sysctl.d/99-dunvex.conf /etc/profile.d/dunvex.sh; systemctl daemon-reload"
  local backup=""
  if [ -f "$HOME_DIR/db.dsn" ] && [ -x "$BIN" ]; then # PostgreSQL: a pg_dump file (the database itself stays)
    backup="/root/dunvex-backup-$(date +%Y%m%d-%H%M%S).dump"
    TASK_NOTE="$backup · PostgreSQL, its database and point-in-time backups are left in place" task BACKUP "save database" env DUNVEX_HOME="$HOME_DIR" "$BIN" db backup "$backup"
  elif [ -f "$HOME_DIR/data.db" ]; then
    backup="/root/dunvex-backup-$(date +%Y%m%d-%H%M%S).db"
    TASK_NOTE="$backup" task BACKUP "save database" cp -f "$HOME_DIR/data.db" "$backup"
  else STEP_N=$((STEP_N + 1)); step_ok BACKUP "save database" "nothing to save"; fi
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

case "${1:-install}" in
  install) do_install ;;
  update) do_update ;;
  node) do_node "${2:-}" ;;
  uninstall) do_uninstall ;;
  *) die "Usage: install.sh [install|node|update|uninstall]" ;;
esac
