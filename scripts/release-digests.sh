#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Prints the digest of each of the seven release images as ghcr.io/robotelos/<image>@sha256:<digest> (plan R5.7: signing,
# attestation and the smoke test use the digest, never the tag). Fails closed: an image that cannot be inspected, or a
# digest that is not sha256:<64 hex characters>, fails the run.
#
# Usage: release-digests.sh [--revision <commit>] <version>
#   --revision <commit>  also checks that, for every platform of every image, the config label
#                        org.opencontainers.image.revision equals the 40-character commit. It reads the labels from
#                        `docker buildx imagetools inspect --format '{{json .Image}}'` (a map of one entry per platform
#                        that holds "architecture" and the config) without jq: the number of revision labels must equal
#                        the number of "architecture" entries and every one must equal the commit. UNVERIFIED against a
#                        real GoReleaser image: the first release candidate shows it; if it does not hold, move the
#                        label check into the smoke job.
# The digest is the top-level `digest` of `--format '{{json .Manifest}}'` (the index digest of a multi-architecture
# image; checked with a real inspect of gcr.io/distroless/static-debian12:nonroot). Tested by
# scripts/release-digests_test.sh (make release-scripts-test).
set -uo pipefail

IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
# The same pattern as scripts/release-preflight.sh: the version is checked before any command uses it.
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

fail() {
  echo "release-digests: FAIL: $*" >&2
  exit 1
}

# first_digest OUTPUT: the value of the first "digest" key.
first_digest() {
  local line
  while IFS= read -r line; do
    line="${line%$'\r'}"
    if [[ "$line" =~ \"digest\"[[:space:]]*:[[:space:]]*\"([^\"]*)\" ]]; then
      printf '%s' "${BASH_REMATCH[1]}"
      return 0
    fi
  done <<<"$1"
  return 1
}

check_revision() {
  local ref="$1" commit="$2" cfg line archs=0 revs=0
  cfg="$(docker buildx imagetools inspect "$ref" --format '{{json .Image}}' 2>&1)" || fail "cannot read the image config of $ref: $cfg"
  while IFS= read -r line; do
    line="${line%$'\r'}"
    if [[ "$line" =~ \"architecture\"[[:space:]]*: ]]; then
      archs=$((archs + 1))
    elif [[ "$line" =~ \"org\.opencontainers\.image\.revision\"[[:space:]]*:[[:space:]]*\"([^\"]*)\" ]]; then
      [ "${BASH_REMATCH[1]}" = "$commit" ] || fail "$ref: label org.opencontainers.image.revision is '${BASH_REMATCH[1]}', want $commit"
      revs=$((revs + 1))
    fi
  done <<<"$cfg"
  [ "$archs" -gt 0 ] || fail "$ref: no platform in the image config"
  [ "$revs" -eq "$archs" ] || fail "$ref: $revs of $archs platforms carry the label org.opencontainers.image.revision"
}

main() {
  local version="" commit=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --revision)
        [ $# -ge 2 ] || fail "--revision needs a commit"
        commit="$2"
        shift
        ;;
      -*) fail "unknown flag $1" ;;
      *)
        [ -z "$version" ] || fail "more than one version given"
        version="$1"
        ;;
    esac
    shift
  done
  [ -n "$version" ] || fail "usage: release-digests.sh [--revision <commit>] <version>"
  case "$version" in
    v*) fail "give the version without the leading v: '$version'" ;;
  esac
  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  if [ -n "$commit" ] && ! [[ "$commit" =~ ^[0-9a-f]{40}$ ]]; then
    fail "--revision must be a full 40-character lowercase commit, got '$commit'"
  fi

  local img ref manifest digest lines=""
  for img in $IMAGES; do
    ref="$IMAGE_REGISTRY/$img:$version"
    manifest="$(docker buildx imagetools inspect "$ref" --format '{{json .Manifest}}' 2>&1)" || fail "cannot inspect $ref: $manifest"
    digest="$(first_digest "$manifest")" || fail "$ref: no digest in the inspect output"
    [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "$ref: '$digest' is not a sha256 digest"
    if [ -n "$commit" ]; then
      check_revision "$ref" "$commit"
    fi
    lines+="$IMAGE_REGISTRY/$img@$digest"$'\n'
  done
  printf '%s' "$lines"
}

main "$@"
