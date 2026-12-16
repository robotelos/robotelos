#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-publish.sh with a fake `docker` on PATH (the fake logs every call). Nothing is pushed.
# Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/snapshot-publish.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
if [ -n "${FAKE_DOCKER_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_DOCKER_FAIL_ON"* ]]; then
  echo "docker: failed" >&2
  exit 1
fi
if [ "$1" = buildx ] && [ "$2" = imagetools ] && [ "$3" = inspect ]; then
  img="${4##*/}"
  img="${img%%:*}"
  dig="sha256:$(printf '%s' "$img" | od -An -tx1 | tr -d ' \n' | head -c 64 | sed -e :a -e 's/^.\{1,63\}$/&0/;ta')"
  printf '{\n  "mediaType": "application/vnd.oci.image.index.v1+json",\n  "digest": "%s",\n  "size": 1514\n}\n' "$dig"
fi
exit 0
FAKE
chmod +x "$fakebin/docker"

commit="31af28a0123456789012345678901234567890ab"
images="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
snap="0.0.0-dev.17+31af28a"
tag="0.0.0-dev.17-31af28a"

# run_pub: the environment comes from the variables V, TS, PUSH_MODE, REF.
run_pub() {
  : >"$FAKE_LOG"
  out="$(env -i PATH="$fakebin:$PATH" HOME="$HOME" FAKE_LOG="$FAKE_LOG" FAKE_DOCKER_FAIL_ON="${FAKE_DOCKER_FAIL_ON:-}" VERSION="$V" COMMIT="$commit" TREE_STATE="${TS-clean}" PUSH="${PUSH_MODE-}" GITHUB_REF="${REF-}" bash "$script" 2>"$work/err")"
  code=$?
  err="$(cat "$work/err")"
  all="$out"$'\n'"$err"
}
count() { grep -c -- "$1" "$FAKE_LOG"; }

# --- A snapshot on main with PUSH=true ---
V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_pub
check "snapshot push: succeeds" 0 "$code" "$all"
[ "$(count '^docker push ')" = 14 ] && pass "push: 14 per-architecture pushes" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^docker buildx imagetools create')" = 7 ] && pass "push: 7 multi-architecture creates" || bad "calls: $(cat "$FAKE_LOG")"
for img in $images; do
  grep -qx "docker push ghcr.io/robotelos/$img:$tag-amd64" "$FAKE_LOG" && grep -qx "docker push ghcr.io/robotelos/$img:$tag-arm64" "$FAKE_LOG" && pass "push: $img both per-architecture tags" || bad "missing push of $img: $(cat "$FAKE_LOG")"
  grep -qx "docker buildx imagetools create -t ghcr.io/robotelos/$img:main -t ghcr.io/robotelos/$img:sha-31af28a -t ghcr.io/robotelos/$img:$tag ghcr.io/robotelos/$img:$tag-amd64 ghcr.io/robotelos/$img:$tag-arm64" "$FAKE_LOG" && pass "push: $img tags main, sha-<short>, snapshot" || bad "create of $img: $(cat "$FAKE_LOG")"
  grep -qx "ghcr.io/robotelos/$img@sha256:[0-9a-f]\{64\}" <<<"$out" && pass "push: $img digest line on stdout" || bad "no digest line for $img: $out"
done
[ "$(grep -c '@sha256:' <<<"$out")" = 7 ] && pass "push: stdout holds seven digest lines only" || bad "stdout: $out"
first_create="$(grep -n "imagetools create" "$FAKE_LOG" | head -1 | cut -d: -f1)"
[ -n "$first_create" ] && pass "push: creates present" || bad "no create"
grep -E 'latest|:0\.0$|:0\.0 |:0\.1' "$FAKE_LOG" >/dev/null && bad "a forbidden tag was used: $(cat "$FAKE_LOG")" || pass "push: never latest, X.Y or a release tag"
grep -E '^docker push' "$FAKE_LOG" | grep -vE ":$tag-(amd64|arm64)\$" >/dev/null && bad "an unexpected push: $(cat "$FAKE_LOG")" || pass "push: only the two per-architecture tags are pushed"

# --- Dry run (PUSH unset or false) ---
for p in "" false; do
  V="$snap" TS=clean PUSH_MODE="$p" REF=refs/heads/main run_pub
  check "PUSH='$p': succeeds" 0 "$code" "$all" "would"
  [ "$(count '^docker push\|imagetools create')" = 0 ] && pass "PUSH='$p': no push, no create" || bad "calls: $(cat "$FAKE_LOG")"
done
V="$snap" TS=clean PUSH_MODE=yes REF=refs/heads/main run_pub
check "PUSH=yes refused" 1 "$code" "$all" "PUSH must be"
[ "$(count '^docker')" = 0 ] && pass "PUSH=yes: no call" || bad "calls: $(cat "$FAKE_LOG")"

# --- The tag main only on main; a push only from main ---
V="$snap" TS=clean PUSH_MODE=false REF=refs/heads/feature run_pub
check "dry run on a branch: succeeds" 0 "$code" "$all"
grep -q ':main' <<<"$all" && bad "dry run on a branch names the tag main: $all" || pass "dry run on a branch: no tag main"
V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/feature run_pub
check "push on a branch: refused" 1 "$code" "$all" "refs/heads/main"
[ "$(count '^docker')" = 0 ] && pass "push on a branch: no call" || bad "calls: $(cat "$FAKE_LOG")"
V="$snap" TS=clean PUSH_MODE=true REF= run_pub
check "push without GITHUB_REF: refused" 1 "$code" "$all" "refs/heads/main"

# --- Guard: only a clean snapshot (VERSION has +) is published ---
for case in "0.1.0:clean" "0.1.0-rc.1:clean" "0.1.0+dirty:dirty" "0.0.0-dev.17+31af28a.dirty:dirty" "0.0.0-dev.17+31af28a:dirty"; do
  v="${case%%:*}"
  ts="${case##*:}"
  V="$v" TS="$ts" PUSH_MODE=true REF=refs/heads/main run_pub
  check "VERSION=$v TREE_STATE=$ts: skipped" 0 "$code" "$all" "not a snapshot: nothing to publish"
  [ ! -s "$FAKE_LOG" ] && pass "VERSION=$v TREE_STATE=$ts: no docker call" || bad "calls: $(cat "$FAKE_LOG")"
  [ -z "$out" ] && pass "VERSION=$v TREE_STATE=$ts: no digest output" || bad "stdout: $out"
done

# --- Failures stop the run ---
FAKE_DOCKER_FAIL_ON="robotelos-data-plane:$tag-arm64" V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_pub
check "push error: fails" 1 "$code" "$all" "snapshot-publish: FAIL"
[ "$(count 'robotelos-fleet-agent')" = 0 ] && pass "push error: stops before the next image" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_DOCKER_FAIL_ON="imagetools create" V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_pub
check "create error: fails" 1 "$code" "$all" "snapshot-publish: FAIL"
FAKE_DOCKER_FAIL_ON="imagetools inspect" V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_pub
check "inspect error: fails" 1 "$code" "$all" "snapshot-publish: FAIL"
V="" TS=clean PUSH_MODE=true REF=refs/heads/main run_pub
check "missing VERSION: fails" 1 "$code" "$all" "VERSION"
out="$(env -i PATH="$fakebin:$PATH" HOME="$HOME" VERSION="$snap" TREE_STATE=clean PUSH=true GITHUB_REF=refs/heads/main bash "$script" 2>&1)"
check "missing COMMIT: fails" 1 $? "$out" "COMMIT"

exit "$fail"
