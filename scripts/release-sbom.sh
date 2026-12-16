#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Attaches an SPDX SBOM to each platform image of the seven release images as a signed in-toto attestation (ADR 0037, plan
# R5.15). It writes ONLY the attestations (cosign attest); it never pushes or retags an image.
#
# Usage: release-sbom.sh
# Environment: IMAGE_DIGESTS = the exact output of scripts/release-digests.sh (seven lines
# ghcr.io/robotelos/<image>@sha256:<64 hex>, seven distinct known images). docker, syft, cosign and jq are called by name;
# cosign needs the keyless identity of the release workflow (id-token) and the registry login.
#
# For each image the platform manifests of the index are listed with
#   docker buildx imagetools inspect <image>@<index-digest> --format '{{json .Manifest}}'
# (the JSON of the index, parsed with jq; --raw was not chosen because it needs no template but gives the same JSON and
# is less documented for this use). Only entries with os linux and architecture amd64 or arm64 count; any other entry
# (such as the unknown/unknown attestation manifests) is ignored. Exactly one entry of each must be present, else the
# script fails before it scans anything: all seven images are resolved first, then written.
# For each of the two platform digests, in the order amd64, arm64:
#   syft scan registry:<image>@<platform-digest> --platform linux/<arch> -o spdx-json=<file>
#   cosign attest --yes --type spdxjson --predicate <file> <image>@<platform-digest>
# 14 syft and 14 cosign calls. The first failure ends the run (a failed scan is never attested). The files are in a
# temporary directory that is removed on exit.
# UNVERIFIED until a real run: the JSON shape of `{{json .Manifest}}`, the syft and cosign arguments, and that the
# attestation of a platform digest is what scripts/release-smoke.sh finds with verify-attestation.
# Tested by scripts/release-sbom_test.sh (make release-scripts-test).
set -uo pipefail

IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
PLATFORM_FILTER='.manifests[]? | select(.platform.os == "linux" and (.platform.architecture == "amd64" or .platform.architecture == "arm64")) | "\(.platform.architecture) \(.digest)"'

fail() {
  echo "release-sbom: FAIL: $*" >&2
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

# resolve_platforms IMAGE REF: sets PLATFORM_DIGEST[IMAGE/amd64] and [IMAGE/arm64].
declare -A PLATFORM_DIGEST=()
resolve_platforms() {
  local img="$1" ref="$2" json listing arch digest n_amd=0 n_arm=0
  json="$(docker buildx imagetools inspect "$ref" --format '{{json .Manifest}}' 2>&1)" || fail "docker buildx imagetools inspect $ref failed: $json"
  listing="$(jq -r "$PLATFORM_FILTER" <<<"$json" 2>&1)" || fail "cannot read the manifest list of $ref: $listing"
  while read -r arch digest; do
    [ -n "$arch" ] || continue
    [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "$ref lists a $arch manifest with the digest '$digest'"
    case "$arch" in
      amd64) n_amd=$((n_amd + 1)) ;;
      arm64) n_arm=$((n_arm + 1)) ;;
    esac
    PLATFORM_DIGEST["$img/$arch"]="$digest"
  done <<<"${listing//$'\r'/}"
  [ "$n_amd" -eq 1 ] || fail "$ref lists $n_amd linux/amd64 manifests, want exactly one"
  [ "$n_arm" -eq 1 ] || fail "$ref lists $n_arm linux/arm64 manifests, want exactly one"
}

main() {
  [ $# -eq 0 ] || fail "usage: release-sbom.sh (no arguments; IMAGE_DIGESTS in the environment)"
  [ -n "${IMAGE_DIGESTS:-}" ] || fail "IMAGE_DIGESTS is not set (the output of scripts/release-digests.sh)"
  parse_digests "$IMAGE_DIGESTS"
  command -v jq >/dev/null 2>&1 || fail "jq is not on PATH (it reads the manifest list of an image)"

  local img ref arch pd file dir
  for img in $IMAGES; do
    resolve_platforms "$img" "${DIGEST_REF[$img]}"
  done

  dir="$(mktemp -d)" || fail "cannot create a temporary directory"
  # shellcheck disable=SC2064 # $dir is fixed now
  trap "rm -rf '$dir'" EXIT
  for img in $IMAGES; do
    ref="${DIGEST_REF[$img]}"
    for arch in amd64 arm64; do
      pd="${PLATFORM_DIGEST[$img/$arch]}"
      file="$dir/$img-$arch.spdx.json"
      syft scan "registry:${ref%@*}@$pd" --platform "linux/$arch" -o "spdx-json=$file" || fail "syft scan of ${ref%@*}@$pd (linux/$arch) failed"
      cosign attest --yes --type spdxjson --predicate "$file" "${ref%@*}@$pd" || fail "cosign attest of ${ref%@*}@$pd (linux/$arch) failed"
      echo "release-sbom: ok: $img linux/$arch $pd"
    done
  done
  echo "release-sbom: PASS: 14 SBOM attestations"
}

main "$@"
