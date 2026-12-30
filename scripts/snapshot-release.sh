#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Publishes the archives of a snapshot of main as GitHub pre-releases (ADR 0037 decision 20, plan R5.16, issue #311).
#
#   EVENT=push       replaces the rolling pre-release `snapshot` when the rule below allows it: an existing one is
#                    deleted with its tag (`gh release delete --cleanup-tag`; without the flag when the tag is missing),
#                    then it is created again on the commit SHA.
#   EVENT=schedule   the same, and creates the dated pre-release `<VERSION with + written as ->` (for example
#                    0.1.1-dev.12-abc1234) once, also when the rolling one is skipped; when it exists, it is left alone.
#
# The rule (issue #1137): the rolling pre-release moves forward only. SHA does not have to be the head of main.
#   - SHA is not on main: nothing is published, not even the dated pre-release.
#   - The release and the tag `snapshot` both exist: it is replaced when SHA is the published commit or newer. When SHA
#     is older, it is left alone. When the two commits have diverged, it is left alone and a ::warning:: is printed.
#   - One of the two or both are missing: there is no published commit to compare with, so it is created only when SHA
#     is the head of main. A leftover release or tag is removed first.
# Every read comes before the first delete. A read that fails stops the script with nothing deleted or created; only
# gh's "release not found" and the HTTP 404 of the tag `snapshot` mean "absent".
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
# through GH_TOKEN; the script never prints it. When GITHUB_OUTPUT is set, it gets published=true when the rolling
# pre-release was created or replaced, and published=false otherwise, also when only the dated one was created.
# Tested by scripts/snapshot-release_test.sh (make release-scripts-test).
#
# Known window: between the delete and the create the rolling release does not exist (a download gives 404 for a
# moment), and every create notifies the watchers of the repository. The rule of #1137 is BUILT, NEVER RUN against GitHub: the
# answers of the compare and commits endpoints are only faked in the test.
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

# compare BASE HEAD: prints how HEAD relates to BASE: identical, ahead, behind or diverged. Any error fails, also the 404
# for a commit GitHub does not know. Call it as x="$(compare ...)" || exit 1.
compare() {
  local status
  status="$(gh api "repos/$REPO/compare/$1...$2" --jq .status)" || die "comparing $1 with $2 failed"
  case "$status" in
    identical | ahead | behind | diverged) echo "$status" ;;
    *) die "comparing $1 with $2 gave the unknown status '$status'" ;;
  esac
}

# published_commit: prints the commit of the tag `snapshot`; the commits endpoint also resolves an annotated tag.
published_commit() {
  local commit
  commit="$(gh api "repos/$REPO/commits/tags/$ROLLING" --jq .sha)" || die "reading the commit of the tag $ROLLING failed"
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]] || die "the tag $ROLLING gave '$commit', not a commit"
  echo "$commit"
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
  local rolling_notes="Rolling snapshot of main, version $VERSION, commit $SHA. A pre-release, not a release: it is replaced by newer commits of main. Check an archive against checksums.txt (sha256)."
  local dated_notes="Nightly snapshot of main, version $VERSION, commit $SHA. A pre-release, not a release. Check an archive against checksums.txt (sha256)."

  # All reads come first: a failing one must leave everything as it is.
  local on_main
  on_main="$(compare "$SHA" main)" || exit 1
  if [[ "$on_main" != identical && "$on_main" != ahead ]]; then
    echo "snapshot-release: SHA $SHA is not on main (main is $on_main); nothing is published."
    published false
    return 0
  fi

  local has_release=false has_tag=false has_dated=false
  if release_exists "$ROLLING"; then has_release=true; fi
  if tag_exists "$ROLLING"; then has_tag=true; fi
  if [ "$EVENT" = schedule ] && release_exists "$dated"; then has_dated=true; fi

  local replace=false current relation
  if [[ "$has_release" == true && "$has_tag" == true ]]; then
    current="$(published_commit)" || exit 1
    relation="$(compare "$current" "$SHA")" || exit 1
    case "$relation" in
      identical | ahead) replace=true ;;
      behind) echo "snapshot-release: SHA $SHA is older than the published $current; $ROLLING is left alone." ;;
      diverged) echo "::warning::snapshot-release: SHA $SHA and the published $current have diverged; $ROLLING is left alone." ;;
    esac
  elif [ "$on_main" = identical ]; then
    replace=true
  else
    echo "snapshot-release: no complete pre-release $ROLLING to compare with, and SHA $SHA is not the head of main; $ROLLING is not published."
  fi

  if [ "$replace" = true ]; then
    if [ "$has_release" = true ]; then
      # --cleanup-tag fails on a missing tag, after the release is already gone, so it is passed only when the tag exists.
      if [ "$has_tag" = true ]; then
        gh release delete "$ROLLING" --repo "$REPO" --yes --cleanup-tag
        echo "deleted the pre-release $ROLLING and its tag"
      else
        gh release delete "$ROLLING" --repo "$REPO" --yes
        echo "deleted the pre-release $ROLLING (it had no tag)"
      fi
    elif [ "$has_tag" = true ]; then
      # An earlier delete can have removed the release but not its tag; gh would then create the release on the old commit.
      gh api -X DELETE "repos/$REPO/git/refs/tags/$ROLLING" >/dev/null
      echo "deleted the orphan tag $ROLLING"
    fi
    create "$ROLLING" "snapshot $VERSION ($short)" "$rolling_notes"
  fi

  if [ "$EVENT" = schedule ]; then
    if [ "$has_dated" = true ]; then
      echo "the dated pre-release $dated exists; left alone"
    else
      create "$dated" "snapshot $VERSION" "$dated_notes"
    fi
  fi
  published "$replace"
}

declare -a ASSETS=()
main "$@"
