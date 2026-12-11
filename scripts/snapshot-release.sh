#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Publishes the archives of a snapshot of main as GitHub pre-releases (ADR 0037 decision 20, plan R5.16, issue #311).
#
#   EVENT=push       replaces the rolling pre-release `snapshot`: an existing one is deleted with its tag
#                    (`gh release delete --cleanup-tag`), then it is created again on the commit SHA.
#   EVENT=schedule   the same, and creates the dated pre-release `<VERSION with + written as ->` (for example
#                    0.1.1-dev.12-abc1234) once; when it already exists, it is left alone.
# Push and schedule publish only when SHA is the current head of main (gh api repos/$REPO/commits/main); a re-run of an
# older run prints a notice and exits 0 without touching anything.
#
#   EVENT=workflow_dispatch or pull_request
#                    publishes nothing and exits 0. Any other EVENT fails.
#
# A VERSION without + (a tagged head) or a TREE_STATE other than clean is not a snapshot: nothing is published, exit 0.
# Both releases are marked pre-release and never latest (--prerelease --latest=false); their notes name VERSION and SHA.
# The assets are exactly ASSET_DIR/*.tar.gz, ASSET_DIR/*.zip, checksums.txt and checksums.txt.sigstore.json; the last
# two are required. The script never creates, moves or deletes a tag that starts with v, latest or main: a computed tag
# of that shape fails before any gh call. The only tag it deletes is `snapshot`.
#
# Inputs (environment): REPO (owner/name), VERSION, SHA (40 hex), TREE_STATE, EVENT, ASSET_DIR. gh authenticates
# through GH_TOKEN; the script never prints it. When GITHUB_OUTPUT is set, it gets published=true or published=false.
# Tested by scripts/snapshot-release_test.sh (make release-scripts-test).
#
# Known window: between the delete and the create the rolling release does not exist (a download gives 404 for a
# moment), and every create notifies the watchers of the repository. BUILT, NEVER RUN against GitHub.
set -euo pipefail

ROLLING=snapshot

die() {
  echo "snapshot-release: $*" >&2
  exit 1
}

# guard_tag TAG: refuses any tag the script must never touch.
guard_tag() {
  case "$1" in
    v* | latest* | main*) die "refusing tag '$1': tags starting with v, latest or main are never created, moved or deleted" ;;
  esac
  [[ "$1" == "$ROLLING" || "$1" =~ ^[0-9][0-9A-Za-z.-]*$ ]] || die "refusing tag '$1': not '$ROLLING' and not a dated snapshot tag"
}

# release_exists TAG: 0 when the release exists, 1 when gh says it is not found; any other error fails.
release_exists() {
  local err
  guard_tag "$1"
  if err="$(gh release view "$1" --repo "$REPO" --json tagName 2>&1 >/dev/null)"; then
    return 0
  fi
  [[ "$err" == *"release not found"* ]] && return 1
  die "gh release view $1 failed: $err"
}

# tag_exists TAG: 0 when the tag exists, 1 on HTTP 404; any other error fails.
tag_exists() {
  local err
  guard_tag "$1"
  if err="$(gh api "repos/$REPO/git/ref/tags/$1" 2>&1 >/dev/null)"; then
    return 0
  fi
  [[ "$err" == *"HTTP 404"* ]] && return 1
  die "reading the tag $1 failed: $err"
}

# create TAG TITLE NOTES: a pre-release on SHA with the assets.
create() {
  guard_tag "$1"
  gh release create "$1" --repo "$REPO" --target "$SHA" --prerelease --latest=false --title "$2" --notes "$3" "${ASSETS[@]}"
  echo "created the pre-release $1 at $SHA"
}

# published true|false: the line published=<value> into the file GITHUB_OUTPUT names, when it is set (the job
# verify-release of snapshot.yml runs only on true). Nothing is written when GITHUB_OUTPUT is unset or empty.
published() {
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    echo "published=$1" >>"$GITHUB_OUTPUT"
  fi
}

main() {
  local name
  for name in REPO VERSION SHA TREE_STATE EVENT; do
    [ -n "${!name:-}" ] || die "$name is not set"
  done
  case "$EVENT" in
    push | schedule) ;;
    workflow_dispatch | pull_request)
      echo "snapshot-release: EVENT=$EVENT publishes no archives; nothing to do."
      published false
      return 0
      ;;
    *) die "EVENT must be push, schedule, workflow_dispatch or pull_request, not '$EVENT'" ;;
  esac
  if [[ "$VERSION" != *+* || "$TREE_STATE" != clean ]]; then
    echo "snapshot-release: VERSION=$VERSION TREE_STATE=$TREE_STATE is not a snapshot (a tagged head or a dirty tree); nothing is published."
    published false
    return 0
  fi
  [[ "$REPO" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || die "REPO must be owner/name, not '$REPO'"
  [[ "$SHA" =~ ^[0-9a-f]{40}$ ]] || die "SHA must be a full commit hash of 40 hex digits, not '$SHA'"
  [[ "$VERSION" =~ ^[0-9A-Za-z.+-]+$ ]] || die "VERSION has characters outside [0-9A-Za-z.+-]: '$VERSION'"
  local dated="${VERSION//+/-}"
  # Both tags are checked before any gh call, whatever the event.
  guard_tag "$ROLLING"
  guard_tag "$dated"

  [ -n "${ASSET_DIR:-}" ] || die "ASSET_DIR is not set"
  [ -d "$ASSET_DIR" ] || die "ASSET_DIR '$ASSET_DIR' is not a directory"
  local f
  for f in checksums.txt checksums.txt.sigstore.json; do
    [ -f "$ASSET_DIR/$f" ] || die "missing $ASSET_DIR/$f"
  done
  shopt -s nullglob
  ASSETS=("$ASSET_DIR"/*.tar.gz "$ASSET_DIR"/*.zip)
  shopt -u nullglob
  [ "${#ASSETS[@]}" -gt 0 ] || die "no archive (*.tar.gz, *.zip) in $ASSET_DIR"
  ASSETS+=("$ASSET_DIR/checksums.txt" "$ASSET_DIR/checksums.txt.sigstore.json")

  local short="${SHA:0:7}"
  local rolling_notes="Rolling snapshot of main, version $VERSION, commit $SHA. A pre-release, not a release: it is replaced on every push to main. Check an archive against checksums.txt (sha256)."
  local dated_notes="Nightly snapshot of main, version $VERSION, commit $SHA. A pre-release, not a release. Check an archive against checksums.txt (sha256)."

  # A re-run of an old run must not put an old commit back: publish only when SHA is still the head of main.
  local head
  head="$(gh api "repos/$REPO/commits/main" --jq .sha)" || die "reading the head of main of $REPO failed"
  if [ "$head" != "$SHA" ]; then
    echo "snapshot-release: SHA $SHA is not the head of main ($head), a re-run of an older run; nothing is published."
    published false
    return 0
  fi

  if release_exists "$ROLLING"; then
    gh release delete "$ROLLING" --repo "$REPO" --yes --cleanup-tag
    echo "deleted the pre-release $ROLLING and its tag"
  fi
  # An earlier delete can have removed the release but not its tag; gh would then create the release on the old commit.
  if tag_exists "$ROLLING"; then
    gh api -X DELETE "repos/$REPO/git/refs/tags/$ROLLING" >/dev/null
    echo "deleted the orphan tag $ROLLING"
  fi
  create "$ROLLING" "snapshot $VERSION ($short)" "$rolling_notes"

  if [ "$EVENT" = schedule ]; then
    if release_exists "$dated"; then
      echo "the dated pre-release $dated exists; left alone"
    else
      create "$dated" "snapshot $VERSION" "$dated_notes"
    fi
  fi
  published true
}

declare -a ASSETS=()
main "$@"
