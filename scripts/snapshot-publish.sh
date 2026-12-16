#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Publishes the seven snapshot images of a `make release-snapshot` build (ADR 0037 decision 14, plan R5.3). A snapshot is
# not a release: only the multi-architecture tags main, sha-<short> and the snapshot version (+ written as -) are made;
# never latest, X.Y or a release version.
#
# Environment (the variables of `scripts/release-env.sh snapshot`):
#   VERSION, COMMIT, TREE_STATE  required. Acts only when VERSION contains + AND TREE_STATE is clean. A tagged head
#                                (0.1.0, 0.1.0-rc.1) or a dirty tree (0.1.0+dirty) prints "not a snapshot: nothing to
#                                publish" and exits 0.
#   PUSH                         true or false (default false). false prints what would be done and pushes nothing.
#   GITHUB_REF                   a push needs refs/heads/main; the tag main is made only there.
# Steps per image: docker push of the two local per-architecture tags <snapshot tag>-amd64 and -arm64 (an
# implementation detail of the snapshot, the local goreleaser tags), then one `docker buildx imagetools create` with the
# three tags, then the digests. Stdout holds only the seven <image>@<digest> lines of scripts/release-digests.sh (made by
# it); messages go to stderr. UNVERIFIED until the first run of snapshot.yml: the push of goreleaser's local tags, the
# GHCR login. Tested by scripts/snapshot-publish_test.sh (make release-scripts-test) with a fake docker.
set -uo pipefail

IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

fail() {
  echo "snapshot-publish: FAIL: $*" >&2
  exit 1
}
say() { echo "snapshot-publish: $*" >&2; }

main() {
  local push="${PUSH:-false}"
  case "$push" in
    true | false) ;;
    *) fail "PUSH must be true or false, got '$push'" ;;
  esac
  [ -n "${VERSION:-}" ] || fail "VERSION is not set (eval \"\$(bash scripts/release-env.sh snapshot)\")"
  [ -n "${COMMIT:-}" ] || fail "COMMIT is not set"
  if [[ "$VERSION" != *+* ]] || [ "${TREE_STATE:-}" != clean ]; then
    say "not a snapshot: nothing to publish (VERSION=$VERSION TREE_STATE=${TREE_STATE:-})"
    return 0
  fi
  local ref="${GITHUB_REF:-}"
  if [ "$push" = true ] && [ "$ref" != refs/heads/main ]; then
    fail "a push needs GITHUB_REF=refs/heads/main, got '$ref': no publishing from a branch"
  fi
  local tag="${VERSION//+/-}" short="${COMMIT:0:7}"
  local -a tags=()
  if [ "$ref" = refs/heads/main ]; then
    tags+=(main)
  fi
  tags+=("sha-$short" "$tag")

  local img base t
  local -a targs
  for img in $IMAGES; do
    base="$IMAGE_REGISTRY/$img"
    targs=()
    for t in "${tags[@]}"; do
      targs+=(-t "$base:$t")
    done
    if [ "$push" != true ]; then
      say "would: docker push $base:$tag-amd64 and $base:$tag-arm64"
      say "would: docker buildx imagetools create ${targs[*]} $base:$tag-amd64 $base:$tag-arm64"
      continue
    fi
    for t in amd64 arm64; do
      docker push "$base:$tag-$t" >&2 || fail "docker push $base:$tag-$t"
    done
    docker buildx imagetools create "${targs[@]}" "$base:$tag-amd64" "$base:$tag-arm64" >&2 || fail "docker buildx imagetools create for $img"
  done
  if [ "$push" = true ]; then
    bash "$here/release-digests.sh" "$tag" || fail "cannot read the digests of the pushed images"
  fi
}

main "$@"
