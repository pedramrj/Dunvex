# Prints what install.sh leaves on the screen when its console has closed, with the script's own functions: nothing is
# installed. usage: bash installer.sh <install.sh> <out dir> <columns> <rows> <dunvex binary, for the QR code>
src=$1 out=$2; COLS=$3; ROWS=$4; QRBIN=$5; export LC_ALL=C.UTF-8
set -- ; FANCY=1; SKIP=1; CON=0
# the drawing part: the colours, everything from the terminal's look to the console, and the final card
eval "$(awk '/^if \[ "\$FANCY" = 1 \]; then/{on=1} /^cursor_off\(\)/{on=0} on' "$src")"
eval "$(awk '/^nap\(\)/{on=1} /^# =+ the console/{on=0} on' "$src" | sed '/^trap /d; s#/etc/os-release#$FILM_OS#g')"
eval "$(awk '/^box\(\)/{on=1} /^info_value\(\)/{on=0} on' "$src")"
cursor_off() { :; }; cursor_on() { :; }; key_pressed() { return 0; }
REPO="pedramrj/Dunvex"; HOME_DIR=/usr/local/dunvex; TAG=v1.46.0; STEP_T=10
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
LOG=$tmp/log; FILM_OS=$tmp/os; printf 'ID=ubuntu\nVERSION_ID=26.04\n' > "$FILM_OS"

# the server in the film
id() { echo root; }; hostname() { echo istanbul; }; date() { echo "2026-12-22 20:15 UTC"; }
step() { STEP_N=$1; step_ok "$2" "$3" "$4" | sed 's/.*\r\(\x1b\[K\)\?//'; }
{
  banner_text
  step 1 PROBE "host" "Ubuntu 26.04.1 LTS · amd64 · 2 vCPU · 3.7 GB"
  step 2 RELEASE "latest release" "$TAG"
  step 3 FETCH "dunvex $TAG (amd64)" "16.4 MB · 1s"
  step 4 VERIFY "checksum" "sha256 match"
  step 5 UNPACK "install binary" "1s"
  step 6 DB "database" "PostgreSQL · 127.0.0.1 · tuned for a panel · new password in db.dsn · TimescaleDB · point-in-time recovery"
  step 7 CORES "cores and admin" "cores + geoip + 8 protocols"
  step 8 TUNE "network tuning" "bbr · fq · fast open"
  step 9 SHIELD "firewall" "443 51821 26915 · tcp + udp"
  step 10 SERVICE "start service" "systemd · dunvex.service"
  printf '\n'
} > "$out/log.ans"

# the code in the film leads to the project's page, so a curious phone ends up somewhere useful
if [ "$ROWS" -ge 26 ] && [ "$COLS" -ge 50 ]; then
  printf '%s%sscan to finish the setup on your phone%s\n' "$(pad_to 38)" "$DIM" "$R"
  "$QRBIN" qr "https://github.com/$REPO" | sed "s/^/$(pad_to 33)/"
fi > "$out/qr.ans"
ready="5 protocols :443 + AmneziaWG :51821 + Mieru :26915 + xICMP"
narrow && ready=${ready// + / · }
{
  echo "PANEL|http://203.0.113.24:443/h3Kd9w/"
  echo "SETUP LINK|http://203.0.113.24:443/h3Kd9w/#/setup/7Qm2xVd4Lr8t"
  echo "ACCOUNT|open the setup link and choose your own username + password"
  echo "READY|$ready"
  echo "VERSION|Dunvex $TAG"
} | box "$G" "▓▓ ACCESS GRANTED ▓▓  Dunvex is online" > "$out/box.ans"
{
  tip "$C2$AR" "manage from SSH:" "$W$BD" "dunvex menu"
  tip "$C2$AR" "login details:" "$GR" "$HOME_DIR/install-info.txt"
  tip "$C2$AR" "crafted by Pedram" "$DIM" "·  github.com/$REPO"
} > "$out/tips.ans"
