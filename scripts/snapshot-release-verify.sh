#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Checks the rolling pre-release `snapshot` of REPO the way a stranger would (issue #311 acceptance 6, plan R5.16): no
# token, no api.github.com (60 requests an hour per IP), only the direct download URLs
# https://github.com/$REPO/releases/download/snapshot/<asset>. It downloads checksums.txt and checksums.txt.sigstore.json,
# then every archive listed in checksums.txt (lines ending in .tar.gz or .zip), and compares each archive's sha256 with
# its line. checksums.txt also lists files that are not attached to the pre-release (the SBOMs, the installers): those
# are not fetched. A listed archive that cannot be downloaded fails. The bundle is downloaded, not verified: its identity
# is snapshot.yml@refs/heads/main, which the installers do not accept (ADR 0037 decision 20).
#
# Inputs (environment): REPO (owner/name); VERSION (optional): when set, every archive name must contain _<VERSION>_, so
# the release is the one of this snapshot. Needs curl and sha256sum or shasum. Tested by
# scripts/snapshot-release-verify_test.sh (make release-scripts-test).
#
# Verified on 2026-12-11 (a throwaway workflow in the pull request for #311, run 48778042130): GitHub keeps the + of the
# snapshot version in the asset names (for example robotelos_0.1.1-dev.12+abc1234_linux_amd64.tar.gz); the download answers
# 200 with + and with %2B in the URL. The URL here writes + as %2B. If GitHub ever renames the assets, the downloads fail
# here, and that is the signal.
set -euo pipefail

die() {
  echo "snapshot-release-verify: $*" >&2
  exit 1
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d' ' -f1
  else
    die "neither sha256sum nor shasum is installed"
  fi
}

# fetch NAME: downloads the asset NAME into $dir, anonymously.
fetch() {
  local url="https://github.com/$REPO/releases/download/snapshot/${1//+/%2B}"
  curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$dir/$1" "$url" || die "cannot download $1 from $url"
}

main() {
  [ -n "${REPO:-}" ] || die "REPO is not set"
  [[ "$REPO" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || die "REPO must be owner/name, not '$REPO'"
  dir="$(mktemp -d)"
  trap 'rm -rf "$dir"' EXIT

  fetch checksums.txt
  fetch checksums.txt.sigstore.json
  [ -s "$dir/checksums.txt.sigstore.json" ] || die "checksums.txt.sigstore.json is empty"

  # Every name is checked before the first archive is downloaded.
  local -a names=() sums=()
  local want name
  while read -r want name; do
    case "$name" in
      *.tar.gz | *.zip) ;;
      *) continue ;;
    esac
    [[ "$name" =~ ^[A-Za-z0-9][A-Za-z0-9_.+-]*$ ]] || die "unsafe archive name in checksums.txt: '$name'"
    [[ "$want" =~ ^[0-9a-f]{64}$ ]] || die "not a sha256 for $name in checksums.txt: '$want'"
    if [ -n "${VERSION:-}" ] && [[ "$name" != *"_${VERSION}_"* ]]; then
      die "$name is not an archive of version $VERSION"
    fi
    names+=("$name")
    sums+=("$want")
  done <"$dir/checksums.txt"
  [ "${#names[@]}" -gt 0 ] || die "checksums.txt lists no archive (*.tar.gz, *.zip)"

  local i got
  for i in "${!names[@]}"; do
    fetch "${names[$i]}"
    got="$(sha256 "$dir/${names[$i]}")"
    [ "$got" = "${sums[$i]}" ] || die "sha256 of ${names[$i]} is $got, checksums.txt says ${sums[$i]}"
    echo "ok   ${names[$i]}"
  done
  echo "snapshot-release-verify: ${#names[@]} archives of $REPO release snapshot match checksums.txt"
}

main "$@"
