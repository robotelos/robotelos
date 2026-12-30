#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The checks that must pass before a real release (plan R5.7, ADR 0037). Every check fails closed: when it cannot be
# answered, it fails. Two modes:
#
# Manual mode (the manual job, before it creates the tag): release-preflight.sh <version>
#   1. GITHUB_REF is refs/heads/main
#   2. the version is Semantic Versioning without build metadata
#   3. the tag v<version> does not exist locally and not on origin (git ls-remote --tags origin)
#   4. the version is higher than every other v* tag (buildversion --newer-than-tags, run after fetching origin's tags)
#   5. HEAD is an ancestor of origin/main
#
# Tag-push mode (the tag exists): release-preflight.sh --tag-push <version>
#   1. GITHUB_REF is exactly refs/tags/v<version>
#   2. the version is Semantic Versioning without build metadata
#   3. the PEELED commit of the tag is the same locally (git rev-parse v<version>^{commit}), on origin (git ls-remote
#      origin refs/tags/v<version>^{}, the plain ref line for a lightweight tag) and HEAD
#   4. the version is higher than every other v* tag (the requested tag itself is left out)
#   5. the tagged commit is an ancestor of origin/main
#
# Both modes then run, and both need the environment the workflow sets:
#   6. none of the seven images ghcr.io/robotelos/robotelos-{control-plane,data-plane,fleet-agent,operator,mcp-server,
#      migrate,mcpmock}:<version> exists (docker buildx imagetools inspect). Only a clear "not found" means absent; an
#      authorization error, a network error or any other output fails the check. The workflow must log in to GHCR
#      (docker/login-action) BEFORE it runs this script and then set GHCR_AUTHENTICATED=true; without that variable the
#      check refuses, because an anonymous "not found" is not trustworthy for a private package. UNVERIFIED: what GHCR
#      answers for a package that does not exist yet (first release 0.1.0). NAME_UNKNOWN and "denied" are treated as
#      "cannot tell" and fail, which can block the very first release; MAINTAINERS.md says how to verify it once with
#      an authenticated call and what to do. The same check, with the same rule, covers the two Helm charts
#      ghcr.io/robotelos/charts/robotelos-{control,data}:<version> (issue 659): a chart version is never overwritten.
#   7. no GitHub release, published or DRAFT, exists for v<version>: gh api --paginate repos/$GITHUB_REPOSITORY/releases.
#      Drafts are listed only to a token with push access, so the workflow sets RELEASE_TOKEN_CAN_WRITE=true in the job
#      where contents: write is granted; without it the check refuses. An empty list with the flag means none. Any gh
#      error fails.
#
# Usage: release-preflight.sh [--tag-push] [--skip-image-and-release-checks] <version>
#   --skip-image-and-release-checks   for the tests only: skips checks 6 and 7 and says so. The workflow never passes it.
# BUILDVERSION is the command that computes versions (default: go run ./scripts/buildversion). Tested by
# scripts/release-preflight_test.sh (make release-scripts-test).
set -uo pipefail

BUILDVERSION="${BUILDVERSION:-go run ./scripts/buildversion}"
IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
# The Helm charts of a release (issue 659); the chart version equals the release version (ADR 0037 decision 18).
CHART_REGISTRY="ghcr.io/robotelos/charts"
CHARTS="robotelos-control robotelos-data"

fail() {
  echo "release-preflight: FAIL: $*" >&2
  exit 1
}

semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

# image_absent REF (0 absent, 1 found, 2 cannot tell; sets image_output).
# shellcheck source=scripts/release-registry-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/release-registry-lib.sh"

# check_images VERSION: check 6 for all seven images and the two Helm charts (issue 659).
check_images() {
  local version="$1" img ref rc
  [ "${GHCR_AUTHENTICATED:-}" = "true" ] || fail "GHCR_AUTHENTICATED is not 'true': the image check needs a logged-in docker (the workflow logs in to GHCR before the preflight and then sets it); an anonymous 'not found' is not trusted"
  for img in $IMAGES; do
    ref="$IMAGE_REGISTRY/$img:$version"
    image_absent "$ref"
    rc=$?
    case "$rc" in
      0) echo "release-preflight: ok: $ref does not exist" ;;
      1) fail "the image $ref already exists" ;;
      *) fail "cannot tell whether the image $ref exists (only a clear 'not found' counts as absent): $image_output" ;;
    esac
  done
  for img in $CHARTS; do
    ref="$CHART_REGISTRY/$img:$version"
    image_absent "$ref"
    rc=$?
    case "$rc" in
      0) echo "release-preflight: ok: the chart $ref does not exist" ;;
      1) fail "the chart $ref already exists: a published chart version is never overwritten" ;;
      *) fail "cannot tell whether the chart $ref exists (only a clear 'not found' counts as absent): $image_output" ;;
    esac
  done
}

# check_release TAG: check 7.
check_release() {
  local tag="$1" listing line
  [ "${RELEASE_TOKEN_CAN_WRITE:-}" = "true" ] || fail "RELEASE_TOKEN_CAN_WRITE is not 'true': draft releases are listed only to a token with push access (the workflow sets it where contents: write is granted)"
  [ -n "${GITHUB_REPOSITORY:-}" ] || fail "GITHUB_REPOSITORY is not set"
  listing="$(gh api --paginate "repos/$GITHUB_REPOSITORY/releases" --jq '.[].tag_name' 2>&1)" || fail "cannot list the GitHub releases (gh api failed): $listing"
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ "$line" != "$tag" ] || fail "the GitHub release $tag already exists (published or draft)"
  done <<<"$listing"
  echo "release-preflight: ok: no GitHub release (published or draft) for $tag"
}

# tag_push_checks VERSION: checks 3 to 5 of the tag-push mode.
tag_push_checks() {
  local version="$1" tag="v$1" local_commit remote_lines line remote_commit="" plain="" peeled="" head
  local_commit="$(git rev-parse -q --verify "refs/tags/$tag^{commit}")" || fail "tag $tag does not exist locally"
  remote_lines="$(git ls-remote origin "refs/tags/$tag" "refs/tags/$tag^{}")" || fail "cannot list the tags of origin (git ls-remote failed)"
  while IFS= read -r line; do
    line="${line%$'\r'}"
    case "$line" in
      *$'\t'"refs/tags/$tag^{}") peeled="${line%%$'\t'*}" ;;
      *$'\t'"refs/tags/$tag") plain="${line%%$'\t'*}" ;;
    esac
  done <<<"$remote_lines"
  remote_commit="${peeled:-$plain}"
  [ -n "$remote_commit" ] || fail "tag $tag does not exist on origin"
  [ "$local_commit" = "$remote_commit" ] || fail "tag $tag differs: local commit $local_commit, origin commit $remote_commit"
  head="$(git rev-parse -q --verify HEAD)" || fail "cannot resolve HEAD"
  [ "$local_commit" = "$head" ] || fail "tag $tag points at $local_commit, but HEAD is $head"
  echo "release-preflight: ok: tag $tag is on HEAD, locally and on origin ($head)"
}

main() {
  local skip_image=0 tag_push=0 version=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --skip-image-and-release-checks) skip_image=1 ;;
      --tag-push) tag_push=1 ;;
      -*) fail "unknown flag $1" ;;
      *)
        [ -z "$version" ] || fail "more than one version given"
        version="$1"
        ;;
    esac
    shift
  done
  [ -n "$version" ] || fail "usage: release-preflight.sh [--tag-push] [--skip-image-and-release-checks] <version>"
  local tag="v$version"

  if [ "$tag_push" = 1 ]; then
    [ "${GITHUB_REF:-}" = "refs/tags/$tag" ] || fail "GITHUB_REF is '${GITHUB_REF:-}', a tag-push release runs from refs/tags/$tag only"
    echo "release-preflight: ok: ref is refs/tags/$tag"
  else
    [ "${GITHUB_REF:-}" = "refs/heads/main" ] || fail "GITHUB_REF is '${GITHUB_REF:-}', the release runs from refs/heads/main only"
    echo "release-preflight: ok: ref is refs/heads/main"
  fi

  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  echo "release-preflight: ok: $version is Semantic Versioning"

  if [ "$tag_push" = 1 ]; then
    tag_push_checks "$version"
  else
    if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
      fail "tag $tag already exists locally"
    fi
    local remote_tags
    remote_tags="$(git ls-remote --tags origin "refs/tags/$tag")" || fail "cannot list the tags of origin (git ls-remote failed)"
    [ -z "$remote_tags" ] || fail "tag $tag already exists on origin"
    echo "release-preflight: ok: tag $tag exists neither locally nor on origin"
  fi

  git fetch --quiet --tags origin || fail "cannot fetch the tags of origin"
  local msg
  # shellcheck disable=SC2086 # BUILDVERSION is a command with arguments
  if ! msg="$($BUILDVERSION --newer-than-tags "$version" 2>&1)"; then
    fail "$msg"
  fi
  echo "release-preflight: ok: $version is higher than every other v* tag"

  git fetch --quiet origin "+refs/heads/main:refs/remotes/origin/main" || fail "cannot fetch main from origin"
  git merge-base --is-ancestor HEAD refs/remotes/origin/main || fail "HEAD is not an ancestor of origin/main"
  echo "release-preflight: ok: HEAD is an ancestor of origin/main"

  if [ "$skip_image" = 1 ]; then
    echo "release-preflight: SKIPPED: image check AND release check (--skip-image-and-release-checks, tests only; a maintainer must not pass it)"
    return 0
  fi
  check_images "$version"
  check_release "$tag"
}

main "$@"
