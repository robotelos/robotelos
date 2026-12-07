#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Deletes the DRAFT GitHub release(s) for v<version> so that a failed release run can be repeated. It deletes only
# entries whose tag_name is v<version> AND draft is true, by id. It never deletes a published release and never
# touches a git tag. Fails closed: a failed listing (never read as "not found") or a failed delete fails the run.
# No matching draft is not an error.
#
# Usage: release-delete-draft.sh <owner/repo> <version>
# Refuses to run unless RELEASE_TOKEN_CAN_WRITE=true (the caller states that GH_TOKEN can write contents).
# Every listed id is re-fetched and must still have the same id, tag v<version> and draft true before its DELETE.
# A missing draft field prints as "null" and fails the comparison.
# The listing is filtered inside gh (--jq), page by page, so several pages need no joining. Tested by
# scripts/release-delete-draft_test.sh (make release-scripts-test).
set -uo pipefail

# The same pattern as scripts/release-preflight.sh: the version is checked before any command uses it.
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

fail() {
  echo "release-delete-draft: FAIL: $*" >&2
  exit 1
}

main() {
  [ $# -eq 2 ] || fail "usage: release-delete-draft.sh <owner/repo> <version>"
  local repo="$1" version="$2" ids id line n=0 fresh
  [ "${RELEASE_TOKEN_CAN_WRITE:-}" = true ] || fail "RELEASE_TOKEN_CAN_WRITE is not 'true': this step deletes with a token that can write, so it refuses to run without that statement"
  [[ "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || fail "'$repo' is not <owner>/<repo>"
  case "$version" in
    v*) fail "give the version without the leading v: '$version'" ;;
  esac
  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  # The version matches the pattern above, so it holds no quote or backslash and is safe inside the filter.
  ids="$(gh api --paginate "repos/$repo/releases" --jq ".[] | select(.tag_name == \"v$version\" and .draft == true) | .id" 2>&1)" ||
    fail "cannot list the GitHub releases of $repo (gh api failed): $ids"
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    id="$line"
    [[ "$id" =~ ^[0-9]+$ ]] || fail "unexpected release id '$id'"
    # Re-fetch by id right before the delete: id, tag and draft must still match. This narrows the gap to a release
    # that was published meanwhile; it is not atomic (the release can still change between this read and the DELETE).
    fresh="$(gh api "repos/$repo/releases/$id" --jq '"\(.id) \(.tag_name) \(.draft)"' 2>&1)" ||
      fail "cannot re-fetch the release $id of $repo before deleting it (gh api failed): $fresh"
    fresh="${fresh//[$'\r\n']/}"
    [ "$fresh" = "$id v$version true" ] || fail "release $id is not a draft of v$version any more (re-fetch says '$fresh'); nothing deleted for it"
    gh api -X DELETE "repos/$repo/releases/$id" >/dev/null || fail "cannot delete the draft release $id of v$version"
    echo "release-delete-draft: deleted draft release $id of v$version"
    n=$((n + 1))
  done <<<"$ids"
  [ "$n" -gt 0 ] || echo "release-delete-draft: no draft release for v$version"
}

main "$@"
