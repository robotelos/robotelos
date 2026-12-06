#!/bin/sh
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Installs the robotelos CLI from a GitHub release of robotelos/robotelos. POSIX sh, no sudo, no profile edits.
#
# Usage: install.sh [--version X.Y.Z] [--dir DIR]
#   --version  a strict Semantic Version without a leading v, a pre-release such as 1.3.0-rc.1 is allowed here.
#              Default: the newest STABLE release, found by following the redirect of
#              https://github.com/robotelos/robotelos/releases/latest. A redirect to anything that is not exactly
#              vX.Y.Z (for example a -rc tag) is refused.
#   --dir      the target directory (default $HOME/.local/bin). It is created when missing.
#
# What it does: downloads robotelos_<version>_<os>_<arch>.tar.gz, checksums.txt and checksums.txt.sigstore.json from
# https://github.com/robotelos/robotelos/releases/download/v<version>/ over HTTPS (TLS 1.2 or newer); requires the exact
# checksums.txt entry of the archive to match its sha256; if cosign is on PATH, verifies the signature of checksums.txt
# (the install FAILS when that check fails; without cosign the install continues and prints a notice that the signature
# was not verified, the checksum is still enforced); extracts only the `robotelos` entry (an archive with an absolute
# path, a `..` component or a link entry is refused); replaces <dir>/robotelos atomically; runs `robotelos version`.
#
# TEST-ONLY OVERRIDE: when ROBOTELOS_INSTALL_BASE_URL is set it must be a file:// URL. It replaces the base
# https://github.com/robotelos/robotelos/releases: the files come from <base>/download/v<version>/ and the "latest"
# redirect is read from the first line of <base>/latest-url.txt. The script prints a WARNING. No verification is skipped.
# Tested by scripts/install_test.sh (make release-scripts-test). UNVERIFIED until a real release: the real GitHub
# redirect, macOS, the wget path.
set -u

RELEASES_URL="https://github.com/robotelos/robotelos/releases"
OIDC_ISSUER="https://token.actions.githubusercontent.com"
# The same pattern as scripts/release-smoke.sh and MAINTAINERS.md (a test compares them).
IDENTITY_REGEXP='^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'
# The same pattern as scripts/release-preflight.sh.
SEMVER_RE='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'
STABLE_RE='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
NL='
'

TMP_ROOT=""
TMP_BIN=""

fail() {
  echo "install: FAIL: $*" >&2
  exit 1
}

cleanup() {
  [ -z "$TMP_BIN" ] || rm -f "$TMP_BIN"
  [ -z "$TMP_ROOT" ] || rm -rf "$TMP_ROOT"
}

# is_semver VALUE: strict SemVer, one line, no leading v, no build metadata.
is_semver() {
  case "$1" in
  *"$NL"*) return 1 ;;
  esac
  printf '%s\n' "$1" | grep -Eq "$SEMVER_RE"
}

# parse_latest_tag URL: prints X.Y.Z when URL is exactly <releases>/tag/vX.Y.Z (stable only), else returns 1.
parse_latest_tag() {
  _url="$1"
  case "$_url" in
  "$RELEASES_URL"/tag/v*) ;;
  *) return 1 ;;
  esac
  _v="${_url#"$RELEASES_URL"/tag/v}"
  case "$_v" in
  *"$NL"*) return 1 ;;
  esac
  printf '%s\n' "$_v" | grep -Eq "$STABLE_RE" || return 1
  printf '%s\n' "$_v"
}

# download URL DEST
download() {
  if command -v curl >/dev/null 2>&1; then
    _proto='=https'
    [ -z "${ROBOTELOS_INSTALL_BASE_URL:-}" ] || _proto='=https,file'
    curl --proto "$_proto" --proto-redir '=https' --tlsv1.2 -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    [ -z "${ROBOTELOS_INSTALL_BASE_URL:-}" ] || fail "the test-only override needs curl"
    wget --https-only --secure-protocol=TLSv1_2 -q -O "$2" "$1"
  else
    fail "neither curl nor wget is installed"
  fi
}

# resolve_latest: prints the newest stable version.
resolve_latest() {
  if [ -n "${ROBOTELOS_INSTALL_BASE_URL:-}" ]; then
    download "$RELEASES_BASE/latest-url.txt" "$TMP_ROOT/latest-url.txt" || fail "cannot read the latest fixture"
    _eff="$(head -n 1 "$TMP_ROOT/latest-url.txt")"
  elif command -v curl >/dev/null 2>&1; then
    _eff="$(curl --proto '=https' --tlsv1.2 -fsSLI -o /dev/null -w '%{url_effective}' "$RELEASES_URL/latest")" ||
      fail "cannot resolve $RELEASES_URL/latest"
  elif command -v wget >/dev/null 2>&1; then
    _eff="$(wget --https-only --secure-protocol=TLSv1_2 --spider -S "$RELEASES_URL/latest" 2>&1 | sed -n 's/^ *[Ll]ocation: *//p' | tail -n 1 | tr -d '\r')" ||
      fail "cannot resolve $RELEASES_URL/latest"
  else
    fail "neither curl nor wget is installed"
  fi
  parse_latest_tag "$_eff" || fail "the latest release is '$_eff', not a stable vX.Y.Z tag; pass --version"
}

detect_os() {
  case "$(uname -s)" in
  Linux) echo linux ;;
  Darwin) echo darwin ;;
  *) fail "unsupported operating system '$(uname -s)' (linux and darwin only)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
  x86_64 | amd64) echo amd64 ;;
  aarch64 | arm64) echo arm64 ;;
  *) fail "unsupported architecture '$(uname -m)' (amd64 and arm64 only)" ;;
  esac
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    fail "neither sha256sum nor shasum is installed"
  fi
}

# check_listing ARCHIVE: every entry is relative, has no .. component and is a file or a directory; `robotelos` is there once.
check_listing() {
  _names="$(tar -tzf "$1")" || fail "cannot list $1"
  _types="$(tar -tvzf "$1")" || fail "cannot list $1"
  _count=0
  _old_ifs="$IFS"
  IFS="$NL"
  for _n in $_names; do
    case "$_n" in
    /* | [A-Za-z]:* | *\\* | .. | ../* | */.. | */../*) fail "the archive has the unsafe entry '$_n'" ;;
    robotelos) _count=$((_count + 1)) ;;
    esac
  done
  for _l in $_types; do
    case "$_l" in
    -* | d*) ;;
    *) fail "the archive has an entry that is neither a file nor a directory: '$_l'" ;;
    esac
  done
  IFS="$_old_ifs"
  [ "$_count" -eq 1 ] || fail "the archive must hold exactly one 'robotelos' entry, it holds $_count"
}

main() {
  version=""
  have_version=0
  dir=""
  while [ $# -gt 0 ]; do
    case "$1" in
    --version)
      [ $# -ge 2 ] || fail "--version needs a value"
      version="$2"
      have_version=1
      shift 2
      ;;
    --dir)
      [ $# -ge 2 ] || fail "--dir needs a value"
      dir="$2"
      shift 2
      ;;
    *) fail "unknown argument '$1' (usage: install.sh [--version X.Y.Z] [--dir DIR])" ;;
    esac
  done
  if [ -z "$dir" ]; then
    [ -n "${HOME:-}" ] || fail "HOME is not set, pass --dir"
    dir="$HOME/.local/bin"
  fi
  if [ -n "${ROBOTELOS_INSTALL_BASE_URL:-}" ]; then
    case "$ROBOTELOS_INSTALL_BASE_URL" in
    file://*) ;;
    *) fail "ROBOTELOS_INSTALL_BASE_URL must be a file:// URL (test-only)" ;;
    esac
    RELEASES_BASE="$ROBOTELOS_INSTALL_BASE_URL"
    echo "install: WARNING: ROBOTELOS_INSTALL_BASE_URL is set, downloading from $RELEASES_BASE (test-only); all checks stay on" >&2
  else
    RELEASES_BASE="$RELEASES_URL"
  fi
  os="$(detect_os)" || exit 1
  arch="$(detect_arch)" || exit 1

  trap cleanup EXIT
  trap 'exit 1' INT TERM HUP
  TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/robotelos-install.XXXXXX")" || fail "cannot create a temporary directory"

  if [ "$have_version" -eq 0 ]; then
    version="$(resolve_latest)" || exit 1
  fi
  is_semver "$version" || fail "'$version' is not Semantic Versioning (X.Y.Z or X.Y.Z-rc.N, no leading v)"

  name="robotelos_${version}_${os}_${arch}.tar.gz"
  base="$RELEASES_BASE/download/v$version"
  for f in "$name" checksums.txt checksums.txt.sigstore.json; do
    download "$base/$f" "$TMP_ROOT/$f" || fail "cannot download $base/$f"
  done

  # The checksum entry of the archive, matched exactly (a substring such as <name>.sbom.json does not count).
  entries="$(awk -v n="$name" '$2 == n { print $1 }' "$TMP_ROOT/checksums.txt")"
  [ -n "$entries" ] || fail "no checksum entry for $name in checksums.txt"
  case "$entries" in
  *"$NL"*) fail "checksums.txt has more than one entry for $name" ;;
  esac
  printf '%s\n' "$entries" | grep -Eq '^[0-9a-f]{64}$' || fail "the checksum entry for $name is not a sha256"
  got="$(sha256_of "$TMP_ROOT/$name")" || exit 1
  [ "$got" = "$entries" ] || fail "checksum mismatch for $name"

  if command -v cosign >/dev/null 2>&1; then
    (cd "$TMP_ROOT" && cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$IDENTITY_REGEXP" checksums.txt) ||
      fail "signature verification of checksums.txt failed"
    echo "install: signature of checksums.txt verified with cosign"
  else
    echo "install: NOTICE: cosign is not installed, so the signature of checksums.txt was SKIPPED; only the sha256 checksum was checked" >&2
  fi

  check_listing "$TMP_ROOT/$name"
  mkdir "$TMP_ROOT/x" || fail "cannot create $TMP_ROOT/x"
  tar -xzf "$TMP_ROOT/$name" -C "$TMP_ROOT/x" robotelos || fail "cannot extract robotelos from $name"
  [ -f "$TMP_ROOT/x/robotelos" ] && [ ! -L "$TMP_ROOT/x/robotelos" ] || fail "the extracted robotelos is not a regular file"

  mkdir -p "$dir" || fail "cannot create $dir"
  dir="$(cd "$dir" && pwd)" || fail "cannot enter $dir"
  [ ! -d "$dir/robotelos" ] || fail "$dir/robotelos is a directory; remove it or choose another --dir"
  TMP_BIN="$(mktemp "$dir/.robotelos.XXXXXX")" || fail "cannot write into $dir"
  cp "$TMP_ROOT/x/robotelos" "$TMP_BIN" || fail "cannot copy the binary into $dir"
  chmod 755 "$TMP_BIN" || fail "cannot chmod the binary"
  mv -f "$TMP_BIN" "$dir/robotelos" || fail "cannot move the binary to $dir/robotelos"
  TMP_BIN=""

  case ":${PATH:-}:" in
  *":$dir:"*) ;;
  *) echo "install: $dir is not on your PATH; add it, for example: export PATH=\"$dir:\$PATH\"" ;;
  esac
  "$dir/robotelos" version || fail "'$dir/robotelos version' failed"
}

main "$@"
