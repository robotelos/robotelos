#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Publishes the draft GitHub release of v<version> after the smoke test passed and, for a stable version only, moves
# the image tags X.Y and latest to the digests of the seven images (ADR 0037 decision 19: `latest` moves last).
#
# Usage: release-promote.sh <owner/repo> <version> <commit>
# Environment: GH_TOKEN, RELEASE_TOKEN_CAN_WRITE=true (the caller states that GH_TOKEN can write contents and the
# docker login can write packages), IMAGE_DIGESTS = the exact output of scripts/release-digests.sh (seven lines
# ghcr.io/robotelos/<image>@sha256:<64 hex>). BUILDVERSION is the command that compares versions (default:
# go run ./scripts/buildversion), run in the checkout that holds the v* tags.
#
# Order, and every step stops the run at its first failure:
#   1. validate the arguments and the environment (nothing is called before they are valid)
#   2. the version must be higher than every other v* tag (buildversion --newer-than-tags; its own tag is left out)
#   3. release v<version> must exist exactly once; a stable version needs prerelease=false, a pre-release version
#      prerelease=true
#   3b. the Helm charts (issue 659): for a DRAFT `release-charts.sh publish` (download the attached .tgz, check its sha256
#      against CHART_SHA256S and its provenance, push, sign and verify by digest); for an already published release
#      `release-charts.sh verify` (no push, no signature). RELEASE_CHARTS overrides the command (tests).
#   4. a DRAFT is published (gh release edit --draft=false, with --latest for a stable version and --latest=false for
#      a pre-release version); an already published release is not edited, so a re-run is idempotent
#   5. LAST, for a stable version only: docker buildx imagetools create -t <image>:X.Y and :latest of each image
#      digest. A pre-release version never retags. The exact version tag is never touched.
# `commit` is only validated here (the same 40-hex value the smoke test gets); the release was built from it by the
# workflow. Tested by scripts/release-promote_test.sh (make release-scripts-test).
set -uo pipefail

BUILDVERSION="${BUILDVERSION:-go run ./scripts/buildversion}"
RELEASE_CHARTS="${RELEASE_CHARTS:-bash $(dirname "${BASH_SOURCE[0]}")/release-charts.sh}"
IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
# The same pattern as scripts/release-preflight.sh: the version is checked before any command uses it.
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

fail() {
  echo "release-promote: FAIL: $*" >&2
  exit 1
}

# The validated reference (registry/image@sha256:digest) of each image, set by parse_digests.
declare -A DIGEST_REF=()

# parse_digests TEXT: exactly seven distinct known images, each ghcr.io/robotelos/<image>@sha256:<64 lowercase hex>.
parse_digests() {
  local line img n=0 known
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    [[ "$line" =~ ^$IMAGE_REGISTRY/([a-z0-9-]+)@sha256:[0-9a-f]{64}$ ]] || fail "IMAGE_DIGESTS: '$line' is not $IMAGE_REGISTRY/<image>@sha256:<64 hex>"
    img="${BASH_REMATCH[1]}"
    known=0
    for k in $IMAGES; do [ "$k" = "$img" ] && known=1; done
    [ "$known" = 1 ] || fail "IMAGE_DIGESTS: '$img' is not one of the seven release images"
    [ -z "${DIGEST_REF[$img]:-}" ] || fail "IMAGE_DIGESTS: image '$img' appears twice"
    DIGEST_REF[$img]="$line"
    n=$((n + 1))
  done <<<"$1"
  [ "$n" -eq 7 ] || fail "IMAGE_DIGESTS holds $n images, want exactly seven"
}

main() {
  [ $# -eq 3 ] || fail "usage: release-promote.sh <owner/repo> <version> <commit>"
  local repo="$1" version="$2" commit="$3" tag="v$2" stable=0 listing line n=0 id draft prerelease msg img
  [ "${RELEASE_TOKEN_CAN_WRITE:-}" = true ] || fail "RELEASE_TOKEN_CAN_WRITE is not 'true': this step publishes with a token that can write, so it refuses to run without that statement"
  [ -n "${GH_TOKEN:-}" ] || fail "GH_TOKEN is not set"
  [ -n "${IMAGE_DIGESTS:-}" ] || fail "IMAGE_DIGESTS is not set (the output of scripts/release-digests.sh)"
  [[ "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || fail "'$repo' is not <owner>/<repo>"
  case "$version" in
    v*) fail "give the version without the leading v: '$version'" ;;
  esac
  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the commit must be a full 40-character lowercase sha, got '$commit'"
  parse_digests "$IMAGE_DIGESTS"
  [[ "$version" == *-* ]] || stable=1

  # shellcheck disable=SC2086 # BUILDVERSION is a command with arguments
  if ! msg="$($BUILDVERSION --newer-than-tags "$version" 2>&1)"; then
    fail "$version is not higher than every other v* tag, so it must not be promoted: $msg"
  fi
  echo "release-promote: ok: $version is higher than every other v* tag"

  # The version matches the pattern above, so it holds no quote or backslash and is safe inside the filter.
  listing="$(gh api --paginate "repos/$repo/releases" --jq ".[] | select(.tag_name == \"$tag\") | \"\\(.id) \\(.draft) \\(.prerelease)\"" 2>&1)" ||
    fail "cannot list the GitHub releases of $repo (gh api failed): $listing"
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    n=$((n + 1))
    read -r id draft prerelease <<<"$line"
  done <<<"$listing"
  [ "$n" -eq 1 ] || fail "found $n GitHub releases for $tag in $repo, want exactly one"
  [[ "$id" =~ ^[0-9]+$ ]] || fail "unexpected release id '$id'"
  case "$draft" in true | false) ;; *) fail "release $tag: draft is '$draft', want true or false" ;; esac
  if [ "$stable" = 1 ]; then
    [ "$prerelease" = false ] || fail "release $tag is a stable version but its prerelease flag is '$prerelease', want false"
  else
    [ "$prerelease" = true ] || fail "release $tag has a pre-release suffix but its prerelease flag is '$prerelease', want true"
  fi

  # The two Helm charts (issue 659), BEFORE the draft is published: a draft pushes, signs and verifies them; an already
  # published release (a re-run) only verifies them. A failure leaves the draft unpublished and moves no tag.
  # shellcheck disable=SC2086 # RELEASE_CHARTS is a command with arguments
  if [ "$draft" = true ]; then
    $RELEASE_CHARTS publish "$repo" "$version" || fail "the chart step failed (release-charts.sh publish); the draft $tag stays unpublished"
  else
    $RELEASE_CHARTS verify "$repo" "$version" || fail "the chart verification failed (release-charts.sh verify) for the published release $tag"
  fi

  if [ "$draft" = true ]; then
    if [ "$stable" = 1 ]; then
      gh release edit "$tag" --repo "$repo" --draft=false --latest || fail "cannot publish the draft release $tag"
    else
      gh release edit "$tag" --repo "$repo" --draft=false --latest=false || fail "cannot publish the draft release $tag"
    fi
    echo "release-promote: published the draft release $tag"
  else
    echo "release-promote: release $tag is already published, not edited"
  fi

  if [ "$stable" != 1 ]; then
    echo "release-promote: pre-release $version: no image tag moves"
    return 0
  fi
  local xy="${version%.*}" t
  for img in $IMAGES; do
    for t in "$xy" latest; do
      docker buildx imagetools create -t "$IMAGE_REGISTRY/$img:$t" "${DIGEST_REF[$img]}" || fail "cannot tag $IMAGE_REGISTRY/$img:$t"
      echo "release-promote: $IMAGE_REGISTRY/$img:$t -> ${DIGEST_REF[$img]##*@}"
    done
  done
}

main "$@"
