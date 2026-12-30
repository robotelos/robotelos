#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-promote.sh with a throwaway repository (the v* tags), a fake `gh` and a fake `docker` on
# PATH. Both fakes append every call to ONE log, so the order of the calls can be asserted. The fake gh applies the
# real `--jq` filter of the script with the filter runner (see release-filter-runner.sh). Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
# shellcheck source=scripts/release-filter-runner.sh
source "$here/release-filter-runner.sh"
setup_work

require_filter_runner
echo "release-promote_test: filter runner branch: $FILTER_BRANCH"
export FILTER_RUN_STR="${FILTER_RUN[*]}"

script="$here/release-promote.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
export FAKE_DIR="$work/fx"
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "gh $*" >>"$FAKE_LOG"
if [ "$1" = release ] && [ "$2" = edit ]; then
  [ "${FAKE_EDIT_FAIL:-}" != 1 ] || { echo "gh: HTTP 403" >&2; exit 1; }
  exit 0
fi
if [ "$1" = api ] && [ "$2" = --paginate ]; then
  [ "${FAKE_LIST_FAIL:-}" != 1 ] || { echo "gh: HTTP 500" >&2; exit 1; }
  filter=""
  args=("$@")
  for ((i = 0; i < ${#args[@]}; i++)); do
    [ "${args[i]}" = --jq ] && filter="${args[i + 1]}"
  done
  [ -n "$filter" ] || { echo "fake gh: no --jq filter" >&2; exit 98; }
  # shellcheck disable=SC2086
  $FILTER_RUN_STR -r "$filter" <"$FAKE_DIR/page1.json" || exit 1
  exit 0
fi
echo "fake gh: unexpected call: $*" >&2
exit 99
FAKE
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
if [ -n "${FAKE_DOCKER_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_DOCKER_FAIL_ON"* ]]; then
  echo "docker: failed" >&2
  exit 1
fi
exit 0
FAKE
# The fake of scripts/release-charts.sh (tested on its own by release-charts_test.sh).
cat >"$fakebin/charts" <<'FAKE'
#!/usr/bin/env bash
echo "charts $*" >>"$FAKE_LOG"
[ "${FAKE_CHARTS_FAIL:-}" != 1 ] || { echo "release-charts: FAIL: push" >&2; exit 1; }
exit 0
FAKE
chmod +x "$fakebin/gh" "$fakebin/docker" "$fakebin/charts"

repo="$work/repo"
new_repo "$repo"
gitq -C "$repo" tag v0.1.0
commit="$(git -C "$repo" rev-parse HEAD)"

images="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
digests_for() { # N: seven lines; N changes every digest
  local img i=0 d
  for img in $images; do
    i=$((i + 1))
    d="$(printf '%x' $((i + $1)))"
    printf 'ghcr.io/robotelos/%s@sha256:%s\n' "$img" "$(printf "%64s" "" | tr ' ' "$d")"
  done
}
good_digests="$(digests_for 0)"

# release TAG DRAFT PRERELEASE: the only fixture, one page with the release (and one unrelated one).
release() {
  rm -rf "$FAKE_DIR"
  mkdir -p "$FAKE_DIR"
  printf '[{"id":1,"tag_name":"v0.0.1","draft":false,"prerelease":false},{"id":7,"tag_name":"%s","draft":%s,"prerelease":%s}]' "$1" "$2" "$3" >"$FAKE_DIR/page1.json"
}

run() {
  : >"$FAKE_LOG"
  out="$(cd "$repo" && PATH="$fakebin:$PATH" BUILDVERSION="$BUILDVERSION" RELEASE_CHARTS="$fakebin/charts" GH_TOKEN=x RELEASE_TOKEN_CAN_WRITE="${GUARD-true}" IMAGE_DIGESTS="${DIGESTS-$good_digests}" bash "$script" "$@" 2>&1)"
  code=$?
}
count() { grep -c -- "$1" "$FAKE_LOG"; }
writes() { grep -c -E '^(gh release edit|docker buildx imagetools create)' "$FAKE_LOG"; }

# --- A stable draft: published first, then X.Y and latest of all seven images ---
gitq -C "$repo" tag -d v0.1.0 >/dev/null
release v1.2.3 true false
run robotelos/robotelos 1.2.3 "$commit"
check "stable draft: succeeds" 0 "$code" "$out"
grep -qx 'gh release edit v1.2.3 --repo robotelos/robotelos --draft=false --latest' "$FAKE_LOG" && pass "stable draft: published with --draft=false --latest" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^docker buildx imagetools create')" = 14 ] && pass "stable draft: 14 retags (seven images, two tags)" || bad "calls: $(cat "$FAKE_LOG")"
first_docker="$(grep -n '^docker' "$FAKE_LOG" | head -1 | cut -d: -f1)"
edit_line="$(grep -n '^gh release edit' "$FAKE_LOG" | cut -d: -f1)"
[ -n "$edit_line" ] && [ -n "$first_docker" ] && [ "$edit_line" -lt "$first_docker" ] && pass "stable draft: publish comes before every retag" || bad "order: $(cat "$FAKE_LOG")"
for img in $images; do
  ref="$(grep "/$img@" <<<"$good_digests")"
  for t in 1.2 latest; do
    grep -qx "docker buildx imagetools create -t ghcr.io/robotelos/$img:$t $ref" "$FAKE_LOG" && pass "stable draft: $img:$t retagged to its digest" || bad "missing $img:$t: $(cat "$FAKE_LOG")"
  done
done
[ "$(count ':1.2.3 ')" = 0 ] && [ "$(count ':1.2.3$')" = 0 ] && pass "stable draft: the exact version tag is never touched" || bad "touched the exact tag: $(cat "$FAKE_LOG")"
charts_line="$(grep -n '^charts publish robotelos/robotelos 1.2.3$' "$FAKE_LOG" | cut -d: -f1)"
[ -n "$charts_line" ] && [ "$charts_line" -lt "$edit_line" ] && pass "stable draft: the charts are pushed, signed and verified before the draft is published" || bad "order: $(cat "$FAKE_LOG")"

# --- The chart step fails: nothing is published, no tag moves; the re-run publishes ---
FAKE_CHARTS_FAIL=1 run robotelos/robotelos 1.2.3 "$commit"
check "chart step fails: fails" 1 "$code" "$out" "release-charts: FAIL"
[ "$(writes)" = 0 ] && pass "chart step fails: no publish and no retag" || bad "calls: $(cat "$FAKE_LOG")"

# --- A pre-release suffix: published with latest=false, never any retag ---
release v1.3.0-rc.1 true true
run robotelos/robotelos 1.3.0-rc.1 "$commit"
check "rc draft: succeeds" 0 "$code" "$out"
grep -qx 'gh release edit v1.3.0-rc.1 --repo robotelos/robotelos --draft=false --latest=false' "$FAKE_LOG" && pass "rc draft: published with --latest=false" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^docker')" = 0 ] && pass "rc draft: no docker call at all" || bad "calls: $(cat "$FAKE_LOG")"

# --- Already published: no publish, retags only ---
release v1.2.3 false false
run robotelos/robotelos 1.2.3 "$commit"
check "published stable: re-run succeeds" 0 "$code" "$out" "already published"
[ "$(count '^gh release edit')" = 0 ] && pass "published stable: no publish call" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^charts verify robotelos/robotelos 1.2.3$')" = 1 ] && [ "$(count '^charts publish')" = 0 ] && pass "published stable: the chart step only verifies" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^docker buildx imagetools create')" = 14 ] && pass "published stable: retags again" || bad "calls: $(cat "$FAKE_LOG")"
release v1.3.0-rc.1 false true
run robotelos/robotelos 1.3.0-rc.1 "$commit"
check "published rc: re-run succeeds" 0 "$code" "$out"
[ "$(writes)" = 0 ] && pass "published rc: no write call" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^charts verify robotelos/robotelos 1.3.0-rc.1$')" = 1 ] && pass "published rc: the chart step only verifies" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_CHARTS_FAIL=1 run robotelos/robotelos 1.3.0-rc.1 "$commit"
check "published rc: a failing chart verification fails the re-run" 1 "$code" "$out" "release-charts: FAIL"

# --- Not the newest version ---
gitq -C "$repo" tag v2.0.0
release v1.2.3 true false
run robotelos/robotelos 1.2.3 "$commit"
check "not newest: refused" 1 "$code" "$out" "release-promote: FAIL"
[ "$(writes)" = 0 ] && pass "not newest: no gh or docker write" || bad "calls: $(cat "$FAKE_LOG")"
gitq -C "$repo" tag -d v2.0.0 >/dev/null
gitq -C "$repo" tag v1.2.3-rc.1
release v1.2.3 true false
run robotelos/robotelos 1.2.3 "$commit"
check "a lower rc tag of the same version does not block" 0 "$code" "$out"
gitq -C "$repo" tag -d v1.2.3-rc.1 >/dev/null

# --- Prerelease flag mismatch ---
release v1.2.3 true true
run robotelos/robotelos 1.2.3 "$commit"
check "stable version, release marked pre-release: refused" 1 "$code" "$out" "prerelease"
[ "$(writes)" = 0 ] && pass "stable/pre-release mismatch: no write" || bad "calls: $(cat "$FAKE_LOG")"
release v1.3.0-rc.1 true false
run robotelos/robotelos 1.3.0-rc.1 "$commit"
check "rc version, release not marked pre-release: refused" 1 "$code" "$out" "prerelease"
[ "$(writes)" = 0 ] && pass "rc/stable mismatch: no write" || bad "calls: $(cat "$FAKE_LOG")"

# --- No release, listing error, publish error, retag error ---
release v9.9.9 true false
run robotelos/robotelos 1.2.3 "$commit"
check "no release for the version: refused" 1 "$code" "$out" "release-promote: FAIL"
[ "$(writes)" = 0 ] && pass "no release: no write" || bad "calls: $(cat "$FAKE_LOG")"
release v1.2.3 true false
FAKE_LIST_FAIL=1 run robotelos/robotelos 1.2.3 "$commit"
check "list error: fails" 1 "$code" "$out" "release-promote: FAIL"
[ "$(writes)" = 0 ] && pass "list error: no write" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_EDIT_FAIL=1 run robotelos/robotelos 1.2.3 "$commit"
check "publish error: fails" 1 "$code" "$out" "release-promote: FAIL"
[ "$(count '^docker')" = 0 ] && pass "publish error: no retag" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_DOCKER_FAIL_ON="robotelos-data-plane:1.2" run robotelos/robotelos 1.2.3 "$commit"
check "retag error: fails" 1 "$code" "$out" "release-promote: FAIL"
[ "$(count '^docker buildx imagetools create')" = 3 ] && pass "retag error: stops at the failing step" || bad "calls: $(cat "$FAKE_LOG")"

# --- Inputs ---
release v1.2.3 true false
for g in "" false yes True 1; do
  GUARD="$g" run robotelos/robotelos 1.2.3 "$commit"
  check "RELEASE_TOKEN_CAN_WRITE='$g' refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"
  [ ! -s "$FAKE_LOG" ] && pass "guard '$g': no call" || bad "call with guard '$g'"
done
out="$(cd "$repo" && env -u GH_TOKEN PATH="$fakebin:$PATH" BUILDVERSION="$BUILDVERSION" RELEASE_TOKEN_CAN_WRITE=true IMAGE_DIGESTS="$good_digests" bash "$script" robotelos/robotelos 1.2.3 "$commit" 2>&1)"
check "missing GH_TOKEN refused" 1 $? "$out" "GH_TOKEN"
out="$(cd "$repo" && env -u IMAGE_DIGESTS PATH="$fakebin:$PATH" BUILDVERSION="$BUILDVERSION" GH_TOKEN=x RELEASE_TOKEN_CAN_WRITE=true bash "$script" robotelos/robotelos 1.2.3 "$commit" 2>&1)"
check "missing IMAGE_DIGESTS refused" 1 $? "$out" "IMAGE_DIGESTS"

h64="$(printf '%64s' '' | tr ' ' a)"
bad_digest_cases=(
  "$(head -5 <<<"$good_digests")"
  "$good_digests"$'\n'"ghcr.io/robotelos/robotelos-migrate@sha256:$h64"
  "$(sed '1s/@sha256:.*/@sha256:abc/' <<<"$good_digests")"
  "$(sed '1s/@sha256:\(.\)/@sha256:G/' <<<"$good_digests")"
  "$(sed '1s/@sha256:\(.\)/@sha256:A/' <<<"$good_digests")"
  "$(sed '1s/robotelos-control-plane/robotelos-unknown/' <<<"$good_digests")"
  "$(sed '1s#ghcr.io/robotelos#example.com/robotelos#' <<<"$good_digests")"
  "$(sed '1s/robotelos-control-plane/robotelos-data-plane/' <<<"$good_digests")"
  "$(sed '1s/@sha256:/:sha256:/' <<<"$good_digests")"
  ""
)
n=0
for d in "${bad_digest_cases[@]}"; do
  n=$((n + 1))
  DIGESTS="$d" run robotelos/robotelos 1.2.3 "$commit"
  check "bad IMAGE_DIGESTS case $n refused" 1 "$code" "$out" "IMAGE_DIGESTS"
  [ ! -s "$FAKE_LOG" ] && pass "bad digests $n: no call" || bad "call with bad digests $n"
done
for bv in latest v1.2.3 1.2 "1.2.3 " "1.2.3+meta" 01.2.3 ""; do
  run robotelos/robotelos "$bv" "$commit"
  check "bad version '$bv' refused" 1 "$code" "$out" "release-promote: FAIL"
  [ ! -s "$FAKE_LOG" ] && pass "bad version '$bv': no call" || bad "call for version '$bv'"
done
for bc in abc "${commit:0:39}" "${commit^^}" "${commit}0" ""; do
  run robotelos/robotelos 1.2.3 "$bc"
  check "bad commit '$bc' refused" 1 "$code" "$out" "release-promote: FAIL"
  [ ! -s "$FAKE_LOG" ] && pass "bad commit: no call" || bad "call for commit '$bc'"
done
run robotelos 1.2.3 "$commit"
check "bad repo refused" 1 "$code" "$out" "release-promote: FAIL"
run
check "no arguments refused" 1 "$code" "$out" "usage"
exit "$fail"
