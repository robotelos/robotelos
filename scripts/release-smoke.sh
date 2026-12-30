#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The smoke test of a release (ADR 0037 decisions 19 and 21, plan R6): it checks the DRAFT release v<version> and the seven
# images by digest before anything is published. READ-ONLY: it never writes to GitHub or to a registry. The first
# failure ends the run with a non-zero status and a message that names the check.
#
# Usage: release-smoke.sh <owner/repo> <version> <commit>
# Environment: GH_TOKEN, RELEASE_TOKEN_CAN_WRITE=true (drafts are listed only to a token with push access; the same
# statement the other release scripts need), IMAGE_DIGESTS = the exact output of scripts/release-digests.sh (seven lines
# ghcr.io/robotelos/<image>@sha256:<64 hex>), optional RELEASE_SMOKE_REFUSAL_TIMEOUT (seconds, default 60, a positive
# integer). gh, cosign, docker, tar, sha256sum and timeout are called by name.
#
# Checks:
#   1. the draft release holds the 24 archives (robotelos_, robotelos-server_, robotelos-load_ and robotelos-tools_ for
#      linux, darwin, windows on amd64 and arm64), one .sbom.json per archive, checksums.txt, checksums.txt.sigstore.json
#      the installers install.sh and install.ps1, and the charts robotelos-{control,data}-<version>.tgz: 54 assets (the
#      charts are not in checksums.txt; their provenance is verified and each renders with helm template)
#   2. the assets are downloaded into a fresh temporary directory (removed on exit; each by asset id, because a draft has
#      no tag URL) and `sha256sum -c checksums.txt` passes
#   3. cosign verify-blob --bundle of checksums.txt; cosign verify of each image digest; both with the identity of the
#      release workflow at refs/heads/main or refs/tags/v* (ADR decision 2)
#   4. gh attestation verify of the linux_amd64 CLI and tools archives and of each image (oci://<digest>). The archives
#      are attested through checksums.txt (release.yml, subject-checksums), so every archive it lists is covered.
#   5. `robotelos version` of the extracted linux_amd64 CLI, `--version` of robotelos-arc, robotelos-chat and robotelos-mcpmock
#      of the extracted linux_amd64 tools archive (a missing tool fails), and `docker run --rm <digest> --version` of
#      each image print exactly the prefix `<name> <version> (commit <first 7 of the commit>, built `. A dirty build
#      prints `dirty, ` there (internal/version/version.go) and fails. <name> is the binary name, for an image the
#      image name.
#   5b. the mock image refuses to start unauthenticated off loopback: run with ROBOTELOS_MCPMOCK_ADDR=0.0.0.0:3030 and
#      ROBOTELOS_MCPMOCK_AUTH=none it must exit non-zero within RELEASE_SMOKE_REFUSAL_TIMEOUT seconds and print the text of
#      mcpmock/app/config.go (checkAuth). A run that does not end in time is a failure: a regressed guard would
#      start the server and never return. The container then is removed by name.
#   6. docker buildx imagetools inspect lists linux/amd64 and linux/arm64 for each image
#   7. SBOM attestations: the platform digests of each image come from `docker buildx imagetools inspect <ref> --format
#      '{{json .Manifest}}'` (parsed with jq; only linux/amd64 and linux/arm64 entries count, any other entry is ignored;
#      exactly one of each). For each of the 14 platform digests `cosign verify-attestation --type spdxjson` with the
#      same issuer and identity as above must print in-toto statements (JSON lines with a base64 `payload`) whose subject
#      digest equals that platform digest, with `predicate.spdxVersion` and at least one entry in `predicate.packages`.
#      jq and base64 are called by name; without jq the script fails (no other JSON parser is used).
# UNVERIFIED until a real run: the asset download through the API, the SBOM names (GoReleaser default
# <archive>.sbom.json), the Platform lines of imagetools inspect, the JSON of `{{json .Manifest}}`, the output shape of
# cosign verify-attestation, and every cosign and attestation argument.
# Tested by scripts/release-smoke_test.sh (make release-scripts-test).
set -uo pipefail

IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
OIDC_ISSUER="https://token.actions.githubusercontent.com"
IDENTITY_REGEXP='^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'
ATTEST_REPO="robotelos/robotelos"
ATTEST_SIGNER="robotelos/robotelos/.github/workflows/release.yml"
PLATFORM_FILTER='.manifests[]? | select(.platform.os == "linux" and (.platform.architecture == "amd64" or .platform.architecture == "arm64")) | "\(.platform.architecture) \(.digest)"'
# The binaries of the tools archive.
TOOLS="robotelos-arc robotelos-chat robotelos-mcpmock"
# The Helm charts of a release (issue 659) and the arguments that make each render (scripts/chart-registry-check.sh).
CHARTS="robotelos-control robotelos-data"
chart_render_args() {
  case "$1" in
    robotelos-control) echo --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" --set fleets[0].name=nonprod --set fleets[0].class=nonprod --set fleets[0].credentialHash=00 ;;
    robotelos-data) echo --namespace robotelos-data --set controlPlane.address=172.18.0.2:30443 ;;
  esac
}
# The text mcpmock/app/config.go (checkAuth) logs when AUTH is none off loopback.
MOCK_REFUSAL_TEXT="ROBOTELOS_MCPMOCK_AUTH is none, which is accepted only on a loopback address"
# The same pattern as scripts/release-preflight.sh: the version is checked before any command uses it.
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

fail() {
  echo "release-smoke: FAIL: $*" >&2
  exit 1
}

declare -A DIGEST_REF=()

# parse_digests TEXT: exactly seven distinct known images, each ghcr.io/robotelos/<image>@sha256:<64 lowercase hex>.
parse_digests() {
  local line img n=0 known k
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    [[ "$line" =~ ^$IMAGE_REGISTRY/([a-z0-9-]+)@sha256:[0-9a-f]{64}$ ]] || fail "IMAGE_DIGESTS: '$line' is not $IMAGE_REGISTRY/<image>@sha256:<64 hex>"
    img="${BASH_REMATCH[1]}"
    known=0
    for k in $IMAGES; do [ "$k" = "$img" ] && known=1; done
    [ "$known" = 1 ] || fail "IMAGE_DIGESTS: '$img' is not one of the seven release images"
    [ -z "${DIGEST_REF[$img]:-}" ] || fail "IMAGE_DIGESTS: image '$img' appears twice"
    DIGEST_REF[$img]="$line"
    n=$((n + 1))
  done <<<"$1"
  [ "$n" -eq 7 ] || fail "IMAGE_DIGESTS holds $n images, want exactly seven"
}

# expect_line WHAT OUTPUT NAME VERSION COMMIT7: OUTPUT is one line that starts with the exact release prefix.
expect_line() {
  local what="$1" got="$2" name="$3" version="$4" c7="$5" prefix
  got="${got//$'\r'/}"
  got="${got%$'\n'}"
  prefix="$name $version (commit $c7, built "
  [[ "$got" != *$'\n'* ]] || fail "$what printed more than one line: '$got'"
  [[ "$got" == "$prefix"* ]] || fail "$what printed '$got', want it to start with '$prefix' (a dirty build prints 'dirty, ' there)"
}

main() {
  [ $# -eq 3 ] || fail "usage: release-smoke.sh <owner/repo> <version> <commit>"
  local repo="$1" version="$2" commit="$3" tag="v$2" c7 filter listing line kind id name
  [ "${RELEASE_TOKEN_CAN_WRITE:-}" = true ] || fail "RELEASE_TOKEN_CAN_WRITE is not 'true': drafts are listed only to a token with push access, so the smoke test refuses to run without that statement"
  [ -n "${GH_TOKEN:-}" ] || fail "GH_TOKEN is not set"
  [ -n "${IMAGE_DIGESTS:-}" ] || fail "IMAGE_DIGESTS is not set (the output of scripts/release-digests.sh)"
  [[ "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || fail "'$repo' is not <owner>/<repo>"
  case "$version" in
    v*) fail "give the version without the leading v: '$version'" ;;
  esac
  [[ "$version" =~ $semver_re ]] || fail "'$version' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the commit must be a full 40-character lowercase sha, got '$commit'"
  local refusal_timeout="${RELEASE_SMOKE_REFUSAL_TIMEOUT:-60}"
  [[ "$refusal_timeout" =~ ^[1-9][0-9]{0,3}$ ]] || fail "RELEASE_SMOKE_REFUSAL_TIMEOUT must be a whole number of seconds from 1 to 9999, got '$refusal_timeout'"
  parse_digests "$IMAGE_DIGESTS"
  c7="${commit:0:7}"

  # --- 1. the draft and its assets ---
  # The version matches the pattern above, so it holds no quote or backslash and is safe inside the filter.
  filter='.[] | select(.tag_name == "'"$tag"'" and .draft == true) | ("release \(.id)", (.assets[]? | "asset \(.id) \(.name)"))'
  listing="$(gh api --paginate "repos/$repo/releases" --jq "$filter" 2>&1)" ||
    fail "cannot list the GitHub releases of $repo (gh api failed): $listing"
  local releases=0
  declare -A asset_id=()
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    read -r kind id name <<<"$line"
    case "$kind" in
      release) releases=$((releases + 1)) ;;
      asset) asset_id[$name]="$id" ;;
      *) fail "unexpected line in the release listing: '$line'" ;;
    esac
  done <<<"$listing"
  [ "$releases" -ge 1 ] || fail "no DRAFT release for $tag in $repo (a published release is not smoke-tested here)"
  [ "$releases" -eq 1 ] || fail "found $releases draft releases for $tag in $repo, want exactly one"

  local -a required=()
  local os arch ext base a
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      ext=tar.gz
      [ "$os" = windows ] && ext=zip
      for base in robotelos robotelos-server robotelos-load robotelos-tools; do
        a="${base}_${version}_${os}_${arch}.$ext"
        required+=("$a" "$a.sbom.json")
      done
    done
  done
  required+=(checksums.txt checksums.txt.sigstore.json install.sh install.ps1)
  # The two Helm charts (issue 659): attached, attested by path, not in checksums.txt. 54 assets in all.
  local ch
  for ch in $CHARTS; do required+=("$ch-$version.tgz"); done
  for a in "${required[@]}"; do
    [ -n "${asset_id[$a]:-}" ] || fail "the draft release $tag has no asset '$a'"
    [[ "${asset_id[$a]}" =~ ^[0-9]+$ ]] || fail "asset '$a' has an unexpected id '${asset_id[$a]}'"
  done
  echo "release-smoke: ok: the draft $tag holds all ${#required[@]} expected assets"

  # --- 2. download and checksums ---
  local dir
  dir="$(mktemp -d)" || fail "cannot create a temporary directory"
  # shellcheck disable=SC2064 # $dir is fixed now
  trap "rm -rf '$dir'" EXIT
  for a in "${required[@]}"; do
    gh api -H "Accept: application/octet-stream" "repos/$repo/releases/assets/${asset_id[$a]}" >"$dir/$a" || fail "cannot download the asset '$a' of $tag"
  done
  cd "$dir" || fail "cannot enter $dir"
  for a in "${required[@]}"; do
    case "$a" in
      *.sbom.json | checksums.txt | checksums.txt.sigstore.json) ;; # the installers are checked like the archives
      robotelos-control-*.tgz | robotelos-data-*.tgz) ;; # the charts: provenance below, sha256 in the job promote
      *) awk -v n="$a" '$2 == n { found = 1 } END { exit !found }' checksums.txt || fail "checksums.txt does not list the archive '$a'" ;;
    esac
  done
  sha256sum -c checksums.txt || fail "sha256sum -c checksums.txt failed"
  echo "release-smoke: ok: checksums"

  # --- 3. signatures ---
  cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$IDENTITY_REGEXP" checksums.txt ||
    fail "cosign verify-blob of checksums.txt failed"
  local img ref
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    cosign verify --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$IDENTITY_REGEXP" "$ref" || fail "cosign verify of $ref failed"
  done
  echo "release-smoke: ok: signatures"

  # --- 4. build provenance ---
  local cli="robotelos_${version}_linux_amd64.tar.gz"
  local tools="robotelos-tools_${version}_linux_amd64.tar.gz"
  gh attestation verify "$dir/$cli" --repo "$ATTEST_REPO" --signer-workflow "$ATTEST_SIGNER" || fail "gh attestation verify of $cli failed"
  gh attestation verify "$dir/$tools" --repo "$ATTEST_REPO" --signer-workflow "$ATTEST_SIGNER" || fail "gh attestation verify of $tools failed"
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    gh attestation verify "oci://$ref" --repo "$ATTEST_REPO" --signer-workflow "$ATTEST_SIGNER" || fail "gh attestation verify of $ref failed"
  done
  for ch in $CHARTS; do
    gh attestation verify "$dir/$ch-$version.tgz" --repo "$ATTEST_REPO" --signer-workflow "$ATTEST_SIGNER" || fail "gh attestation verify of $ch-$version.tgz failed"
    # shellcheck disable=SC2046 # the arguments of scripts/chart-registry-check.sh (render_args)
    helm template "$ch" "$dir/$ch-$version.tgz" $(chart_render_args "$ch") >/dev/null || fail "helm template of the attached $ch-$version.tgz failed"
  done
  echo "release-smoke: ok: attestations"

  # --- 5. the binaries report this release ---
  local out
  mkdir "$dir/cli" || fail "cannot create $dir/cli"
  tar -xzf "$dir/$cli" -C "$dir/cli" || fail "cannot extract $cli"
  out="$("$dir/cli/robotelos" version 2>&1)" || fail "'robotelos version' of $cli failed: $out"
  expect_line "'robotelos version' of $cli" "$out" robotelos "$version" "$c7"
  local t
  mkdir "$dir/tools" || fail "cannot create $dir/tools"
  tar -xzf "$dir/$tools" -C "$dir/tools" || fail "cannot extract $tools"
  for t in $TOOLS; do
    [ -f "$dir/tools/$t" ] || fail "$tools holds no $t"
    out="$("$dir/tools/$t" --version 2>&1)" || fail "'$t --version' of $tools failed: $out"
    expect_line "'$t --version' of $tools" "$out" "$t" "$version" "$c7"
  done
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    out="$(docker run --rm "$ref" --version 2>&1)" || fail "docker run $ref --version failed: $out"
    expect_line "$img ($ref) --version" "$out" "$img" "$version" "$c7"
  done
  echo "release-smoke: ok: version lines"

  # --- 5b. the mock image refuses to start unauthenticated off loopback ---
  local mock="${DIGEST_REF[robotelos-mcpmock]}" cname="release-smoke-mcpmock-$$" code
  out="$(timeout -k 10 "$refusal_timeout" docker run --rm --name "$cname" -e ROBOTELOS_MCPMOCK_ADDR=0.0.0.0:3030 -e ROBOTELOS_MCPMOCK_AUTH=none "$mock" 2>&1)"
  code=$?
  if [ "$code" -eq 124 ] || [ "$code" -eq 137 ]; then
    docker rm -f "$cname" >/dev/null 2>&1 || true
    fail "$mock with ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0 did not exit within ${refusal_timeout}s: the guard against an unauthenticated server off loopback may be gone. Output: $out"
  fi
  [ "$code" -ne 0 ] || fail "$mock started with ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0 (exit 0); it must refuse. Output: $out"
  [[ "$out" == *"$MOCK_REFUSAL_TEXT"* ]] || fail "$mock exited $code with ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0 but without '$MOCK_REFUSAL_TEXT' (the refusal of an unauthenticated server off loopback). Output: $out"
  echo "release-smoke: ok: the mock image refuses to start unauthenticated off loopback"

  # --- 6. platforms ---
  local p
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    out="$(docker buildx imagetools inspect "$ref" 2>&1)" || fail "docker buildx imagetools inspect $ref failed: $out"
    out="${out//$'\r'/}"
    for p in linux/amd64 linux/arm64; do
      grep -Eq "^[[:space:]]*Platform:[[:space:]]+$p[[:space:]]*\$" <<<"$out" || fail "$ref does not list the platform $p"
    done
  done
  echo "release-smoke: ok: platforms"

  # --- 7. SBOM attestations of each platform digest ---
  command -v jq >/dev/null 2>&1 || fail "jq is not on PATH (it reads the manifest list and the attestations)"
  local listing2 arch pd hex stmt payload n
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    out="$(docker buildx imagetools inspect "$ref" --format '{{json .Manifest}}' 2>&1)" || fail "docker buildx imagetools inspect $ref --format failed: $out"
    listing2="$(jq -r "$PLATFORM_FILTER" <<<"$out" 2>&1)" || fail "cannot read the manifest list of $ref: $listing2"
    for arch in amd64 arm64; do
      pd="$(awk -v a="$arch" '$1 == a { print $2; n++ } END { if (n != 1) exit 1 }' <<<"${listing2//$'\r'/}")" || fail "$ref does not list exactly one linux/$arch manifest"
      [[ "$pd" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "$ref lists a linux/$arch manifest with the digest '$pd'"
      hex="${pd#sha256:}"
      out="$(cosign verify-attestation --type spdxjson --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$IDENTITY_REGEXP" "${ref%@*}@$pd")" ||
        fail "cosign verify-attestation of ${ref%@*}@$pd (linux/$arch) failed"
      n=0
      while IFS= read -r line; do
        line="${line%$'\r'}"
        [ -n "$line" ] || continue
        n=$((n + 1))
        payload="$(jq -r '.payload // empty' <<<"$line" 2>/dev/null)" && [ -n "$payload" ] || fail "an attestation of $img linux/$arch has no payload"
        stmt="$(base64 -d <<<"$payload" 2>/dev/null)" || fail "the payload of an attestation of $img linux/$arch is not base64"
        jq -e --arg d "$hex" '[.subject[]?.digest.sha256] | index($d) != null' <<<"$stmt" >/dev/null 2>&1 ||
          fail "the in-toto subject of the SBOM attestation of $img linux/$arch is not $pd"
        jq -e '(.predicate.spdxVersion | type) == "string" and (.predicate.spdxVersion | length) > 0' <<<"$stmt" >/dev/null 2>&1 ||
          fail "the SBOM attestation of $img linux/$arch has no predicate.spdxVersion"
        jq -e '(.predicate.packages | type) == "array" and (.predicate.packages | length) > 0' <<<"$stmt" >/dev/null 2>&1 ||
          fail "the SBOM attestation of $img linux/$arch has no entry in predicate.packages"
      done <<<"$out"
      [ "$n" -ge 1 ] || fail "no attestation printed for $img linux/$arch ($pd)"
    done
  done
  echo "release-smoke: ok: SBOM attestations"
  echo "release-smoke: PASS: $tag"
}

main "$@"
