#!/bin/sh
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Installs the robotelos CLI from a GitHub release of robotelos/robotelos. POSIX sh, no sudo, no profile edits.
#
# Usage: install.sh [--version X.Y.Z | --snapshot] [--dir DIR] [--tools]
#   --snapshot install the rolling preview: matching CLI, tools and server binaries. Requires cosign.
#   --version  a strict Semantic Version without a leading v, a pre-release such as 1.3.0-rc.1 is allowed here.
#              Default: the newest STABLE release, found by following the redirect of
#              https://github.com/robotelos/robotelos/releases/latest. A redirect to anything that is not exactly
#              vX.Y.Z (for example a -rc tag) is refused.
#   --dir      the target directory (default $HOME/.local/bin). It is created when missing.
#   --tools    also install robotelos-arc, robotelos-chat and robotelos-mcpmock from robotelos-tools_<version>_<os>_<arch>.tar.gz.
#              With it cosign is REQUIRED: without cosign on PATH (as an absolute path) nothing is downloaded or written.
#
# What it does: downloads robotelos_<version>_<os>_<arch>.tar.gz (with --tools also the tools archive), checksums.txt
# and checksums.txt.sigstore.json from https://github.com/robotelos/robotelos/releases/download/v<version>/ over HTTPS
# (TLS 1.2 or newer); requires the exact checksums.txt entry of each archive to match its sha256; if cosign is on PATH,
# verifies the signature of checksums.txt (the install FAILS when that check fails; without cosign and without --tools
# the install continues and prints a notice that the signature was not verified, the checksum is still enforced);
# validates every entry of every archive (an absolute path, a `.` or `..` component, a link entry or an entry other
# than the expected binaries, LICENSE and third-party/** is refused) before anything touches <dir>; extracts only the
# binaries; stages them in <dir>, copies existing ones to backups and renames the new ones over them (a target is never
# missing), rolling back all of them on any failure or interrupt; runs `robotelos version` (and with --tools `--version` of
# robotelos-arc, robotelos-chat and robotelos-mcpmock; a failing check of a tool rolls all four back to the previous files).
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
SNAPSHOT_IDENTITY_REGEXP='^https://github.com/robotelos/robotelos/\.github/workflows/snapshot\.yml@refs/heads/main$'
SEMVER_RE='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'
STABLE_RE='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
NL='
'

TMP_ROOT=""
# The install transaction: TX_N targets; per target i: TX_TARGET_i (final path), TX_STAGE_i (the staged new file in
# the install dir), TX_BAK_i (the backup path), TX_BACKED_i=1 once TX_BAK_i holds a complete copy of the previous
# target (set only after the copy succeeded), TX_NEW_i=1 when there was no previous target (set before the new file is
# renamed into place). The target is never missing: the backup is a copy and the new file is renamed over the target.
# TX_ACTIVE=1 while a failure or an interrupt must roll every target back.
TX_N=0
TX_ACTIVE=0

fail() {
  echo "install: FAIL: $*" >&2
  exit 1
}

# rollback: renames every complete backup over its target and removes every new file that had no previous one. A
# target without a complete backup was not touched (its partial backup is removed by cleanup). A backup that cannot be
# put back is kept and named, never deleted.
rollback() {
  _i=1
  _ok=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_t=\$TX_TARGET_$_i _b=\$TX_BAK_$_i _k=\$TX_BACKED_$_i _w=\$TX_NEW_$_i"
    if [ "$_k" = 1 ]; then
      if mv -f "$_b" "$_t"; then
        eval "TX_BACKED_$_i=0"
      else
        echo "install: ERROR: cannot restore $_t; the previous file is kept as $_b" >&2
        _ok=0
      fi
    elif [ "$_w" = 1 ]; then
      rm -f "$_t" || {
        echo "install: ERROR: cannot remove the new $_t" >&2
        _ok=0
      }
    fi
    eval "TX_NEW_$_i=0"
    _i=$((_i + 1))
  done
  TX_ACTIVE=0
  if [ "$_ok" = 1 ]; then
    echo "install: rolled back: the install directory holds the previous files again" >&2
  else
    echo "install: ERROR: the roll back was incomplete, see the messages above" >&2
  fi
}

cleanup() {
  trap '' INT TERM HUP
  [ "$TX_ACTIVE" != 1 ] || rollback
  _i=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_s=\$TX_STAGE_$_i _b=\$TX_BAK_$_i _k=\$TX_BACKED_$_i"
    [ -z "$_s" ] || rm -f "$_s"
    # A complete backup that was not put back (a failed restore) is kept; a placeholder or a partial copy is removed.
    [ -z "$_b" ] || [ "$_k" = 1 ] || rm -f "$_b"
    _i=$((_i + 1))
  done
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

# archive_url BASE NAME: snapshot asset names include a literal + in the version.
archive_url() {
  printf '%s/%s\n' "$1" "$(printf '%s' "$2" | sed 's/+/%2B/g')"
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

# check_listing ARCHIVE BINARY...: every entry is relative, has no . or .. component, is a file or a directory and is
# one of the BINARY names, LICENSE or under third-party/ (the layout of .goreleaser.yaml); each BINARY is there once.
check_listing() {
  _archive="$1"
  shift
  _names="$(tar -tzf "$_archive")" || fail "cannot list $_archive"
  _types="$(tar -tvzf "$_archive")" || fail "cannot list $_archive"
  _old_ifs="$IFS"
  IFS="$NL"
  for _n in $_names; do
    case "$_n" in
    /* | [A-Za-z]:* | *\\* | .. | ../* | */.. | */../* | . | ./* | */. | */./*) fail "the archive has the unsafe entry '$_n'" ;;
    esac
    _known=0
    case "$_n" in
    LICENSE | THIRD_PARTY_NOTICES.md | third-party/ | third-party/*) _known=1 ;;
    esac
    for _b in "$@"; do
      [ "$_n" != "$_b" ] || _known=1
    done
    [ "$_known" -eq 1 ] || fail "the archive ${_archive##*/} has the unexpected entry '$_n'"
  done
  for _l in $_types; do
    case "$_l" in
    -* | d*) ;;
    *) fail "the archive has an entry that is neither a file nor a directory: '$_l'" ;;
    esac
  done
  IFS="$_old_ifs"
  for _b in "$@"; do
    _count="$(printf '%s\n' "$_names" | grep -cxF -- "$_b")" || true
    [ "$_count" -eq 1 ] || fail "the archive ${_archive##*/} must hold exactly one '$_b' entry, it holds $_count"
  done
}

# verify_checksum NAME: the exact checksums.txt entry of NAME (a substring such as <name>.sbom.json does not count)
# matches the sha256 of $TMP_ROOT/NAME.
verify_checksum() {
  _entries="$(awk -v n="$1" '$2 == n { print $1 }' "$TMP_ROOT/checksums.txt")"
  [ -n "$_entries" ] || fail "no checksum entry for $1 in checksums.txt"
  case "$_entries" in
  *"$NL"*) fail "checksums.txt has more than one entry for $1" ;;
  esac
  printf '%s\n' "$_entries" | grep -Eq '^[0-9a-f]{64}$' || fail "the checksum entry for $1 is not a sha256"
  _got="$(sha256_of "$TMP_ROOT/$1")" || exit 1
  [ "$_got" = "$_entries" ] || fail "checksum mismatch for $1"
}

# snapshot_version reads the only CLI archive for this platform from the verified manifest.
snapshot_version() {
  _suffix="_${os}_${arch}.tar.gz"
  _names="$(awk -v suffix="$_suffix" '
    $2 ~ /^robotelos_/ && substr($2, length($2) - length(suffix) + 1) == suffix { print $2 }
  ' "$TMP_ROOT/checksums.txt")"
  _v="${_names#robotelos_}"
  _v="${_v%"$_suffix"}"
  case "$_v" in
  *"$NL"*) return 1 ;;
  esac
  printf '%s\n' "$_v" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+-dev\.[0-9]+\+[a-f0-9]+$' || return 1
  printf '%s\n' "$_v"
}

# tx_add NAME SOURCE: adds the target $dir/NAME, filled from SOURCE, to the transaction.
tx_add() {
  TX_N=$((TX_N + 1))
  eval "TX_NAME_$TX_N=\$1 TX_SRC_$TX_N=\$2 TX_TARGET_$TX_N=\$dir/\$1 TX_STAGE_$TX_N='' TX_BAK_$TX_N='' TX_BACKED_$TX_N=0 TX_NEW_$TX_N=0"
}

# tx_install: checks every target, stages every new file in $dir, then for each target copies the old file (if any) to
# a backup and renames the new one over it. Any failure or interrupt exits; the EXIT trap rolls back. Leaves
# TX_ACTIVE=1.
tx_install() {
  _i=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_n=\$TX_NAME_$_i _t=\$TX_TARGET_$_i"
    [ ! -d "$_t" ] || fail "$_t is a directory; remove it or choose another --dir"
    if [ -e "$_t" ] || [ -L "$_t" ]; then
      [ -f "$_t" ] || [ -L "$_t" ] || fail "$_t is not a regular file; remove it or choose another --dir"
    fi
    _i=$((_i + 1))
  done
  _i=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_n=\$TX_NAME_$_i _src=\$TX_SRC_$_i"
    _s="$(mktemp "$dir/.$_n.new.XXXXXX")" || fail "cannot write into $dir"
    eval "TX_STAGE_$_i=\$_s"
    cp "$_src" "$_s" || fail "cannot copy $_n into $dir"
    chmod 755 "$_s" || fail "cannot chmod $_s"
    _b="$(mktemp "$dir/.$_n.bak.XXXXXX")" || fail "cannot write into $dir"
    eval "TX_BAK_$_i=\$_b"
    _i=$((_i + 1))
  done
  TX_ACTIVE=1
  _i=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_t=\$TX_TARGET_$_i _s=\$TX_STAGE_$_i _b=\$TX_BAK_$_i"
    if [ -e "$_t" ] || [ -L "$_t" ]; then
      # A copy, not a move, so the target is never missing. The empty mktemp placeholder goes first: cp -P does not
      # replace an existing file with a link on every cp. -R makes -P apply to the operand on BSD/macOS cp too, so a
      # symlink (also a dangling one) is copied as a link on GNU, BSD and busybox cp.
      rm -f "$_b" || fail "cannot remove the placeholder $_b"
      cp -RPp "$_t" "$_b" || fail "cannot back up the previous $_t"
      eval "TX_BACKED_$_i=1"
    else
      eval "TX_NEW_$_i=1"
    fi
    mv -f "$_s" "$_t" || fail "cannot move the new file to $_t"
    eval "TX_STAGE_$_i=''"
    _i=$((_i + 1))
  done
}

# tx_commit: keeps the new files and removes the backups.
tx_commit() {
  TX_ACTIVE=0
  _i=1
  while [ "$_i" -le "$TX_N" ]; do
    eval "_b=\$TX_BAK_$_i"
    eval "TX_BACKED_$_i=0 TX_NEW_$_i=0"
    rm -f "$_b" || echo "install: NOTICE: cannot remove the backup $_b" >&2
    eval "TX_BAK_$_i=''"
    _i=$((_i + 1))
  done
}

main() {
  version=""
  have_version=0
  dir=""
  tools=0
  snapshot=0
  identity="$IDENTITY_REGEXP"
  COSIGN=""
  while [ $# -gt 0 ]; do
    case "$1" in
    --snapshot)
      snapshot=1
      shift
      ;;
    --tools)
      tools=1
      shift
      ;;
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
    *) fail "unknown argument '$1' (usage: install.sh [--version X.Y.Z | --snapshot] [--dir DIR] [--tools])" ;;
    esac
  done
  if [ "$snapshot" -eq 1 ]; then
    [ "$have_version" -eq 0 ] || fail "--snapshot cannot be combined with --version"
    tools=1
    identity="$SNAPSHOT_IDENTITY_REGEXP"
  fi
  if [ "$tools" -eq 1 ]; then
    # For tools and snapshots, resolve cosign to an absolute path before any download. It
    # runs inside the temporary directory, where a relative PATH entry would find another program.
    COSIGN="$(command -v cosign 2>/dev/null)" || COSIGN=""
    cosign_option=--tools
    [ "$snapshot" -eq 0 ] || cosign_option=--snapshot
    [ -n "$COSIGN" ] || fail "$cosign_option needs cosign on PATH to verify the signature of the release (https://docs.sigstore.dev/cosign/system_config/installation/); nothing was downloaded or written"
    case "$COSIGN" in
    /*) ;;
    *) fail "cosign resolves to '$COSIGN', not to an absolute path of a program; put an absolute directory on PATH; nothing was downloaded or written" ;;
    esac
    [ -f "$COSIGN" ] && [ -x "$COSIGN" ] || fail "'$COSIGN' is not an executable file; nothing was downloaded or written"
  fi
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

  if [ "$snapshot" -eq 1 ]; then
    base="$RELEASES_BASE/download/snapshot"
  else
    if [ "$have_version" -eq 0 ]; then
      version="$(resolve_latest)" || exit 1
    fi
    is_semver "$version" || fail "'$version' is not Semantic Versioning (X.Y.Z or X.Y.Z-rc.N, no leading v)"
    base="$RELEASES_BASE/download/v$version"
  fi
  for f in checksums.txt checksums.txt.sigstore.json; do
    download "$base/$f" "$TMP_ROOT/$f" || fail "cannot download $base/$f"
  done

  if [ -n "$COSIGN" ]; then
    (cd "$TMP_ROOT" && "$COSIGN" verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$identity" checksums.txt) ||
      fail "signature verification of checksums.txt failed"
    echo "install: signature of checksums.txt verified with cosign"
  elif command -v cosign >/dev/null 2>&1; then
    (cd "$TMP_ROOT" && cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$identity" checksums.txt) ||
      fail "signature verification of checksums.txt failed"
    echo "install: signature of checksums.txt verified with cosign"
  else
    echo "install: NOTICE: cosign is not installed, so the signature of checksums.txt was SKIPPED; only the sha256 checksum was checked" >&2
  fi

  if [ "$snapshot" -eq 1 ]; then
    version="$(snapshot_version)" || fail "expected exactly one snapshot CLI archive for $os/$arch in the signed checksums"
  fi
  name="robotelos_${version}_${os}_${arch}.tar.gz"
  tname="robotelos-tools_${version}_${os}_${arch}.tar.gz"
  server_name="robotelos-server_${version}_${os}_${arch}.tar.gz"

  download "$(archive_url "$base" "$name")" "$TMP_ROOT/$name" || fail "cannot download $base/$name"
  verify_checksum "$name"
  if [ "$tools" -eq 1 ]; then
    download "$(archive_url "$base" "$tname")" "$TMP_ROOT/$tname" ||
      fail "the release v$version has no tools archive $tname (cannot download $base/$tname); nothing was installed"
    verify_checksum "$tname"
  fi
  if [ "$snapshot" -eq 1 ]; then
    download "$(archive_url "$base" "$server_name")" "$TMP_ROOT/$server_name" ||
      fail "cannot download $base/$server_name; retry if the rolling snapshot has been replaced"
    verify_checksum "$server_name"
  fi

  check_listing "$TMP_ROOT/$name" robotelos
  [ "$tools" -eq 0 ] || check_listing "$TMP_ROOT/$tname" robotelos-arc robotelos-chat robotelos-mcpmock
  mkdir "$TMP_ROOT/x" || fail "cannot create $TMP_ROOT/x"
  tar -xzf "$TMP_ROOT/$name" -C "$TMP_ROOT/x" robotelos || fail "cannot extract robotelos from $name"
  bins="robotelos"
  if [ "$tools" -eq 1 ]; then
    mkdir "$TMP_ROOT/t" || fail "cannot create $TMP_ROOT/t"
    tar -xzf "$TMP_ROOT/$tname" -C "$TMP_ROOT/t" robotelos-arc robotelos-chat robotelos-mcpmock || fail "cannot extract the tools from $tname"
    bins="robotelos robotelos-arc robotelos-chat robotelos-mcpmock"
  fi
  for b in $bins; do
    src="$TMP_ROOT/t/$b"
    [ "$b" != robotelos ] || src="$TMP_ROOT/x/$b"
    [ -f "$src" ] && [ ! -L "$src" ] || fail "the extracted $b is not a regular file"
  done

  server_bins="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-mcp-server robotelos-migrate"
  if [ "$snapshot" -eq 1 ]; then
    # shellcheck disable=SC2086 # fixed list of binary file names
    check_listing "$TMP_ROOT/$server_name" $server_bins
    mkdir "$TMP_ROOT/server" || fail "cannot create the server staging directory"
    # shellcheck disable=SC2086 # fixed list of binary file names
    tar -xzf "$TMP_ROOT/$server_name" -C "$TMP_ROOT/server" $server_bins || fail "cannot extract the server binaries"
    for b in $server_bins; do
      [ -f "$TMP_ROOT/server/$b" ] && [ ! -L "$TMP_ROOT/server/$b" ] || fail "the extracted $b is not a regular file"
    done
  fi

  mkdir -p "$dir" || fail "cannot create $dir"
  dir="$(cd "$dir" && pwd)" || fail "cannot enter $dir"
  tx_add robotelos "$TMP_ROOT/x/robotelos"
  if [ "$tools" -eq 1 ]; then
    tx_add robotelos-arc "$TMP_ROOT/t/robotelos-arc"
    tx_add robotelos-chat "$TMP_ROOT/t/robotelos-chat"
    tx_add robotelos-mcpmock "$TMP_ROOT/t/robotelos-mcpmock"
  fi
  if [ "$snapshot" -eq 1 ]; then
    for b in $server_bins; do
      tx_add "$b" "$TMP_ROOT/server/$b"
    done
  fi
  tx_install
  # Keep all tools in the transaction until every version check succeeds.
  [ "$tools" -eq 1 ] || tx_commit

  case ":${PATH:-}:" in
  *":$dir:"*) ;;
  *) echo "install: $dir is not on your PATH; add it, for example: export PATH=\"$dir:\$PATH\"" ;;
  esac
  "$dir/robotelos" version || fail "'$dir/robotelos version' failed"
  if [ "$tools" -eq 1 ]; then
    "$dir/robotelos-arc" --version || fail "'$dir/robotelos-arc --version' failed"
    "$dir/robotelos-chat" --version || fail "'$dir/robotelos-chat --version' failed"
    "$dir/robotelos-mcpmock" --version || fail "'$dir/robotelos-mcpmock --version' failed"
    if [ "$snapshot" -eq 1 ]; then
      for b in $server_bins; do
        "$dir/$b" --version || fail "'$dir/$b --version' failed"
      done
      tx_commit
      echo "install: installed the Robotelos snapshot $version in $dir"
    else
      tx_commit
      echo "install: installed robotelos, robotelos-arc, robotelos-chat and robotelos-mcpmock in $dir"
    fi

  fi
}

main "$@"
