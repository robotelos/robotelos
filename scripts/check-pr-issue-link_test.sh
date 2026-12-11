#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/check-pr-issue-link.sh, mainly the Dependabot exemption. Run: make pr-issue-link-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
script="$here/check-pr-issue-link.sh"

# run NAME WANT_CODE WANT_SUBSTRING VAR=value...
run() {
  local name="$1" want="$2" sub="$3"
  shift 3
  local out code
  out="$(env -i PATH="$PATH" PR_CREATED_AT="2026-12-09T00:00:00Z" "$@" bash "$script" 2>&1)"
  code=$?
  check "$name" "$want" "$code" "$out" "$sub"
}

good_body=$'Closes robotelos/robotelos#7\n'
run "a conforming pull request passes" 0 "ok" \
  PR_TITLE="fix(ui): repair the table (#7)" PR_BODY="$good_body" PR_HEAD_REF="fix/7-table"
run "a pull request without an issue fails" 1 "title must end with the issue number" \
  PR_TITLE="fix(ui): repair the table" PR_BODY="" PR_HEAD_REF="fix/7-table"
run "Dependabot on a dependabot branch is skipped" 0 "Dependabot" \
  PR_TITLE="build(deps): bump x" PR_BODY="" PR_HEAD_REF="dependabot/go_modules/x" PR_AUTHOR="dependabot[bot]"
run "a dependabot branch of another author is checked" 1 "unknown type" \
  PR_TITLE="build(deps): bump x" PR_BODY="" PR_HEAD_REF="dependabot/go_modules/x" PR_AUTHOR="someone"
run "Dependabot on another branch is checked" 1 "unknown type" \
  PR_TITLE="build(deps): bump x" PR_BODY="" PR_HEAD_REF="feature/x" PR_AUTHOR="dependabot[bot]"
run "a pull request created before the cutoff is skipped" 0 "before the rule started" \
  PR_CREATED_AT="2026-12-01T00:00:00Z" PR_TITLE="whatever" PR_BODY="" PR_HEAD_REF="x"

exit "$fail"
