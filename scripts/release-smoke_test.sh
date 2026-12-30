#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-smoke.sh with fake gh, cosign, docker, tar and sha256sum on PATH. Every fake appends its call
# to one log and fails when FAKE_FAIL_ON is a substring of the call. The fake gh applies the real `--jq` filter of the
# script with the filter runner (see release-filter-runner.sh). Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
# shellcheck source=scripts/release-filter-runner.sh
source "$here/release-filter-runner.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

require_filter_runner
echo "release-smoke_test: filter runner branch: $FILTER_BRANCH"
export FILTER_RUN_STR="${FILTER_RUN[*]}"
# `go run` per call is slow: build the pinned gojq once.
if [ "$FILTER_BRANCH" = "go run gojq" ]; then
  gojq_exe="$work/gojq$(go env GOEXE)"
  GOBIN="$work/gobin" go install "$GOJQ_PINNED" && mv "$work/gobin/gojq$(go env GOEXE)" "$gojq_exe" && FILTER_RUN_STR="$gojq_exe"
  export FILTER_RUN_STR
fi

script="$here/release-smoke.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
export FAKE_DIR="$work/fx"
export FAKE_TMP="$work/tmp"
mkdir -p "$FAKE_TMP"

cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "gh $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "gh $*" != *"$FAKE_FAIL_ON"* ]] || { echo "gh: failed" >&2; exit 1; }
if [ "$1" = api ] && [ "$2" = --paginate ]; then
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
if [ "$1" = api ]; then # asset download: the body is on stdout
  cat "$FAKE_DIR/body.txt" # every download holds the archive lines, so checksums.txt lists them
  exit 0
fi
[ "$1 $2" = "attestation verify" ] && exit 0
echo "fake gh: unexpected call: $*" >&2
exit 99
FAKE
cat >"$fakebin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "helm $*" != *"$FAKE_FAIL_ON"* ]] || { echo "Error: template: parse error" >&2; exit 1; }
[ "$1" = template ] || { echo "fake helm: unexpected call: $*" >&2; exit 99; }
echo "kind: Deployment"
FAKE
chmod +x "$fakebin/helm"
cat >"$fakebin/cosign" <<'FAKE'
#!/usr/bin/env bash
echo "cosign $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "cosign $*" != *"$FAKE_FAIL_ON"* ]] || { echo "cosign: failed" >&2; exit 1; }
if [ "$1" = verify-attestation ]; then # one DSSE envelope per line; the in-toto statement is base64 in "payload"
  ref="${@: -1}"
  hex="${ref##*@sha256:}"
  subject="$hex"
  [ "${FAKE_ATT_MODE:-ok}" != wrongsubject ] || subject="$(printf '%064d' 0 | tr 0 f)"
  spdx='"spdxVersion":"SPDX-2.3",'
  [ "${FAKE_ATT_MODE:-ok}" != nospdx ] || spdx=""
  packages='"packages":[{"name":"libc"}]'
  [ "${FAKE_ATT_MODE:-ok}" != nopackages ] || packages='"packages":[]'
  [ "${FAKE_ATT_MODE:-ok}" != nopackagesfield ] || packages='"files":[]'
  [ "${FAKE_ATT_MODE:-ok}" != emptyout ] || exit 0
  stmt="{\"_type\":\"https://in-toto.io/Statement/v0.1\",\"subject\":[{\"name\":\"x\",\"digest\":{\"sha256\":\"$subject\"}}],\"predicateType\":\"https://spdx.dev/Document\",\"predicate\":{$spdx$packages}}"
  printf '{"payloadType":"application/vnd.in-toto+json","payload":"%s","signatures":[]}\n' "$(printf '%s' "$stmt" | base64 | tr -d '\n')"
fi
exit 0
FAKE
cat >"$fakebin/jq" <<'FAKE'
#!/usr/bin/env bash
# shellcheck disable=SC2086
exec $FILTER_RUN_STR "$@"
FAKE
cat >"$fakebin/sha256sum" <<'FAKE'
#!/usr/bin/env bash
echo "sha256sum $* (in $(basename "$PWD" | sed 's/[0-9A-Za-z]*$/X/'))" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "sha256sum $*" != *"$FAKE_FAIL_ON"* ]] || { echo "sha256sum: FAILED" >&2; exit 1; }
exit 0
FAKE
cat >"$fakebin/tar" <<'FAKE'
#!/usr/bin/env bash
echo "tar $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "tar $*" != *"$FAKE_FAIL_ON"* ]] || { echo "tar: failed" >&2; exit 1; }
dest=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
  [ "${args[i]}" = -C ] && dest="${args[i + 1]}"
done
[ -d "$dest" ] || { echo "fake tar: no -C directory" >&2; exit 1; }
if [[ "$*" == *robotelos-tools_* ]]; then # the tools archive: the tools, except FAKE_MISSING_TOOL
  for t in robotelos-arc robotelos-chat robotelos-mcpmock; do
    [ "$t" != "${FAKE_MISSING_TOOL:-none}" ] || continue
    out="$t $FAKE_VERSION (commit $FAKE_COMMIT7, built 2026-12-03T00:00:00Z, go1.26.0)"
    [ "$t" != "${FAKE_DIRTY_TOOL:-none}" ] || out="$t $FAKE_VERSION (commit $FAKE_COMMIT7, dirty, built 2026-12-03T00:00:00Z, go1.26.0)"
    printf '#!/usr/bin/env bash\necho "tool %s $*" >>"$FAKE_LOG"\necho "%s"\n' "$t" "$out" >"$dest/$t"
    chmod +x "$dest/$t"
  done
  exit 0
fi
printf '#!/usr/bin/env bash\necho "$FAKE_CLI_OUT"\n' >"$dest/robotelos"
chmod +x "$dest/robotelos"
FAKE
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL_ON:-}" ] || [[ "docker $*" != *"$FAKE_FAIL_ON"* ]] || { echo "docker: failed" >&2; exit 1; }
if [ "$1" = run ] && [[ "$*" == *ROBOTELOS_MCPMOCK_AUTH=none* ]]; then # the refusal check of the mock image
  case "${FAKE_REFUSAL_MODE:-refuses}" in
    refuses)
      echo '{"level":"ERROR","msg":"configuration","error":"ROBOTELOS_MCPMOCK_AUTH is none, which is accepted only on a loopback address, and ROBOTELOS_MCPMOCK_ADDR is not one: choose api_key or basic"}'
      exit 2 ;;
    starts) echo '{"level":"INFO","msg":"listening"}'; exit 0 ;;
    othererror) echo "docker: Error response from daemon: pull access denied" >&2; exit 125 ;;
    hangs) exec sleep 30 ;; # a server that started and never exits; the script's timeout must end it
  esac
fi
if [ "$1" = rm ]; then exit 0; fi # docker rm -f <name> after a timeout
if [ "$1" = run ]; then # docker run --rm <ref> --version
  ref="$3"
  name="${ref##*/}"
  name="${name%%@*}"
  tree=""
  [[ "$name" != "${FAKE_DIRTY_IMAGE:-none}" ]] || tree="dirty, "
  [[ "$name" != "${FAKE_RENAMED_IMAGE:-none}" ]] || name="other"
  echo "$name $FAKE_VERSION (commit $FAKE_COMMIT7, ${tree}built 2026-12-03T00:00:00Z, go1.26.0)"
  exit 0
fi
if [ "$1 $2 $3" = "buildx imagetools inspect" ]; then
  if [[ "$*" == *--format* ]]; then # the JSON of the index (platform digests)
    ref="$4"
    c="${ref##*@sha256:}"
    c="${c:0:1}"
    amd="sha256:$(printf "%063d" 0 | tr 0 a)$c"
    arm="sha256:$(printf "%063d" 0 | tr 0 b)$c"
    junk="sha256:$(printf "%064d" 0 | tr 0 "$c")"
    m_amd="{\"digest\":\"$amd\",\"platform\":{\"architecture\":\"amd64\",\"os\":\"linux\"}}"
    m_arm="{\"digest\":\"$arm\",\"platform\":{\"architecture\":\"arm64\",\"os\":\"linux\",\"variant\":\"v8\"}}"
    m_att="{\"digest\":\"$junk\",\"platform\":{\"architecture\":\"unknown\",\"os\":\"unknown\"}}"
    case "${FAKE_MANIFEST_MODE:-normal}" in
      normal) list="$m_att,$m_amd,$m_arm" ;;
      noarm) list="$m_att,$m_amd" ;;
      *) list="$m_amd,$m_arm" ;;
    esac
    printf "{\"mediaType\":\"application/vnd.oci.image.index.v1+json\",\"manifests\":[%s]}
" "$list"
    exit 0
  fi
  printf 'Name:      %s\nMediaType: application/vnd.oci.image.index.v1+json\n\nManifests:\n' "${@: -1}"
  for p in $FAKE_PLATFORMS; do printf '  Name:      %s@sha256:1\n  Platform:  %s\n\n' "${@: -1}" "$p"; done
  exit 0
fi
echo "fake docker: unexpected call: $*" >&2
exit 99
FAKE
chmod +x "$fakebin"/*

commit="0123456789abcdef0123456789abcdef01234567"
export FAKE_COMMIT7="0123456"
export FAKE_VERSION="1.2.3"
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

# asset_names VERSION: every asset a release must hold, one per line.
asset_names() {
  local v="$1" os arch ext base
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      ext=tar.gz
      [ "$os" = windows ] && ext=zip
      for base in robotelos robotelos-server robotelos-load robotelos-tools; do
        echo "${base}_${v}_${os}_${arch}.$ext"
        echo "${base}_${v}_${os}_${arch}.$ext.sbom.json"
      done
    done
  done
  echo checksums.txt
  echo checksums.txt.sigstore.json
  echo install.sh
  echo install.ps1
  echo "robotelos-control-$v.tgz"
  echo "robotelos-data-$v.tgz"
}
# release VERSION DRAFT [OMIT_ASSET]: one page with that release holding every asset except OMIT_ASSET.
release() {
  local assets="" n=100 name
  while IFS= read -r name; do
    [ "$name" != "${3:-}" ] || continue
    n=$((n + 1))
    assets="${assets:+$assets,}{\"id\":$n,\"name\":\"$name\"}"
  done < <(asset_names "$1")
  rm -rf "$FAKE_DIR"
  mkdir -p "$FAKE_DIR"
  asset_names "$1" | grep -v "\.tgz$" | sed "s/^/0000  /" >"$FAKE_DIR/body.txt" # the charts are not in checksums.txt
  printf '[{"id":1,"tag_name":"v0.0.1","draft":false,"assets":[{"id":5,"name":"x"}]},{"id":7,"tag_name":"v%s","draft":%s,"assets":[%s]}]' "$1" "${2-true}" "$assets" >"$FAKE_DIR/page1.json"
}
reset_fakes() {
  export FAKE_PLATFORMS="linux/amd64 linux/arm64 linux/s390x"
  export FAKE_CLI_OUT="robotelos $FAKE_VERSION (commit $FAKE_COMMIT7, built 2026-12-03T00:00:00Z, go1.26.0)"
  unset FAKE_FAIL_ON FAKE_DIRTY_IMAGE FAKE_RENAMED_IMAGE FAKE_ATT_MODE FAKE_MANIFEST_MODE FAKE_MISSING_TOOL FAKE_DIRTY_TOOL FAKE_REFUSAL_MODE
}
run() {
  : >"$FAKE_LOG"
  out="$(PATH="$fakebin:$PATH" TMPDIR="$FAKE_TMP" GH_TOKEN=x RELEASE_TOKEN_CAN_WRITE="${GUARD-true}" IMAGE_DIGESTS="${DIGESTS-$good_digests}" bash "$script" "$@" 2>&1)"
  code=$?
}
has() { grep -qF -- "$1" "$FAKE_LOG"; }
count() { grep -c -- "$1" "$FAKE_LOG"; }
id_regexp='^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'
oidc="--certificate-oidc-issuer https://token.actions.githubusercontent.com"

# --- The happy path ---
reset_fakes
release 1.2.3 true
run robotelos/robotelos 1.2.3 "$commit"
check "happy path: succeeds" 0 "$code" "$out"
[ "$(count '^gh api --paginate')" = 1 ] && pass "happy: one release listing" || bad "calls: $(cat "$FAKE_LOG")"
[ "$(count '^gh api -H')" = 54 ] && pass "happy: 54 assets downloaded (24 archives, 24 SBOMs, checksums, bundle, two installers, two charts)" || bad "downloads: $(count '^gh api -H') $(cat "$FAKE_LOG")"
has 'sha256sum -c checksums.txt' && pass "happy: sha256sum -c checksums.txt" || bad "calls: $(cat "$FAKE_LOG")"
has "cosign verify-blob --bundle checksums.txt.sigstore.json $oidc --certificate-identity-regexp $id_regexp checksums.txt" && pass "happy: verify-blob of checksums.txt with the bundle" || bad "calls: $(grep verify-blob "$FAKE_LOG")"
for img in $images; do
  ref="$(grep "/$img@" <<<"$good_digests")"
  has "cosign verify $oidc --certificate-identity-regexp $id_regexp $ref" && pass "happy: cosign verify $img" || bad "calls: $(grep "cosign verify" "$FAKE_LOG")"
  has "gh attestation verify oci://$ref --repo robotelos/robotelos --signer-workflow robotelos/robotelos/.github/workflows/release.yml" && pass "happy: attestation of $img" || bad "calls: $(grep attestation "$FAKE_LOG")"
  has "docker run --rm $ref --version" && pass "happy: docker run $img" || bad "calls: $(grep "docker run" "$FAKE_LOG")"
  has "docker buildx imagetools inspect $ref" && pass "happy: imagetools inspect $img" || bad "calls: $(grep imagetools "$FAKE_LOG")"
done
for c in robotelos-control robotelos-data; do
  grep -E "^gh attestation verify .*/$c-1\.2\.3\.tgz --repo robotelos/robotelos --signer-workflow robotelos/robotelos/\.github/workflows/release\.yml\$" "$FAKE_LOG" >/dev/null && pass "happy: provenance of the attached $c chart" || bad "calls: $(grep attestation "$FAKE_LOG")"
done
grep -E '^helm template robotelos-control .*/robotelos-control-1\.2\.3\.tgz --namespace robotelos-control --set fleetEndpoint\.hosts=\{172\.18\.0\.2\} --set fleets\[0\]\.name=nonprod --set fleets\[0\]\.class=nonprod --set fleets\[0\]\.credentialHash=00$' "$FAKE_LOG" >/dev/null && pass "happy: robotelos-control renders with the arguments of chart-registry-check.sh" || bad "calls: $(grep helm "$FAKE_LOG")"
grep -E '^helm template robotelos-data .*/robotelos-data-1\.2\.3\.tgz --namespace robotelos-data --set controlPlane\.address=172\.18\.0\.2:30443$' "$FAKE_LOG" >/dev/null && pass "happy: robotelos-data renders with the arguments of chart-registry-check.sh" || bad "calls: $(grep helm "$FAKE_LOG")"
[ "$(count '^gh attestation verify')" = 11 ] && pass "happy: eleven attestation checks (CLI and tools archives, two charts, seven images)" || bad "calls: $(grep attestation "$FAKE_LOG")"
grep -E '^gh attestation verify [^o].*robotelos_1\.2\.3_linux_amd64\.tar\.gz --repo' "$FAKE_LOG" >/dev/null && pass "happy: attestation of the linux_amd64 CLI archive" || bad "calls: $(grep attestation "$FAKE_LOG")"
grep -E '^gh attestation verify [^o].*robotelos-tools_1\.2\.3_linux_amd64\.tar\.gz --repo' "$FAKE_LOG" >/dev/null && pass "happy: attestation of the linux_amd64 tools archive" || bad "calls: $(grep attestation "$FAKE_LOG")"
has 'tar -xzf' && pass "happy: archive extracted" || bad "calls: $(cat "$FAKE_LOG")"
grep -E '^tar -xzf .*robotelos-tools_1\.2\.3_linux_amd64\.tar\.gz' "$FAKE_LOG" >/dev/null && pass "happy: the linux_amd64 tools archive extracted" || bad "calls: $(grep '^tar' "$FAKE_LOG")"
for t in robotelos-arc robotelos-chat robotelos-mcpmock; do
  has "tool $t --version" && pass "happy: $t --version from the tools archive" || bad "calls: $(cat "$FAKE_LOG")"
done
mock_ref="$(grep "/robotelos-mcpmock@" <<<"$good_digests")"
grep -E "^docker run --rm --name [a-z0-9-]+ -e ROBOTELOS_MCPMOCK_ADDR=0\.0\.0\.0:3030 -e ROBOTELOS_MCPMOCK_AUTH=none $mock_ref\$" "$FAKE_LOG" >/dev/null &&
  pass "happy: the mock image is run unauthenticated off loopback" || bad "calls: $(grep 'docker run' "$FAKE_LOG")"
[ "$(count '^docker rm')" = 0 ] && pass "happy: no container to remove after a refusal" || bad "calls: $(grep 'docker rm' "$FAKE_LOG")"
if grep -E '^gh (release|api) .*(-X|--method|POST|PATCH|DELETE|PUT)|^gh release (edit|upload|delete)' "$FAKE_LOG" >/dev/null; then bad "a gh write call: $(cat "$FAKE_LOG")"; else pass "happy: no write call to GitHub"; fi
leftover="$(find "$FAKE_TMP" -mindepth 1 | head -1)"
[ -z "$leftover" ] && pass "happy: the temporary directory is removed" || bad "left behind: $leftover"

# --- Release lookup ---
reset_fakes
release 1.2.3 false
run robotelos/robotelos 1.2.3 "$commit"
check "published release (not a draft): refused" 1 "$code" "$out" "release-smoke: FAIL"
[ "$(count '^gh api -H')" = 0 ] && pass "published: nothing downloaded" || bad "calls: $(cat "$FAKE_LOG")"
release 9.9.9 true
run robotelos/robotelos 1.2.3 "$commit"
check "no draft for the version: refused" 1 "$code" "$out" "release-smoke: FAIL"
release 1.2.3 true
FAKE_FAIL_ON="--paginate" run robotelos/robotelos 1.2.3 "$commit"
check "listing error: fails" 1 "$code" "$out" "release-smoke: FAIL"
# Two drafts with the same tag are ambiguous.
release 1.2.3 true
sed -i 's/^\[{"id":1,/[{"id":3,"tag_name":"v1.2.3","draft":true,"assets":[]},{"id":1,/' "$FAKE_DIR/page1.json"
run robotelos/robotelos 1.2.3 "$commit"
check "two drafts for the tag: refused" 1 "$code" "$out" "release-smoke: FAIL"

# An archive missing from checksums.txt must fail even when its SBOM line (which holds the archive name as a substring) stays.
release 1.2.3 true
sed -i "/robotelos_1.2.3_linux_arm64.tar.gz$/d" "$FAKE_DIR/body.txt"
run robotelos/robotelos 1.2.3 "$commit"
check "archive missing from checksums.txt, SBOM line present: refused" 1 "$code" "$out" "does not list the archive"

# An installer missing from checksums.txt must fail too: the signed checksums cover install.sh and install.ps1.
for inst in install.sh install.ps1; do
  release 1.2.3 true
  sed -i "/  $inst\$/d" "$FAKE_DIR/body.txt"
  run robotelos/robotelos 1.2.3 "$commit"
  check "$inst missing from checksums.txt: refused" 1 "$code" "$out" "does not list the archive '$inst'"
done

# --- Every missing asset fails, naming it ---
while IFS= read -r name; do
  release 1.2.3 true "$name"
  run robotelos/robotelos 1.2.3 "$commit"
  check "missing asset $name: refused" 1 "$code" "$out" "$name"
  [ "$(count '^gh api -H')" = 0 ] && [ "$(count '^cosign')" = 0 ] || bad "work after a missing asset $name"
done < <(asset_names 1.2.3)
release 1.2.3 true
sed -i 's/"name":"checksums.txt"/"name":"checksums.txt.bak"/' "$FAKE_DIR/page1.json"
run robotelos/robotelos 1.2.3 "$commit"
check "checksums.txt renamed away: refused" 1 "$code" "$out" "checksums.txt"

# --- A single failing check fails the run ---
fails=(
  "FAKE_FAIL_ON=-H|download"
  "FAKE_FAIL_ON=sha256sum -c|checksum verification"
  "FAKE_FAIL_ON=cosign verify-blob|checksums signature"
  "FAKE_FAIL_ON=cosign verify $oidc|image signature"
  "FAKE_FAIL_ON=@sha256:3333|signature of the third image"
  "FAKE_FAIL_ON=attestation verify oci://|image attestation"
  "FAKE_FAIL_ON=linux_amd64.tar.gz --repo|archive attestation"
  "FAKE_FAIL_ON=robotelos-tools_1.2.3_linux_amd64.tar.gz --repo|tools archive attestation"
  "FAKE_FAIL_ON=robotelos-tools_1.2.3_linux_amd64.tar.gz -C|tools archive extraction"
  "FAKE_FAIL_ON=tar -xzf|extraction"
  "FAKE_FAIL_ON=docker run|docker run"
  "FAKE_FAIL_ON=imagetools inspect|inspect"
  "FAKE_FAIL_ON=verify-attestation|SBOM attestation"
  "FAKE_FAIL_ON=--format|platform digest listing"
  "FAKE_FAIL_ON=robotelos-control-1.2.3.tgz --repo|chart attestation"
  "FAKE_FAIL_ON=helm template robotelos-data|chart render"
)
for f in "${fails[@]}"; do
  reset_fakes
  release 1.2.3 true
  want="${f%%|*}"
  desc="${f##*|}"
  export "${want?}"
  run robotelos/robotelos 1.2.3 "$commit"
  check "failure of $desc: fails the run" 1 "$code" "$out" "release-smoke: FAIL"
  leftover="$(find "$FAKE_TMP" -mindepth 1 | head -1)"
  [ -z "$leftover" ] && pass "failure of $desc: temporary directory removed" || bad "left behind: $leftover"
done
reset_fakes

# --- The version line must match exactly ---
release 1.2.3 true
for cli in \
  "robotelos 1.2.3 (commit 0123456, dirty, built 2026-12-03T00:00:00Z, go1.26.0)" \
  "robotelos 1.2.4 (commit 0123456, built 2026-12-03T00:00:00Z, go1.26.0)" \
  "robotelos 1.2.3 (commit 0123457, built 2026-12-03T00:00:00Z, go1.26.0)" \
  "robotelos 1.2.3-rc.1 (commit 0123456, built 2026-12-03T00:00:00Z, go1.26.0)" \
  "xrobotelos 1.2.3 (commit 0123456, built 2026-12-03T00:00:00Z, go1.26.0)" \
  "robotelos dev (commit unknown, built unknown, go1.26.0)" \
  ""; do
  FAKE_CLI_OUT="$cli" run robotelos/robotelos 1.2.3 "$commit"
  check "CLI line '$cli' fails" 1 "$code" "$out" "robotelos version"
done
for img in $images; do
  FAKE_DIRTY_IMAGE="$img" run robotelos/robotelos 1.2.3 "$commit"
  check "dirty $img fails" 1 "$code" "$out" "$img"
  FAKE_RENAMED_IMAGE="$img" run robotelos/robotelos 1.2.3 "$commit"
  check "wrong binary name in $img fails" 1 "$code" "$out" "$img"
done
FAKE_VERSION="1.2.4" run robotelos/robotelos 1.2.3 "$commit"
check "wrong version in the images fails" 1 "$code" "$out" "release-smoke: FAIL"

# --- The tools archive: a missing or wrong tool fails the release ---
reset_fakes
release 1.2.3 true
for t in robotelos-arc robotelos-chat robotelos-mcpmock; do
  FAKE_MISSING_TOOL="$t" run robotelos/robotelos 1.2.3 "$commit"
  check "tools archive without $t: fails" 1 "$code" "$out" "$t"
  FAKE_DIRTY_TOOL="$t" run robotelos/robotelos 1.2.3 "$commit"
  check "dirty $t in the tools archive: fails" 1 "$code" "$out" "$t"
done

# --- The mock image refuses to start unauthenticated off loopback ---
FAKE_REFUSAL_MODE=starts run robotelos/robotelos 1.2.3 "$commit"
check "the mock image starts without authentication: fails" 1 "$code" "$out" "started"
FAKE_REFUSAL_MODE=othererror run robotelos/robotelos 1.2.3 "$commit"
check "the mock image fails for another reason: fails" 1 "$code" "$out" "loopback"
SECONDS=0
FAKE_REFUSAL_MODE=hangs RELEASE_SMOKE_REFUSAL_TIMEOUT=2 run robotelos/robotelos 1.2.3 "$commit"
check "the mock image never exits (a regressed guard): the timeout fails it" 1 "$code" "$out" "did not exit"
[ "$SECONDS" -lt 25 ] && pass "hangs: the timeout ended the run (${SECONDS}s)" || bad "hangs: the run took ${SECONDS}s"
grep -E '^docker rm -f [a-z0-9-]+$' "$FAKE_LOG" >/dev/null && pass "hangs: the container is removed" || bad "calls: $(grep docker "$FAKE_LOG")"
for bt in 0 -1 abc 1.5 ""; do
  RELEASE_SMOKE_REFUSAL_TIMEOUT="$bt" run robotelos/robotelos 1.2.3 "$commit"
  if [ -z "$bt" ]; then
    check "empty RELEASE_SMOKE_REFUSAL_TIMEOUT uses the default" 0 "$code" "$out"
  else
    check "RELEASE_SMOKE_REFUSAL_TIMEOUT='$bt' refused" 1 "$code" "$out" "RELEASE_SMOKE_REFUSAL_TIMEOUT"
    [ ! -s "$FAKE_LOG" ] && pass "timeout '$bt': no call" || bad "call with timeout '$bt'"
  fi
done
reset_fakes

# --- Platforms ---
for p in "linux/amd64" "linux/arm64" "linux/arm64/v8 darwin/amd64" "linux/amd64-x linux/arm64"; do
  FAKE_PLATFORMS="$p" run robotelos/robotelos 1.2.3 "$commit"
  check "platforms '$p' fail" 1 "$code" "$out" "platform"
done
FAKE_PLATFORMS="linux/arm64 linux/amd64" run robotelos/robotelos 1.2.3 "$commit"
check "both platforms in any order pass" 0 "$code" "$out"

# --- The SBOM attestations of both platform digests of each image ---
for img in $images; do
  ref="$(grep "/$img@" <<<"$good_digests")"
  repo="${ref%@*}"
  c="${ref##*@sha256:}"
  c="${c:0:1}"
  for l in a b; do
    pd="sha256:$(printf "%063d" 0 | tr 0 "$l")$c"
    has "docker buildx imagetools inspect $ref --format {{json .Manifest}}" || bad "no JSON inspect of $img"
    has "cosign verify-attestation --type spdxjson --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp $id_regexp $repo@$pd" && pass "sbom: verify-attestation $img $pd" || bad "calls: $(grep verify-attestation "$FAKE_LOG" | grep "$img")"
  done
done
[ "$(count "^cosign verify-attestation")" = 14 ] && pass "sbom: 14 verify-attestation calls" || bad "calls: $(count "^cosign verify-attestation")"
reset_fakes
release 1.2.3 true
for mode in wrongsubject nospdx nopackages nopackagesfield emptyout; do
  FAKE_ATT_MODE="$mode" run robotelos/robotelos 1.2.3 "$commit"
  case "$mode" in
    wrongsubject) want="subject" ;;
    nospdx) want="spdxVersion" ;;
    nopackages | nopackagesfield) want="packages" ;;
    emptyout) want="no attestation" ;;
  esac
  check "SBOM attestation $mode: fails" 1 "$code" "$out" "$want"
done
FAKE_MANIFEST_MODE=noarm run robotelos/robotelos 1.2.3 "$commit"
check "no linux/arm64 entry in the index JSON: fails" 1 "$code" "$out" "linux/arm64"
reset_fakes

# --- Inputs: nothing is called before they are valid ---
for g in "" false yes True 1; do
  GUARD="$g" run robotelos/robotelos 1.2.3 "$commit"
  check "RELEASE_TOKEN_CAN_WRITE='$g' refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"
  [ ! -s "$FAKE_LOG" ] && pass "guard '$g': no call" || bad "call with guard '$g'"
done
out="$(env -u GH_TOKEN PATH="$fakebin:$PATH" RELEASE_TOKEN_CAN_WRITE=true IMAGE_DIGESTS="$good_digests" bash "$script" robotelos/robotelos 1.2.3 "$commit" 2>&1)"
check "missing GH_TOKEN refused" 1 $? "$out" "GH_TOKEN"
out="$(env -u IMAGE_DIGESTS PATH="$fakebin:$PATH" GH_TOKEN=x RELEASE_TOKEN_CAN_WRITE=true bash "$script" robotelos/robotelos 1.2.3 "$commit" 2>&1)"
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
  DIGESTS="$d" run robotelos/robotelos 1.2.3 "$commit"
  check "bad IMAGE_DIGESTS case $n refused" 1 "$code" "$out" "IMAGE_DIGESTS"
  [ ! -s "$FAKE_LOG" ] && pass "bad digests $n: no call" || bad "call with bad digests $n"
done
for bv in latest v1.2.3 1.2 "1.2.3 " "1.2.3+meta" 01.2.3 ""; do
  run robotelos/robotelos "$bv" "$commit"
  check "bad version '$bv' refused" 1 "$code" "$out" "release-smoke: FAIL"
  [ ! -s "$FAKE_LOG" ] && pass "bad version '$bv': no call" || bad "call for version '$bv'"
done
for bc in abc "${commit:0:39}" "${commit^^}" "${commit}0" ""; do
  run robotelos/robotelos 1.2.3 "$bc"
  check "bad commit '$bc' refused" 1 "$code" "$out" "release-smoke: FAIL"
  [ ! -s "$FAKE_LOG" ] && pass "bad commit: no call" || bad "call for commit '$bc'"
done
run robotelos 1.2.3 "$commit"
check "bad repo refused" 1 "$code" "$out" "release-smoke: FAIL"
run
check "no arguments refused" 1 "$code" "$out" "usage"

# --- A pre-release version works the same way ---
reset_fakes
FAKE_VERSION=1.3.0-rc.1 FAKE_CLI_OUT="robotelos 1.3.0-rc.1 (commit 0123456, built 2026-12-03T00:00:00Z, go1.26.0)" release 1.3.0-rc.1 true
FAKE_VERSION=1.3.0-rc.1 FAKE_CLI_OUT="robotelos 1.3.0-rc.1 (commit 0123456, built 2026-12-03T00:00:00Z, go1.26.0)" run robotelos/robotelos 1.3.0-rc.1 "$commit"
check "pre-release version: succeeds" 0 "$code" "$out"
exit "$fail"
