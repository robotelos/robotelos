#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The checks that must pass before the manual release job creates the tag v<version> (plan R5.7, ADR 0037). Every
# check fails closed: when it cannot be answered, it fails.
#   1. GITHUB_REF is refs/heads/main
#   2. the version is Semantic Versioning without build metadata
#   3. the tag v<version> does not exist locally and not on origin (git ls-remote --tags origin)
#   4. the version is higher than every other v* tag (buildversion -newer-than-tags, run after fetching origin's tags)
#   5. HEAD is an ancestor of origin/main
#   6. no image ghcr.io/robotelos/robotelos-control-plane:<version> exists (docker buildx imagetools inspect). Only a
#      clear "not found" (manifest unknown, 404) means absent; an authorization error, a network error or any other
#      output fails the check.
# Usage: release-preflight.sh [--skip-image-check] <version>
#   --skip-image-check   for the tests only: skips check 6 and says so. The workflow never passes it.
# BUILDVERSION is the command that computes versions (default: go run ./scripts/buildversion). Tested by
# scripts/release-preflight_test.sh (make release-scripts-test).
set -uo pipefail

BUILDVERSION="${BUILDVERSION:-go run ./scripts/buildversion}"
IMAGE_REPO="ghcr.io/robotelos/robotelos-control-plane"

fail() {
  echo "release-preflight: FAIL: $*" >&2
  exit 1
}

semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

# image_absent REF: 0 only when the registry clearly says that the manifest does not exist. Sets image_output.
image_absent() {
  local ref="$1" status line seen=0
  image_output="$(docker buildx imagetools inspect "$ref" 2>&1)"
  status=$?
  [ "$status" -ne 0 ] || return 1 # found
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "${line//[[:space:]]/}" ] || continue
    case "$line" in
      *"$ref: not found" | *"manifest unknown"* | *"MANIFEST_UNKNOWN"* | *"404 Not Found"*) seen=1 ;;
      *) return 2 ;; # a line that is not a clear "not found": authorization, network, anything else
    esac
  done <<<"$image_output"
  [ "$seen" -eq 1 ] || return 2
  return 0
}

main() {
  local skip_image=0 version=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --skip-image-check) skip_image=1 ;;
      -*) fail "unknown flag $1" ;;
      *)
        [ -z "$version" ] || fail "more than one version given"
        version="$1"
        ;;
    esac
    shift
  done
  [ -n "$version" ] || fail "usage: release-preflight.sh [--skip-image-check] <version>"
  local tag="v$version"

  [ "${GITHUB_REF:-}" = "refs/heads/main" ] || fail "GITHUB_REF is '${GITHUB_REF:-}', the release runs from refs/heads/main only"
  echo "release-preflight: ok: ref is refs/heads/main"

  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  echo "release-preflight: ok: $version is Semantic Versioning"

  if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
    fail "tag $tag already exists locally"
  fi
  local remote_tags
  remote_tags="$(git ls-remote --tags origin "refs/tags/$tag")" || fail "cannot list the tags of origin (git ls-remote failed)"
  [ -z "$remote_tags" ] || fail "tag $tag already exists on origin"
  echo "release-preflight: ok: tag $tag exists neither locally nor on origin"

  git fetch --quiet --tags origin || fail "cannot fetch the tags of origin"
  local msg
  # shellcheck disable=SC2086 # BUILDVERSION is a command with arguments
  if ! msg="$($BUILDVERSION -newer-than-tags "$version" 2>&1)"; then
    fail "$msg"
  fi
  echo "release-preflight: ok: $version is higher than every existing v* tag"

  git fetch --quiet origin "+refs/heads/main:refs/remotes/origin/main" || fail "cannot fetch main from origin"
  git merge-base --is-ancestor HEAD refs/remotes/origin/main || fail "HEAD is not an ancestor of origin/main"
  echo "release-preflight: ok: HEAD is an ancestor of origin/main"

  if [ "$skip_image" = 1 ]; then
    echo "release-preflight: SKIPPED: image check (--skip-image-check, tests only)"
    return 0
  fi
  local ref="$IMAGE_REPO:$version" rc
  image_absent "$ref"
  rc=$?
  case "$rc" in
    0) echo "release-preflight: ok: $ref does not exist" ;;
    1) fail "the image $ref already exists" ;;
    *) fail "cannot tell whether the image $ref exists (only a clear 'not found' counts as absent): $image_output" ;;
  esac
}

main "$@"
