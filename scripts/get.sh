#!/usr/bin/env bash
# curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.sh | bash
set -euo pipefail

fail() { printf '  [x] %s\n' "$1" >&2; exit 1; }

can_build() {
  local version
  command -v git >/dev/null && command -v go >/dev/null || return 1
  version=$(GOTOOLCHAIN=local go version 2>/dev/null) || return 1
  [[ "$version" =~ go1\.([0-9]+)\. ]] && (( BASH_REMATCH[1] >= 26 ))
}

download() {
  curl --proto '=https' --proto-redir '=https' -fsSL --connect-timeout 15 --max-time 300 \
    -o "$2" "$1" || fail "Could not download $1. For a source install, install Git and Go."
}

release() {
  local os arch asset base expected actual
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail 'Unsupported OS; use the PowerShell installer on Windows.' ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) fail 'No prebuilt release for this CPU. Install Git and Go to build from source.' ;;
  esac
  asset="herodl_${os}_${arch}.zip"
  base="https://github.com/TechnoRed2026/herodl/releases/latest/download"
  if [ -n "${HERODL_TAG:-}" ]; then
    [[ "$HERODL_TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail 'Expected HERODL_TAG=vX.Y.Z'
    base="https://github.com/TechnoRed2026/herodl/releases/download/$HERODL_TAG"
  fi
  command -v unzip >/dev/null || fail 'Install unzip to use a prebuilt release.'
  printf '  [*] Downloading %s and verifying SHA-256...\n' "$asset"
  download "$base/checksums.txt" "$tmp/checksums.txt"
  expected=$(awk -v name="$asset" '$2 == name {print $1}' "$tmp/checksums.txt")
  [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || fail 'Missing or invalid checksum.'
  download "$base/$asset" "$tmp/archive.zip"
  if command -v sha256sum >/dev/null; then
    actual=$(sha256sum <"$tmp/archive.zip")
  else
    actual=$(shasum -a 256 <"$tmp/archive.zip")
  fi
  [ "${actual%% *}" = "$expected" ] || fail 'SHA-256 mismatch; refusing to install.'
  unzip -p "$tmp/archive.zip" herodl >"$tmp/herodl"
  chmod 700 "$tmp/herodl"
  "$tmp/herodl" install "$@" <"$input"
}

main() {
  local repo="${HERODL_REPO:-https://github.com/TechnoRed2026/herodl.git}"
  local src="${HERODL_SRC:-${XDG_DATA_HOME:-$HOME/.local/share}/herodl/src}"
  local target="${HERODL_BIN:-$HOME/.local/bin/herodl}"
  local input=/dev/null
  { : </dev/tty; } 2>/dev/null && input=/dev/tty

  if [ -x "$target" ]; then
    if [ -n "${HERODL_TAG:-}" ]; then
      exec "$target" update --tag "$HERODL_TAG" "$@" <"$input"
    elif [ "${HERODL_RELEASE:-}" = 1 ]; then
      exec "$target" update --release "$@" <"$input"
    fi
    exec "$target" update "$@" <"$input"
  fi
  if [ -n "${HERODL_TAG:-}" ] || [ "${HERODL_RELEASE:-}" = 1 ] || ! can_build; then
    tmp=$(mktemp -d "${TMPDIR:-/tmp}/herodl.XXXXXXXX")
    trap 'rm -rf -- "$tmp"' EXIT
    release "$@"
    return
  fi
  case "$repo" in
    /*) ;;
    https://*@*|https://*\?*|https://*\#*) fail 'Use an HTTPS repository URL without credentials.' ;;
    https://*|file:///*) ;;
    *) fail 'HERODL_REPO must be an HTTPS URL or an absolute local path.' ;;
  esac
  export GIT_TERMINAL_PROMPT=0 GOWORK=off CGO_ENABLED=0
  if [ ! -d "$src/.git" ]; then
    printf '  [*] Cloning HeroDL...\n'
    mkdir -p "$(dirname "$src")"
    git -c http.lowSpeedLimit=1 -c http.lowSpeedTime=60 clone --quiet --single-branch \
      --branch main -- "$repo" "$src" 2>/dev/null || fail 'Could not clone HeroDL. Check the connection and source folder.'
  fi
  export HERODL_SRC="$(cd "$src" && pwd)"
  cd "$HERODL_SRC"
  [ "$(git config --get remote.origin.url)" = "$repo" ] || fail 'Unexpected origin in HERODL_SRC.'
  [ -z "$(git status --porcelain)" ] || fail 'Commit or stash local changes before installing.'
  exec go run -mod=readonly ./scripts/bootstrap.go "$@" <"$input"
}
main "$@"
