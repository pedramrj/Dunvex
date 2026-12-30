#!/usr/bin/env bash
# Builds the Dunvex release assets into ./dist (used by CI and for local releases).
#   VERSION=v1.0.0 scripts/build-release.sh   (cores: scripts/cores.lock, Go and Node: scripts/tools.lock)
# The same source has to give the same files on every computer, to the byte: scripts/sign-release.mjs builds each
# release again on the maker's own one and signs only what came out the same. So nothing of the computer, of its
# settings or of the day gets into them. The lines that begin with == say where the build is.
set -euo pipefail
VERSION="${VERSION:?set VERSION, e.g. v1.0.0}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/dist"
rm -rf "$OUT" && mkdir -p "$OUT"
step() { echo "== $*"; }
pack() { # pack <folder> <archive> <file>...   who packs it and when leaves no trace
  tar -C "$1" --owner=0 --group=0 --numeric-owner --mode=0755 --mtime=@0 -czf "$2" "${@:3}"
}
fetch() { # fetch <repository> <tag> <folder>   three times: a line that breaks would cost all that is built already
  step "$1 from GitHub"
  for _ in 1 2 3; do
    git clone -q -c core.autocrlf=false --depth 1 --branch "$2" "https://github.com/$1.git" "$3" && return
  done
  return 1
}

# the exact tools. Of this computer's settings only where Go fetches and keeps its files counts
# shellcheck source=tools.lock
. "$ROOT/scripts/tools.lock"
[ "$(node -p process.versions.node)" = "$NODE_VERSION" ] || {
  echo "the web pages need Node $NODE_VERSION (scripts/tools.lock), and this is $(node --version)" >&2; exit 1; }
export GOTOOLCHAIN="go$GO_VERSION"
GOPROXY=$(go env GOPROXY) GOMODCACHE=$(go env GOMODCACHE) GOCACHE=$(go env GOCACHE)
export GOPROXY GOMODCACHE GOCACHE GOENV=off GOWORK=off
unset GOFLAGS GOEXPERIMENT GOFIPS140 GOAMD64 GOARM64 NODE_ENV NODE_OPTIONS

# 1. panel UI
step "the web pages"
(cd "$ROOT/web" && npm ci --no-audit --no-fund && npm run build)

# 2. dunvex for linux amd64 / arm64 (pure Go, static)
for arch in amd64 arm64; do
  step "dunvex for $arch"
  tmp=$(mktemp -d)
  (cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.Version=$VERSION" -o "$tmp/dunvex" ./cmd/dunvex)
  pack "$tmp" "$OUT/dunvex-linux-$arch.tar.gz" dunvex
  rm -rf "$tmp"
done

# 3. sing-box with per-user statistics (upstream source, unchanged, extra build tag)
# the cores are pinned in scripts/cores.lock (tag and commit); SINGBOX_TAG_OVERRIDE or
# AWG_TAG_OVERRIDE builds another one on purpose (no commit check then)
# shellcheck source=cores.lock
. "$ROOT/scripts/cores.lock"
LOCK_SINGBOX_TAG=$SINGBOX_TAG LOCK_AWG_TAG=$AWG_TAG
SINGBOX_TAG="${SINGBOX_TAG_OVERRIDE:-$SINGBOX_TAG}"
AWG_TAG="${AWG_TAG_OVERRIDE:-$AWG_TAG}"
# pinned: the clone must be the commit the lock names (a moved tag stops the build)
check_commit() { # check_commit <dir> <tag> <lock tag> <lock commit>
  [ "$2" = "$3" ] || return 0
  local got; got=$(git -C "$1" rev-parse HEAD)
  [ "$got" = "$4" ] || { echo "$2 is commit $got, but cores.lock pins $4: refusing to build" >&2; exit 1; }
}
src=$(mktemp -d)
fetch SagerNet/sing-box "$SINGBOX_TAG" "$src"
check_commit "$src" "$SINGBOX_TAG" "$LOCK_SINGBOX_TAG" "$SINGBOX_COMMIT"
TAGS="with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_v2ray_api,with_openvpn,badlinkname,tfogo_checklinkname0"
LD="-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=${SINGBOX_TAG#v} -X runtime.godebugDefault=multipathtcp=0,tlssha1=1 -checklinkname=0"
for arch in amd64 arm64; do
  step "sing-box for $arch"
  tmp=$(mktemp -d)
  (cd "$src" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -tags "$TAGS" -ldflags "$LD" -o "$tmp/sing-box" ./cmd/sing-box)
  pack "$tmp" "$OUT/sing-box-linux-$arch.tar.gz" sing-box
  rm -rf "$tmp"
done
rm -rf "$src"

# 4. amneziawg-go, the AmneziaWG server (upstream source, unchanged, MIT). Only v3
#    releases: the panel speaks their control protocol. The binary prints an old
#    built-in version, so the real tag travels next to it.
src=$(mktemp -d)
fetch amnezia-vpn/amneziawg-go "$AWG_TAG" "$src"
check_commit "$src" "$AWG_TAG" "$LOCK_AWG_TAG" "$AWG_COMMIT"
for arch in amd64 arm64; do
  step "amneziawg-go for $arch"
  tmp=$(mktemp -d)
  (cd "$src" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -buildid=" -o "$tmp/amneziawg-go" .)
  echo "$AWG_TAG" > "$tmp/amneziawg-go.version"
  pack "$tmp" "$OUT/amneziawg-go-linux-$arch.tar.gz" amneziawg-go amneziawg-go.version
  rm -rf "$tmp"
done
rm -rf "$src"

# 5. offline country data for the network map (DB-IP Country Lite, CC BY 4.0).
#    A failed download only skips the file: servers keep the copy they have. Its month comes
#    from the day of the build, or from whoever builds a release again (scripts/sign-release.mjs).
step "the country and city data"
(cd "$ROOT" && go run ./scripts/geoipgen -month "${DBIP_COUNTRY_MONTH:-}" -out "$OUT/geoip-country.bin.gz") || step "GeoIP data skipped"
(cd "$ROOT" && go run ./scripts/geocitygen -month "${DBIP_CITY_MONTH:-}" -out "$OUT/geoip-city.bin.gz") || step "GeoIP city data skipped"

(cd "$OUT" && for f in *.gz; do sha256sum "$f" > "$f.sha256"; done)
# what this release was built from, published next to the files
{ echo "dunvex $VERSION ($(git -C "$ROOT" rev-parse HEAD))"; echo "go $(go env GOVERSION)"; echo "node $NODE_VERSION"
  echo "sing-box $SINGBOX_TAG"; echo "amneziawg-go $AWG_TAG"; echo; cat "$OUT"/*.sha256; } > "$OUT/BUILD-MANIFEST.txt"
echo "sing-box: $SINGBOX_TAG"
echo "amneziawg-go: $AWG_TAG"
ls -la "$OUT"
