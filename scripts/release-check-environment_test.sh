#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-check-environment.sh with a fake `gh` on PATH. The fake takes the script's real `--jq`
# filter from its arguments and applies it to a JSON fixture with the filter runner (gojq, jq or go run gojq, see
# release-filter-runner.sh), as gh would. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
# shellcheck source=scripts/release-filter-runner.sh
source "$here/release-filter-runner.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# --- Runner selection (order gojq, jq, go run; none: UNVERIFIED, non-zero only with CI=true) ---
mkdir -p "$work/p-gojq" "$work/p-jq" "$work/p-go" "$work/p-none" "$work/p-broken"
for t in gojq jq; do
  printf '#!/bin/sh\nexit 0\n' >"$work/p-$t/$t"
  chmod +x "$work/p-$t/$t"
done
printf '#!/bin/sh\nexit 0\n' >"$work/p-go/go"
chmod +x "$work/p-go/go"
printf '#!/bin/sh\nexit 3\n' >"$work/p-broken/gojq"
chmod +x "$work/p-broken/gojq"
branch_with_path() { (PATH="$1" select_filter_runner && echo "$FILTER_BRANCH"); }
[ "$(branch_with_path "$work/p-gojq:$work/p-jq:$work/p-go")" = "gojq" ] && pass "runner: gojq first" || bad "runner: gojq first"
[ "$(branch_with_path "$work/p-jq:$work/p-go")" = "jq" ] && pass "runner: jq second" || bad "runner: jq second"
[ "$(branch_with_path "$work/p-go")" = "go run gojq" ] && pass "runner: go run third" || bad "runner: go run third"
[ "$(branch_with_path "$work/p-broken:$work/p-go")" = "go run gojq" ] && pass "runner: a gojq that does not run is skipped" || bad "runner: broken gojq skipped"
[ -z "$(branch_with_path "$work/p-none")" ] && pass "runner: none found" || bad "runner: none found"
none_out="$(PATH="$work/p-none" CI=true "$BASH" -c 'source "$1"; require_filter_runner' _ "$here/release-filter-runner.sh" 2>&1)"
none_code=$?
check "runner: none with CI=true fails" 1 "$none_code" "$none_out" "UNVERIFIED"
none_out="$(PATH="$work/p-none" CI= "$BASH" -c 'source "$1"; require_filter_runner' _ "$here/release-filter-runner.sh" 2>&1)"
none_code=$?
check "runner: none locally prints UNVERIFIED, exit 0" 0 "$none_code" "$none_out" "UNVERIFIED"

require_filter_runner
echo "release-check-environment_test: filter runner branch: $FILTER_BRANCH"
export FILTER_RUN_STR="${FILTER_RUN[*]}"

script="$here/release-check-environment.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
# FAKE_GH_MODE: fixture (applies the real --jq filter to the file FAKE_GH_FIXTURE), garbage, empty, error403, error404.
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_GH_LOG"
filter=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
  [ "${args[i]}" = --jq ] && filter="${args[i + 1]}"
done
case "$FAKE_GH_MODE" in
  fixture)
    [ -n "$filter" ] || { echo "fake gh: no --jq filter" >&2; exit 98; }
    # shellcheck disable=SC2086
    $FILTER_RUN_STR -r "$filter" <"$FAKE_GH_FIXTURE" ;;
  empty) exit 0 ;;
  garbage) echo "two" ;;
  error403) echo "gh: HTTP 403: Resource not accessible by integration" >&2; exit 1 ;;
  error404) echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
  *) echo "fake gh: unknown mode" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/gh"
export FAKE_GH_LOG="$work/gh.log"

fixture() { printf '%s' "$2" >"$work/$1.json"; }
fixture two '{"name":"release","protection_rules":[{"id":1,"type":"wait_timer","wait_timer":5},{"id":2,"type":"required_reviewers","reviewers":[{"type":"User","reviewer":{"id":1}},{"type":"Team","reviewer":{"id":2}}]}]}'
fixture one '{"name":"release","protection_rules":[{"type":"required_reviewers","reviewers":[{"type":"User","reviewer":{"id":1}}]}]}'
fixture two_rules '{"protection_rules":[{"type":"required_reviewers","reviewers":[{"type":"User"}]},{"type":"required_reviewers","reviewers":[{"type":"Team"}]}]}'
fixture zero '{"name":"release","protection_rules":[{"type":"required_reviewers","reviewers":[]}]}'
fixture no_reviewers_key '{"name":"release","protection_rules":[{"type":"required_reviewers"}]}'
fixture null_rules '{"name":"release","protection_rules":null}'
fixture empty_rules '{"name":"release","protection_rules":[]}'
fixture missing_rules '{"name":"release"}'
fixture only_wait '{"name":"release","protection_rules":[{"type":"wait_timer","wait_timer":5}]}'
fixture branch_policy_only '{"name":"release","protection_rules":[{"type":"branch_policy"}]}'

run() {
  : >"$FAKE_GH_LOG"
  out="$(PATH="$fakebin:$PATH" bash "$script" "$@" 2>&1)"
  code=$?
}
run_fixture() {
  local name="$1"
  shift
  FAKE_GH_MODE=fixture FAKE_GH_FIXTURE="$work/$name.json" run "$@"
}

run_fixture two robotelos/robotelos
check "env: two reviewers pass" 0 "$code" "$out" "2 required reviewer"
grep -q '^api repos/robotelos/robotelos/environments/release' "$FAKE_GH_LOG" && pass "env: gh call" || bad "gh calls: $(cat "$FAKE_GH_LOG")"
run_fixture one robotelos/robotelos
check "env: one reviewer passes" 0 "$code" "$out" "1 required reviewer"
run_fixture two_rules robotelos/robotelos
check "env: reviewers of two rules are summed" 0 "$code" "$out" "2 required reviewer"
for name in zero no_reviewers_key null_rules empty_rules missing_rules only_wait branch_policy_only; do
  run_fixture "$name" robotelos/robotelos
  check "env: fixture $name fails" 1 "$code" "$out" "MAINTAINERS.md R5.1"
done
for mode in empty garbage error403 error404; do
  FAKE_GH_MODE=$mode run robotelos/robotelos
  check "env: $mode fails" 1 "$code" "$out" "MAINTAINERS.md R5.1"
done
FAKE_GH_MODE=error403 run robotelos/robotelos
check "env: 403 message names the token limit" 1 "$code" "$out" "403"
[[ "$out" == *"UNVERIFIED"* ]] && pass "env: 403 message says UNVERIFIED" || bad "403 message lacks UNVERIFIED: $out"
[[ "$out" == *"environments"* ]] && pass "env: 403 message names environments" || bad "403 message lacks environments: $out"
run_fixture two
check "env: no argument fails" 1 "$code" "$out" "MAINTAINERS.md R5.1"
run_fixture two robotelos/robotelos extra
check "env: extra argument fails" 1 "$code" "$out" "MAINTAINERS.md R5.1"
for bad_repo in robotelos "robotelos/robotelos/x" "a b/c" "../x" ""; do
  run_fixture two "$bad_repo"
  check "env: repo '$bad_repo' is refused" 1 "$code" "$out" "MAINTAINERS.md R5.1"
  [ ! -s "$FAKE_GH_LOG" ] && pass "env: '$bad_repo' reaches no gh call" || bad "gh was called for '$bad_repo'"
done
exit "$fail"
