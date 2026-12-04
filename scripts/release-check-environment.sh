#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Checks that the GitHub environment "release" exists and has at least one required reviewer (MAINTAINERS.md R5.1).
# Fails closed: any gh error (403, 404, network), a missing, null or empty protection_rules list, a missing
# required_reviewers rule, zero reviewers or an answer that is not a number fails the run.
#
# Usage: release-check-environment.sh <owner/repo>
# The count is computed inside gh (--jq): the sum of the reviewers of every protection rule of type
# "required_reviewers". Tested by scripts/release-check-environment_test.sh (make release-scripts-test).
set -uo pipefail

fail() {
  echo "release-check-environment: FAIL: $* (see MAINTAINERS.md R5.1)" >&2
  exit 1
}

main() {
  [ $# -eq 1 ] || fail "usage: release-check-environment.sh <owner/repo>"
  local repo="$1" count
  [[ "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || fail "'$repo' is not <owner>/<repo>"
  count="$(gh api "repos/$repo/environments/release" --jq '[(.protection_rules // [])[] | select(.type == "required_reviewers") | (.reviewers // []) | length] | add // 0' 2>&1)" ||
    fail "cannot read the environment 'release' of $repo (gh api failed): $count. A 403 may mean that the token cannot read environments (UNVERIFIED assumption until a real run); the run is refused either way"
  count="${count//[$'\r\n']/}"
  [[ "$count" =~ ^[0-9]+$ ]] || fail "unexpected answer for the reviewers of the environment 'release': '$count'"
  [ "$count" -ge 1 ] || fail "the environment 'release' of $repo has no required reviewers"
  echo "release-check-environment: ok: the environment 'release' of $repo has $count required reviewer(s)"
}

main "$@"
