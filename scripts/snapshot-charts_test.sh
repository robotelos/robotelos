#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-charts.sh with a fake `helm` on PATH (the fake logs every call). Nothing is pushed.
# Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/snapshot-charts.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
cat >"$fakebin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"$FAKE_LOG"
if [ -n "${FAKE_HELM_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_HELM_FAIL_ON"* ]]; then
  echo "helm: failed" >&2
  exit 1
fi
case "$1" in
  package)
    dest="" ver="" chart="$2"
    args=("$@")
    for ((i = 0; i < ${#args[@]}; i++)); do
      [ "${args[i]}" = --destination ] && dest="${args[i + 1]}"
      [ "${args[i]}" = --version ] && ver="${args[i + 1]}"
    done
    : >"$dest/$(basename "$chart")-$ver.tgz"
    echo "Successfully packaged chart and saved it to: $dest/$(basename "$chart")-$ver.tgz"
    ;;
  push)
    name="$(basename "$2")"
    name="${name%%-[0-9]*}"
    if [ "${FAKE_HELM_NODIGEST:-}" = 1 ]; then echo "Pushed: $3/$name"; exit 0; fi
    dig="sha256:$(printf '%s' "$name" | od -An -tx1 | tr -d ' \n' | head -c 64 | sed -e :a -e 's/^.\{1,63\}$/&0/;ta')"
    printf 'Pushed: %s/%s:tag\nDigest: %s\n' "${3#oci://}" "$name" "$dig"
    ;;
esac
exit 0
FAKE
chmod +x "$fakebin/helm"

snap="0.0.0-dev.17+31af28a"
run_ch() { # variables V, TS, PUSH_MODE, REF
  : >"$FAKE_LOG"
  out="$(env -i PATH="$fakebin:$PATH" HOME="$HOME" FAKE_LOG="$FAKE_LOG" FAKE_HELM_FAIL_ON="${FAKE_HELM_FAIL_ON:-}" FAKE_HELM_NODIGEST="${FAKE_HELM_NODIGEST:-}" VERSION="$V" TREE_STATE="${TS-clean}" PUSH="${PUSH_MODE-}" GITHUB_REF="${REF-}" CHARTS_OUT="$work/out" bash "$script" 2>"$work/err")"
  code=$?
  err="$(cat "$work/err")"
  all="$out"$'\n'"$err"
}
count() { grep -c -- "$1" "$FAKE_LOG"; }
mkdir -p "$work/out"

# --- A snapshot with PUSH=true on main ---
V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "push: succeeds" 0 "$code" "$all"
for c in robotelos-control robotelos-data; do
  grep -q "^helm package .*deploy/helm/$c --version $snap --app-version $snap" "$FAKE_LOG" && pass "push: $c packaged with --version and --app-version" || bad "calls: $(cat "$FAKE_LOG")"
  grep -q "^helm push .*$c-$snap.tgz oci://ghcr.io/robotelos/charts\$" "$FAKE_LOG" && pass "push: $c pushed to oci://ghcr.io/robotelos/charts" || bad "calls: $(cat "$FAKE_LOG")"
  grep -qx "ghcr.io/robotelos/charts/$c@sha256:[0-9a-f]\{64\}" <<<"$out" && pass "push: $c digest line on stdout" || bad "stdout: $out"
done
[ "$(count '^helm push')" = 2 ] && pass "push: exactly two pushes" || bad "calls: $(cat "$FAKE_LOG")"
grep -q 'robotelos-observability-dev' "$FAKE_LOG" && bad "the dev chart was touched" || pass "push: the dev observability chart is not published"
grep -q 'Pushed:' <<<"$all" && pass "push: prints the ref helm pushed to" || bad "output: $all"

# --- Dry run: packages, pushes nothing ---
for p in "" false; do
  V="$snap" TS=clean PUSH_MODE="$p" REF=refs/heads/feature run_ch
  check "PUSH='$p': succeeds" 0 "$code" "$all" "would"
  [ "$(count '^helm package')" = 2 ] && [ "$(count '^helm push')" = 0 ] && pass "PUSH='$p': packages, no push" || bad "calls: $(cat "$FAKE_LOG")"
done
V="$snap" TS=clean PUSH_MODE=maybe REF=refs/heads/main run_ch
check "PUSH=maybe refused" 1 "$code" "$all" "PUSH must be"
V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/feature run_ch
check "push on a branch refused" 1 "$code" "$all" "refs/heads/main"
[ "$(count '^helm')" = 0 ] && pass "push on a branch: no helm call" || bad "calls: $(cat "$FAKE_LOG")"

# --- Guard ---
for case in "0.1.0:clean" "0.1.0-rc.1:clean" "0.1.0+dirty:dirty" "0.0.0-dev.17+31af28a:dirty"; do
  V="${case%%:*}" TS="${case##*:}" PUSH_MODE=true REF=refs/heads/main run_ch
  check "VERSION=${case%%:*} TREE_STATE=${case##*:}: skipped" 0 "$code" "$all" "not a snapshot: nothing to publish"
  [ ! -s "$FAKE_LOG" ] && pass "VERSION=${case%%:*} ${case##*:}: no helm call" || bad "calls: $(cat "$FAKE_LOG")"
done
# A version with build metadata but no pre-release part is a release version: never pushed.
V="0.1.0+abc1234" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "no pre-release part: refused" 1 "$code" "$all" "pre-release"
[ "$(count '^helm push')" = 0 ] && pass "no pre-release part: no push" || bad "calls: $(cat "$FAKE_LOG")"

# --- Failures ---
FAKE_HELM_FAIL_ON="package" V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "package error: fails" 1 "$code" "$all" "snapshot-charts: FAIL"
[ "$(count '^helm push')" = 0 ] && pass "package error: no push" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_HELM_FAIL_ON="push" V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "push error: fails" 1 "$code" "$all" "snapshot-charts: FAIL"
FAKE_HELM_NODIGEST=1 V="$snap" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "no digest in the push output: fails" 1 "$code" "$all" "digest"
V="" TS=clean PUSH_MODE=true REF=refs/heads/main run_ch
check "missing VERSION: fails" 1 "$code" "$all" "VERSION"

exit "$fail"
