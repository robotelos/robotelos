#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-sbom.sh with fake docker, syft, cosign and jq on PATH. Every fake appends its call to one log
# and fails when FAKE_FAIL_ON is a substring of the call. The fake jq runs the real filter of the script with the filter
# runner (see release-filter-runner.sh). Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
# shellcheck source=scripts/release-filter-runner.sh
source "$here/release-filter-runner.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

require_filter_runner
echo "release-sbom_test: filter runner branch: $FILTER_BRANCH"
export FILTER_RUN_STR="${FILTER_RUN[*]}"
# `go run` per call is slow: build the pinned gojq once.
if [ "$FILTER_BRANCH" = "go run gojq" ]; then
  gojq_exe="$work/gojq$(go env GOEXE)"
  GOBIN="$work/gobin" go install "$GOJQ_PINNED" && mv "$work/gobin/gojq$(go env GOEXE)" "$gojq_exe" && FILTER_RUN_STR="$gojq_exe"
  export FILTER_RUN_STR
fi

script="$here/release-sbom.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
export FAKE_TMP="$work/tmp"
mkdir -p "$FAKE_TMP"

cat >"$fakebin/jq" <<'FAKE'
#!/usr/bin/env bash
# shellcheck disable=SC2086
exec $FILTER_RUN_STR "$@"
FAKE
# The platform digest of an image: 63 times a (amd64) or b (arm64), then the first hex digit of the index digest.
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "docker $*" != *"$FAKE_FAIL_ON"* ]] || { echo "docker: failed" >&2; exit 1; }
if [ "$1 $2 $3" = "buildx imagetools inspect" ]; then
  ref="$4"
  c="${ref##*@sha256:}"
  c="${c:0:1}"
  amd="sha256:$(printf '%063d' 0 | tr 0 a)$c"
  arm="sha256:$(printf '%063d' 0 | tr 0 b)$c"
  junk="sha256:$(printf '%064d' 0 | tr 0 "$c")"
  m_amd="{\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"digest\":\"$amd\",\"size\":1,\"platform\":{\"architecture\":\"amd64\",\"os\":\"linux\"}}"
  m_arm="{\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"digest\":\"$arm\",\"size\":1,\"platform\":{\"architecture\":\"arm64\",\"os\":\"linux\",\"variant\":\"v8\"}}"
  m_att="{\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"digest\":\"$junk\",\"size\":1,\"platform\":{\"architecture\":\"unknown\",\"os\":\"unknown\"}}"
  m_s390="{\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"digest\":\"$junk\",\"size\":1,\"platform\":{\"architecture\":\"s390x\",\"os\":\"linux\"}}"
  list=""
  case "${FAKE_MANIFEST_MODE:-normal}:${ref}" in
    normal:*) list="$m_att,$m_amd,$m_s390,$m_arm" ;;
    noarm:*"${FAKE_MODE_IMAGE:-}"*) list="$m_att,$m_amd" ;;
    noamd:*"${FAKE_MODE_IMAGE:-}"*) list="$m_arm,$m_att" ;;
    dupamd:*"${FAKE_MODE_IMAGE:-}"*) list="$m_amd,$m_arm,$m_amd" ;;
    *) list="$m_amd,$m_arm" ;;
  esac
  printf '{"mediaType":"application/vnd.oci.image.index.v1+json","digest":"sha256:%s","size":1,"manifests":[%s]}\n' "${ref##*@sha256:}" "$list"
  exit 0
fi
echo "fake docker: unexpected call: $*" >&2
exit 99
FAKE
cat >"$fakebin/syft" <<'FAKE'
#!/usr/bin/env bash
echo "syft $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "syft $*" != *"$FAKE_FAIL_ON"* ]] || { echo "syft: failed" >&2; exit 1; }
out=""
for a in "$@"; do
  case "$a" in spdx-json=*) out="${a#spdx-json=}" ;; esac
done
[ -n "$out" ] || { echo "fake syft: no -o spdx-json=<file>" >&2; exit 98; }
echo '{"spdxVersion":"SPDX-2.3"}' >"$out" || exit 1
FAKE
cat >"$fakebin/cosign" <<'FAKE'
#!/usr/bin/env bash
echo "cosign $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "cosign $*" != *"$FAKE_FAIL_ON"* ]] || { echo "cosign: failed" >&2; exit 1; }
pred=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
  [ "${args[i]}" = --predicate ] && pred="${args[i + 1]}"
done
[ -s "$pred" ] || { echo "fake cosign: predicate file '$pred' is missing or empty" >&2; exit 97; }
exit 0
FAKE
chmod +x "$fakebin"/*

images="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
digests_for() {
  local img i=0 d
  for img in $images; do
    i=$((i + 1))
    d="$(printf '%x' $((i + $1)))"
    printf 'ghcr.io/robotelos/%s@sha256:%s\n' "$img" "$(printf "%64s" "" | tr ' ' "$d")"
  done
}
good_digests="$(digests_for 0)"

run() {
  : >"$FAKE_LOG"
  out="$(PATH="$fakebin:$PATH" TMPDIR="$FAKE_TMP" IMAGE_DIGESTS="${DIGESTS-$good_digests}" bash "$script" "$@" 2>&1)"
  code=$?
}
reset_fakes() { unset FAKE_FAIL_ON FAKE_MANIFEST_MODE FAKE_MODE_IMAGE; }
has() { grep -qF -- "$1" "$FAKE_LOG"; }
count() { grep -c -- "$1" "$FAKE_LOG"; }
no_leftover() {
  local l
  l="$(find "$FAKE_TMP" -mindepth 1 | head -1)"
  [ -z "$l" ] && pass "$1: temporary files removed" || bad "$1: left behind: $l"
}

# --- The happy path ---
reset_fakes
run
check "happy path: succeeds" 0 "$code" "$out"
[ "$(count '^docker ')" = 7 ] && pass "happy: seven index inspections" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^syft ')" = 14 ] && pass "happy: 14 syft calls" || bad "syft calls: $(count '^syft ')"
[ "$(count '^cosign ')" = 14 ] && pass "happy: 14 cosign calls" || bad "cosign calls: $(count '^cosign ')"
[ "$(wc -l <"$FAKE_LOG" | tr -d ' ')" = 35 ] && pass "happy: no other call (35 in all)" || bad "calls: $(cat "$FAKE_LOG")"
for img in $images; do
  ref="$(grep "/$img@" <<<"$good_digests")"
  repo="${ref%@*}"
  c="${ref##*@sha256:}"
  c="${c:0:1}"
  has "docker buildx imagetools inspect $ref --format {{json .Manifest}}" && pass "happy: inspect $img" || bad "calls: $(grep "/$img@" "$FAKE_LOG")"
  for arch in amd64 arm64; do
    [ "$arch" = amd64 ] && l=a || l=b
    pd="sha256:$(printf '%063d' 0 | tr 0 "$l")$c"
    grep -Eq "^syft scan registry:$repo@$pd --platform linux/$arch -o spdx-json=$FAKE_TMP/[^ ]+\$" "$FAKE_LOG" && pass "happy: syft $img $arch" || bad "calls: $(grep "$repo@$pd" "$FAKE_LOG")"
    grep -Eq "^cosign attest --yes --type spdxjson --predicate $FAKE_TMP/[^ ]+ $repo@$pd\$" "$FAKE_LOG" && pass "happy: cosign attest $img $arch" || bad "calls: $(grep "$repo@$pd" "$FAKE_LOG")"
    # the predicate that cosign attests is the file that syft wrote
    s="$(grep -E "^syft scan registry:$repo@$pd " "$FAKE_LOG" | sed 's/.*spdx-json=//')"
    k="$(grep -E "^cosign attest .* $repo@$pd\$" "$FAKE_LOG" | sed 's/.*--predicate \([^ ]*\) .*/\1/')"
    [ -n "$s" ] && [ "$s" = "$k" ] && pass "happy: $img $arch attests the file syft wrote" || bad "syft file '$s', cosign file '$k'"
  done
done
# per image: syft before cosign, amd64 before arm64
first="$(grep -nE '^(syft|cosign)' "$FAKE_LOG" | head -4 | sed 's/^[0-9]*://' | awk '{print $1 " " ($1=="syft" ? $5 : $NF)}' | tr '\n' ';')"
[[ "$first" == "syft linux/amd64;cosign"* ]] && pass "happy: order is syft then cosign, amd64 first" || bad "order: $first"
no_leftover happy

# --- Platforms ---
reset_fakes
FAKE_MANIFEST_MODE=noarm FAKE_MODE_IMAGE=robotelos-fleet-agent run
check "missing arm64 in one image: fails" 1 "$code" "$out" "linux/arm64"
[ "$(count '^syft')" = 0 ] && [ "$(count '^cosign')" = 0 ] && pass "missing arm64: nothing scanned or attested (all platforms are resolved first)" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_MANIFEST_MODE=noamd FAKE_MODE_IMAGE=robotelos-control-plane run
check "missing amd64: fails" 1 "$code" "$out" "linux/amd64"
FAKE_MANIFEST_MODE=dupamd FAKE_MODE_IMAGE=robotelos-migrate run
check "two linux/amd64 entries: fails" 1 "$code" "$out" "linux/amd64"
[ "$(count '^cosign')" = 0 ] && pass "duplicate platform: no attest" || bad "calls: $(cat "$FAKE_LOG")"
no_leftover platform-failures
reset_fakes
FAKE_FAIL_ON="docker buildx" run
check "inspect failure: fails" 1 "$code" "$out" "release-sbom: FAIL"
[ "$(count '^syft')" = 0 ] && pass "inspect failure: no syft" || bad "calls: $(cat "$FAKE_LOG")"
reset_fakes

# --- A failure stops the run ---
FAKE_FAIL_ON="--platform linux/arm64" run
check "syft failure: fails" 1 "$code" "$out" "syft"
[ "$(count '^syft')" = 2 ] && [ "$(count '^cosign')" = 1 ] && pass "syft failure: stops at once (2 syft, 1 cosign, no attest of the failed scan)" || bad "calls: $(cat "$FAKE_LOG")"
no_leftover "syft failure"
reset_fakes
FAKE_FAIL_ON="cosign attest" run
check "cosign failure: fails" 1 "$code" "$out" "cosign"
[ "$(count '^syft')" = 1 ] && [ "$(count '^cosign')" = 1 ] && pass "cosign failure: stops at once" || bad "calls: $(cat "$FAKE_LOG")"
no_leftover "cosign failure"
reset_fakes
third="$(grep robotelos-fleet-agent <<<"$good_digests")"
FAKE_FAIL_ON="syft scan registry:${third%@*}@" run
check "syft failure of the third image: fails" 1 "$code" "$out" "syft"
[ "$(count '^cosign')" = 4 ] && pass "third image: the first two images were attested, then stop" || bad "calls: $(cat "$FAKE_LOG")"
reset_fakes

# --- Inputs: nothing is called before they are valid ---
out="$(env -u IMAGE_DIGESTS PATH="$fakebin:$PATH" bash "$script" 2>&1)"
check "missing IMAGE_DIGESTS refused" 1 $? "$out" "IMAGE_DIGESTS"
h64="$(printf '%64s' '' | tr ' ' a)"
bad_digest_cases=(
  "$(head -5 <<<"$good_digests")"
  "$good_digests"$'\n'"ghcr.io/robotelos/robotelos-migrate@sha256:$h64"
  "$(sed '1s/@sha256:.*/@sha256:abc/' <<<"$good_digests")"
  "$(sed '1s/@sha256:\(.\)/@sha256:G/' <<<"$good_digests")"
  "$(sed '1s/robotelos-control-plane/robotelos-unknown/' <<<"$good_digests")"
  "$(sed '1s#ghcr.io/robotelos#example.com/robotelos#' <<<"$good_digests")"
  "$(sed '1s/robotelos-control-plane/robotelos-data-plane/' <<<"$good_digests")"
)
n=0
for d in "${bad_digest_cases[@]}"; do
  n=$((n + 1))
  DIGESTS="$d" run
  check "bad IMAGE_DIGESTS case $n refused" 1 "$code" "$out" "IMAGE_DIGESTS"
  [ ! -s "$FAKE_LOG" ] && pass "bad digests $n: no call" || bad "call with bad digests $n"
done
run extra
check "an argument is refused" 1 "$code" "$out" "usage"
exit "$fail"
