#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-charts.sh (issue 659) with fakes of release-env.sh, helm, gh, cosign and docker on PATH. The
# fake registry is a directory: <chart>.tgz there means the chart version exists. Every fake appends its call to ONE
# log, so the order of the calls can be asserted. Nothing is pushed anywhere. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/release-charts.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
export FAKE_REG="$work/registry"
export FAKE_ASSETS="$work/assets"

cat >"$fakebin/release-env" <<'FAKE'
#!/usr/bin/env bash
echo "release-env $*" >>"$FAKE_LOG"
[ "${FAKE_ENV_FAIL:-}" != 1 ] || { echo "release-env: tag v$2 does not point at HEAD" >&2; exit 1; }
printf "export VERSION='%s'\nexport TREE_STATE='%s'\n" "${FAKE_ENV_VERSION:-$2}" "${FAKE_ENV_TREE:-clean}"
FAKE
cat >"$fakebin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"$FAKE_LOG"
args=("$@")
opt() { local i; for ((i = 0; i < ${#args[@]}; i++)); do [ "${args[i]}" = "$1" ] && echo "${args[i + 1]}"; done; }
case "$1" in
  package)
    c="$(basename "$2")" v="$(opt --version)"
    printf 'chart %s %s\n' "$c" "$v" >"$(opt --destination)/$c-$v.tgz"
    ;;
  push)
    c="$(basename "$2")"
    c="${c%%-[0-9]*}"
    [ "${FAKE_PUSH_FAIL_ON:-}" != "$c" ] || { echo "Error: unexpected status 500" >&2; exit 1; }
    mkdir -p "$FAKE_REG"
    cp "$2" "$FAKE_REG/$c.tgz"
    printf 'Pushed: %s/%s:tag\nDigest: sha256:%s\n' "${3#oci://}" "$c" "$(sha256sum "$FAKE_REG/$c.tgz" | cut -c1-64)"
    ;;
  pull)
    ref="${2#oci://}" c="${ref##*/}" c="${c%@*}"
    [ -f "$FAKE_REG/$c.tgz" ] || { echo "Error: $ref: not found" >&2; exit 1; }
    dest="$(opt --destination)/$c.tgz"
    cp "$FAKE_REG/$c.tgz" "$dest"
    [[ "$ref" != *@* ]] || [ "${FAKE_PULL_DIGEST_CORRUPT:-}" != 1 ] || echo corrupt >>"$dest"
    printf 'Pulled: %s\nDigest: sha256:%s\n' "$ref" "$(sha256sum "$FAKE_REG/$c.tgz" | cut -c1-64)"
    ;;
  *) echo "fake helm: unexpected call: $*" >&2; exit 99 ;;
esac
FAKE
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
ref="${*: -1}" c="${ref##*/}" c="${c%%:*}"
[ "${FAKE_DOCKER_DENIED:-}" != 1 ] || { echo "ERROR: $ref: denied: requested access to the resource is denied" >&2; exit 1; }
[ -f "$FAKE_REG/$c.tgz" ] || { echo "ERROR: $ref: not found" >&2; exit 1; }
printf 'Name:      %s\n' "$ref"
FAKE
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "gh $*" >>"$FAKE_LOG"
args=("$@")
opt() { local i; for ((i = 0; i < ${#args[@]}; i++)); do [ "${args[i]}" = "$1" ] && echo "${args[i + 1]}"; done; }
case "$1 $2" in
  "release download") cp "$FAKE_ASSETS/$(opt --pattern)" "$(opt --dir)/" ;;
  "attestation verify") [ "${FAKE_ATTEST_FAIL:-}" != 1 ] || { echo "no attestation" >&2; exit 1; } ;;
  *) echo "fake gh: unexpected call: $*" >&2; exit 99 ;;
esac
FAKE
cat >"$fakebin/cosign" <<'FAKE'
#!/usr/bin/env bash
echo "cosign $*" >>"$FAKE_LOG"
[ "$1" != verify ] || [ "${FAKE_COSIGN_VERIFY_FAIL:-}" != 1 ] || { echo "no matching signatures" >&2; exit 1; }
exit 0
FAKE
chmod +x "$fakebin"/*
count() { grep -c -- "$1" "$FAKE_LOG"; }
line_of() { grep -n -- "$1" "$FAKE_LOG" | head -1 | cut -d: -f1; }
writes() { grep -c -E '^(helm push|cosign sign)' "$FAKE_LOG"; }

ver="0.1.0-rc.1"
charts="robotelos-control robotelos-data"

# --- package: the release mode ---
pkg() { # CHARTS_OUT given as $1
  : >"$FAKE_LOG"
  out="$(PATH="$fakebin:$PATH" RELEASE_ENV="$fakebin/release-env" CHARTS_OUT="$1" bash "$script" package "${PKG_VERSION-$ver}" 2>"$work/err")"
  code=$?
  all="$out"$'\n'"$(cat "$work/err")"
}
pkg "$work/charts"
check "package: succeeds" 0 "$code" "$all"
grep -qx "release-env release $ver" "$FAKE_LOG" && pass "package: the version comes from release-env.sh release" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^helm package')" = 2 ] && pass "package: each chart packaged exactly once" || bad "calls: $(cat "$FAKE_LOG")"
for c in $charts; do
  grep -q "^helm package .*deploy/helm/$c --version $ver --app-version $ver --destination $work/charts\$" "$FAKE_LOG" && pass "package: $c with --version and --app-version" || bad "calls: $(cat "$FAKE_LOG")"
  want="$(sha256sum "$work/charts/$c-$ver.tgz" | cut -c1-64)"
  grep -qx "$c=$want" <<<"$out" && pass "package: stdout names the sha256 of $c" || bad "stdout: $out"
done
[ "$(count '^helm push')" = 0 ] && pass "package: pushes nothing" || bad "calls: $(cat "$FAKE_LOG")"
pkg "$work/charts"
check "package: a non-empty CHARTS_OUT is refused (never packaged twice)" 1 "$code" "$all" "not empty"
FAKE_ENV_FAIL=1 pkg "$work/c2"
check "package: release-env.sh failure (no tag) refused" 1 "$code" "$all" "release-env"
[ "$(count '^helm')" = 0 ] && pass "package: no helm call without the tag" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_ENV_TREE=dirty pkg "$work/c3"
check "package: a dirty tree refused" 1 "$code" "$all" "TREE_STATE"
[ "$(count '^helm')" = 0 ] && pass "package: no helm call on a dirty tree" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_ENV_VERSION=0.1.0-rc.2 pkg "$work/c4"
check "package: another version from release-env refused" 1 "$code" "$all" "VERSION"
FAKE_ENV_VERSION="$ver+abc" pkg "$work/c5"
check "package: a snapshot version refused" 1 "$code" "$all" "VERSION"
pkg ""
check "package: CHARTS_OUT unset refused" 1 "$code" "$all" "CHARTS_OUT"
pkg "$repo_root/charts-out-test"
check "package: CHARTS_OUT inside the repository refused" 1 "$code" "$all" "outside the repository"
[ ! -e "$repo_root/charts-out-test" ] && pass "package: nothing created inside the repository" || { bad "created $repo_root/charts-out-test"; rm -rf "$repo_root/charts-out-test"; }
PKG_VERSION="v$ver" pkg "$work/c6"
check "package: a leading v refused" 1 "$code" "$all" "release-charts: FAIL"

# The attached assets and the job output of the release job.
mkdir -p "$FAKE_ASSETS"
cp "$work/charts/"*.tgz "$FAKE_ASSETS/"
good_shas="$(for c in $charts; do echo "$c=$(sha256sum "$FAKE_ASSETS/$c-$ver.tgz" | cut -c1-64)"; done)"

promote() { # MODE
  : >"$FAKE_LOG"
  out="$(PATH="$fakebin:$PATH" GH_TOKEN=x RELEASE_TOKEN_CAN_WRITE="${GUARD-true}" CHART_SHA256S="${SHAS-$good_shas}" bash "$script" "$1" robotelos/robotelos "$ver" 2>&1)"
  code=$?
}

# --- publish: a draft, nothing in the registry ---
rm -rf "$FAKE_REG"
promote publish
check "publish: succeeds" 0 "$code" "$out"
first_write="$(grep -n -E '^(helm push|cosign sign)' "$FAKE_LOG" | head -1 | cut -d: -f1)"
for c in $charts; do
  d="$(line_of "^gh release download v$ver --repo robotelos/robotelos --pattern $c-$ver.tgz")"
  a="$(line_of "^gh attestation verify .*$c-$ver.tgz --repo robotelos/robotelos --signer-workflow robotelos/robotelos/.github/workflows/release.yml")"
  [ -n "$d" ] && [ -n "$a" ] && [ "$d" -lt "$a" ] && [ "$a" -lt "$first_write" ] && pass "publish: $c downloaded and its provenance verified before any push" || bad "order: $(cat "$FAKE_LOG")"
  dig="sha256:$(sha256sum "$FAKE_ASSETS/$c-$ver.tgz" | cut -c1-64)"
  p="$(line_of "^helm push .*/$c-$ver.tgz oci://ghcr.io/robotelos/charts\$")"
  s="$(line_of "^cosign sign --yes ghcr.io/robotelos/charts/$c@$dig\$")"
  v="$(line_of "^cosign verify .*ghcr.io/robotelos/charts/$c@$dig\$")"
  q="$(line_of "^helm pull oci://ghcr.io/robotelos/charts/$c@$dig ")"
  [ -n "$p" ] && [ -n "$s" ] && [ -n "$v" ] && [ -n "$q" ] && [ "$p" -lt "$s" ] && [ "$s" -lt "$v" ] && [ "$v" -lt "$q" ] &&
    pass "publish: $c push -> sign by digest -> verify by digest -> pull by digest" || bad "order for $c: $(cat "$FAKE_LOG")"
  cmp -s "$FAKE_REG/$c.tgz" "$FAKE_ASSETS/$c-$ver.tgz" && pass "publish: the registry holds exactly the attached $c" || bad "registry bytes of $c"
done
grep -qF -- '--certificate-identity-regexp ^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$ ' "$FAKE_LOG" && pass "publish: cosign verify with the release identity" || bad "calls: $(cat "$FAKE_LOG")"

# --- publish: the attached file does not match the job output, or has no provenance ---
rm -rf "$FAKE_REG"
bad_shas="$(sed '1s/=./=0/' <<<"$good_shas")"
[ "$bad_shas" != "$good_shas" ] || bad_shas="$(sed '1s/=./=1/' <<<"$good_shas")"
SHAS="$bad_shas" promote publish
check "publish: sha256 mismatch refused" 1 "$code" "$out" "sha256"
[ "$(writes)" = 0 ] && [ "$(count '^docker')" = 0 ] && pass "publish: sha256 mismatch pushes and signs nothing" || bad "calls: $(cat "$FAKE_LOG")"
FAKE_ATTEST_FAIL=1 promote publish
check "publish: no provenance refused" 1 "$code" "$out" "attestation"
[ "$(writes)" = 0 ] && pass "publish: no provenance pushes nothing" || bad "calls: $(cat "$FAKE_LOG")"

# --- publish: a partial push, then the re-run ---
rm -rf "$FAKE_REG"
FAKE_PUSH_FAIL_ON=robotelos-data promote publish
check "partial push: the failing chart fails the run" 1 "$code" "$out" "robotelos-data"
[ -f "$FAKE_REG/robotelos-control.tgz" ] && [ ! -f "$FAKE_REG/robotelos-data.tgz" ] && pass "partial push: only the first chart is in the registry" || bad "registry: $(ls "$FAKE_REG" 2>&1)"
promote publish
check "partial push: the re-run succeeds" 0 "$code" "$out"
[ "$(count '^helm push .*robotelos-control')" = 0 ] && pass "partial push re-run: the identical first chart is not pushed again" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^helm push .*robotelos-data')" = 1 ] && pass "partial push re-run: the second chart is pushed" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^cosign sign --yes ghcr.io/robotelos/charts/robotelos-control@')" = 1 ] && pass "partial push re-run: the first chart is signed (its first run may have stopped before)" || bad "calls: $(cat "$FAKE_LOG")"

# --- publish: a different chart under the version ---
echo "another chart" >"$FAKE_REG/robotelos-control.tgz"
promote publish
check "different existing chart refused" 1 "$code" "$out" "differs"
[ "$(writes)" = 0 ] && pass "different existing chart: nothing pushed or signed" || bad "calls: $(cat "$FAKE_LOG")"

# --- publish: the registry cannot tell ---
rm -rf "$FAKE_REG"
FAKE_DOCKER_DENIED=1 promote publish
check "registry error fails closed" 1 "$code" "$out" "cannot tell"
[ "$(writes)" = 0 ] && pass "registry error: nothing pushed" || bad "calls: $(cat "$FAKE_LOG")"

# --- publish: the pull by digest differs, the signature does not verify ---
rm -rf "$FAKE_REG"
FAKE_PULL_DIGEST_CORRUPT=1 promote publish
check "pull by digest differs: fails" 1 "$code" "$out" "by digest"
rm -rf "$FAKE_REG"
FAKE_COSIGN_VERIFY_FAIL=1 promote publish
check "signature does not verify: fails" 1 "$code" "$out" "cosign verify"

# --- verify: the release is already published ---
rm -rf "$FAKE_REG"
promote publish >/dev/null
promote verify
check "verify: succeeds when the registry holds the attached charts" 0 "$code" "$out"
[ "$(writes)" = 0 ] && pass "verify: nothing pushed or signed" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^cosign verify ')" = 2 ] && pass "verify: both signatures verified" || bad "calls: $(cat "$FAKE_LOG")"
rm -f "$FAKE_REG/robotelos-data.tgz"
promote verify
check "verify: a missing chart fails" 1 "$code" "$out" "robotelos-data"
[ "$(writes)" = 0 ] && pass "verify: a missing chart is not pushed" || bad "calls: $(cat "$FAKE_LOG")"

# --- inputs ---
for g in "" false; do
  GUARD="$g" promote publish
  check "RELEASE_TOKEN_CAN_WRITE='$g' refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"
  [ ! -s "$FAKE_LOG" ] && pass "guard '$g': no call" || bad "calls: $(cat "$FAKE_LOG")"
done
for s in "" "$(head -1 <<<"$good_shas")" "$good_shas"$'\n'"robotelos-mcpmock=$(printf '%64s' '' | tr ' ' a)" "$(sed '1s/=.*/=abc/' <<<"$good_shas")"; do
  SHAS="$s" promote publish
  check "bad CHART_SHA256S refused" 1 "$code" "$out" "CHART_SHA256S"
  [ ! -s "$FAKE_LOG" ] && pass "bad CHART_SHA256S: no call" || bad "calls: $(cat "$FAKE_LOG")"
done
promote bogus
check "unknown mode refused" 1 "$code" "$out" "usage"
exit "$fail"
