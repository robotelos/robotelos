#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The two Helm charts of a RELEASE (issue 659; ADR 0037 decisions 8, 11 and 18). The snapshot path stays
# scripts/snapshot-charts.sh. Every step fails closed. Three modes:
#
#   package <version>                 release job, after the tag exists. The version comes from
#                                     `release-env.sh release <version>` (it needs the tag v<version> on HEAD) and must
#                                     equal <version> with TREE_STATE=clean. CHARTS_OUT must be an absolute directory
#                                     OUTSIDE the repository that is missing or empty: each chart is packaged exactly
#                                     once there. Stdout: one `<chart>=<sha256 hex>` line per chart. Nothing is pushed.
#   publish <owner/repo> <version>    promote job, while the release is a DRAFT. For each chart first: download the
#                                     attached <chart>-<version>.tgz, compare its sha256 with CHART_SHA256S and run
#                                     `gh attestation verify` (release.yml identity). Only then, per chart: when the
#                                     version already exists in the registry (only a clear "not found" means absent),
#                                     pull it and compare the bytes: identical skips the push, different fails.
#                                     Otherwise push exactly the attached file. Then cosign sign by @sha256, cosign
#                                     verify by @sha256, and pull by @sha256 and compare with the attached file.
#   verify <owner/repo> <version>     promote job, when the release is already PUBLISHED (a re-run): the same download
#                                     and checks, then the registry must hold identical bytes and a verifying signature;
#                                     nothing is pushed or signed.
#
# Environment: CHARTS_OUT (package), RELEASE_ENV (default: bash scripts/release-env.sh), and for publish and verify
# GH_TOKEN, RELEASE_TOKEN_CAN_WRITE=true and CHART_SHA256S (the two `<chart>=<hex>` lines of the package step, passed as
# a job output). A re-run is safe: a partial push (the first chart pushed, the second failed) skips the identical first
# chart and signs it again (cosign adds a signature; a duplicate is harmless).
# UNVERIFIED until the first real run: `docker buildx imagetools inspect` of a chart manifest, `helm pull` by @sha256
# on GHCR, the cosign arguments for a chart by digest, `gh release download` of a draft asset.
# Tested by scripts/release-charts_test.sh (make release-scripts-test) with fakes.
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
# shellcheck source=scripts/release-registry-lib.sh
source "$root/scripts/release-registry-lib.sh"

RELEASE_ENV="${RELEASE_ENV:-bash $root/scripts/release-env.sh}"
CHART_REGISTRY="ghcr.io/robotelos/charts"
CHARTS="robotelos-control robotelos-data"
OIDC_ISSUER="https://token.actions.githubusercontent.com"
IDENTITY_REGEXP='^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'
ATTEST_REPO="robotelos/robotelos"
ATTEST_SIGNER="robotelos/robotelos/.github/workflows/release.yml"
# The same pattern as scripts/release-preflight.sh: no leading v, no build metadata.
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9][0-9]*|[0-9]*[a-zA-Z-][0-9a-zA-Z-]*))*))?$'

fail() {
  echo "release-charts: FAIL: $*" >&2
  exit 1
}
say() { echo "release-charts: $*" >&2; }

check_version() {
  [[ "$1" =~ $semver_re ]] || fail "'$1' is not Semantic Versioning (<major>.<minor>.<patch>[-<pre-release>], no leading v, no build metadata)"
}

mode_package() {
  local version="$1" out="${CHARTS_OUT:-}" parent env c pkg
  check_version "$version"
  [ -n "$out" ] || fail "CHARTS_OUT is not set (an absolute directory outside the repository)"
  [[ "$out" == /* ]] || fail "CHARTS_OUT must be absolute, got '$out'"
  parent="$(cd "$(dirname "$out")" 2>/dev/null && pwd -P)" || fail "the parent of CHARTS_OUT ($out) does not exist"
  case "$parent/$(basename "$out")/" in
    "$root/"*) fail "CHARTS_OUT ($out) must be outside the repository ($root)" ;;
  esac
  if [ -e "$out" ]; then
    [ -d "$out" ] || fail "CHARTS_OUT ($out) is not a directory"
    [ -z "$(ls -A "$out")" ] || fail "CHARTS_OUT ($out) is not empty: each chart is packaged exactly once"
  fi
  # shellcheck disable=SC2086 # RELEASE_ENV is a command with arguments
  env="$($RELEASE_ENV release "$version")" || fail "release-env.sh release $version failed (the tag v$version must point at HEAD and the tree must be clean)"
  local VERSION="" TREE_STATE=""
  eval "$env"
  [ "$VERSION" = "$version" ] || fail "release-env.sh gave VERSION '$VERSION', want exactly $version"
  [ "$TREE_STATE" = clean ] || fail "release-env.sh gave TREE_STATE '$TREE_STATE', want clean"
  mkdir -p "$out" || fail "cannot make $out"
  for c in $CHARTS; do
    helm package "$root/deploy/helm/$c" --version "$version" --app-version "$version" --destination "$out" >&2 || fail "helm package $c"
    pkg="$out/$c-$version.tgz"
    [ -f "$pkg" ] || fail "helm package left no $pkg"
    echo "$c=$(sha256sum "$pkg" | cut -c1-64)"
  done
}

declare -A WANT_SHA=()

parse_shas() {
  local line c n=0 known k
  while IFS= read -r line; do
    line="${line%$'\r'}"
    [ -n "$line" ] || continue
    [[ "$line" =~ ^([a-z0-9-]+)=([0-9a-f]{64})$ ]] || fail "CHART_SHA256S: '$line' is not <chart>=<64 hex>"
    c="${BASH_REMATCH[1]}"
    known=0
    for k in $CHARTS; do [ "$k" = "$c" ] && known=1; done
    [ "$known" = 1 ] || fail "CHART_SHA256S: '$c' is not one of the release charts ($CHARTS)"
    [ -z "${WANT_SHA[$c]:-}" ] || fail "CHART_SHA256S: '$c' appears twice"
    WANT_SHA[$c]="${BASH_REMATCH[2]}"
    n=$((n + 1))
  done <<<"$1"
  [ "$n" -eq 2 ] || fail "CHART_SHA256S holds $n charts, want exactly two"
}

# digest_of OUTPUT: the sha256 digest of a "Digest:" line of helm push or pull.
digest_of() {
  sed -n 's/^Digest:[[:space:]]*\(sha256:[0-9a-f]\{64\}\)[[:space:]]*$/\1/p' <<<"${1//$'\r'/}" | head -1
}

# pull_compare SRC FILE DIR: pulls SRC (a reference with --version or @sha256) into the fresh DIR and compares it
# with FILE. Sets PULLED_DIGEST; returns 1 when the bytes differ (errors end the run). Extra helm arguments follow.
pull_compare() {
  local src="$1" file="$2" dir="$3" res got dig
  PULLED_DIGEST=""
  shift 3
  rm -rf "$dir"
  mkdir -p "$dir" || fail "cannot make $dir"
  res="$(helm pull "$src" "$@" --destination "$dir" 2>&1)" || fail "helm pull $src: $res"
  got="$(find "$dir" -maxdepth 1 -name '*.tgz' | head -1)"
  [ -n "$got" ] || fail "helm pull $src left no chart file"
  cmp -s "$got" "$file" || return 1
  dig="$(digest_of "$res")"
  [ -n "$dig" ] || fail "no digest in the helm pull output of $src"
  PULLED_DIGEST="$dig"
}

mode_promote() {
  local mode="$1" repo="$2" version="$3" tag="v$3" dir c file got rc res dig ref
  [ "${RELEASE_TOKEN_CAN_WRITE:-}" = true ] || fail "RELEASE_TOKEN_CAN_WRITE is not 'true': drafts are visible only to a token with push access"
  [ -n "${GH_TOKEN:-}" ] || fail "GH_TOKEN is not set"
  [[ "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || fail "'$repo' is not <owner>/<repo>"
  check_version "$version"
  [ -n "${CHART_SHA256S:-}" ] || fail "CHART_SHA256S is not set (the output of the package step of the release job)"
  parse_shas "$CHART_SHA256S"
  dir="$(mktemp -d)" || fail "cannot make a temporary directory"
  # shellcheck disable=SC2064 # $dir is fixed now
  trap "rm -rf '$dir'" EXIT

  # 1. Every attached chart is checked before anything is pushed.
  for c in $CHARTS; do
    file="$dir/$c-$version.tgz"
    gh release download "$tag" --repo "$repo" --pattern "$c-$version.tgz" --dir "$dir" >&2 || fail "cannot download $c-$version.tgz of $tag"
    [ -f "$file" ] || fail "the release $tag holds no $c-$version.tgz"
    got="$(sha256sum "$file" | cut -c1-64)"
    [ "$got" = "${WANT_SHA[$c]}" ] || fail "the sha256 of the attached $c-$version.tgz is $got, the release job packaged ${WANT_SHA[$c]}"
    gh attestation verify "$file" --repo "$ATTEST_REPO" --signer-workflow "$ATTEST_SIGNER" >&2 || fail "gh attestation verify of $c-$version.tgz failed"
    say "ok: $c-$version.tgz matches the release job and its provenance verifies"
  done

  # 2. Per chart: exists (identical or not), push, sign, verify, pull by digest.
  for c in $CHARTS; do
    file="$dir/$c-$version.tgz"
    ref="$CHART_REGISTRY/$c:$version"
    image_absent "$ref"
    rc=$?
    case "$rc" in
      1)
        pull_compare "oci://$CHART_REGISTRY/$c" "$file" "$dir/existing/$c" --version "$version" ||
          fail "the chart $ref already exists and differs from the attached $c-$version.tgz: a chart version is never overwritten"
        dig="$PULLED_DIGEST"
        say "ok: $ref already holds the attached chart ($dig): not pushed again"
        ;;
      0)
        [ "$mode" = publish ] || fail "the release $tag is published, but the chart $ref does not exist; see MAINTAINERS.md (recovery after a failed promote)"
        res="$(helm push "$file" "oci://$CHART_REGISTRY" 2>&1)" || fail "helm push $c: $res"
        printf '%s\n' "$res" >&2
        dig="$(digest_of "$res")"
        [ -n "$dig" ] || fail "no digest in the helm push output of $c"
        ;;
      *) fail "cannot tell whether the chart $ref exists (only a clear 'not found' counts as absent): $image_output" ;;
    esac
    if [ "$mode" = publish ]; then
      cosign sign --yes "$CHART_REGISTRY/$c@$dig" >&2 || fail "cosign sign of $CHART_REGISTRY/$c@$dig failed"
    fi
    cosign verify --certificate-oidc-issuer "$OIDC_ISSUER" --certificate-identity-regexp "$IDENTITY_REGEXP" "$CHART_REGISTRY/$c@$dig" >/dev/null ||
      fail "cosign verify of $CHART_REGISTRY/$c@$dig failed"
    pull_compare "oci://$CHART_REGISTRY/$c@$dig" "$file" "$dir/bydigest/$c" ||
      fail "the chart pulled by digest $CHART_REGISTRY/$c@$dig differs from the attached $c-$version.tgz"
    say "ok: $CHART_REGISTRY/$c@$dig is the attached chart, signed with the release identity"
    echo "$CHART_REGISTRY/$c@$dig"
  done
}

main() {
  case "${1:-}" in
    package)
      [ $# -eq 2 ] || fail "usage: release-charts.sh package <version>"
      mode_package "$2"
      ;;
    publish | verify)
      [ $# -eq 3 ] || fail "usage: release-charts.sh $1 <owner/repo> <version>"
      mode_promote "$1" "$2" "$3"
      ;;
    *) fail "usage: release-charts.sh package <version> | publish <owner/repo> <version> | verify <owner/repo> <version>" ;;
  esac
}

main "$@"
