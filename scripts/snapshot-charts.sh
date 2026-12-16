#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Packages the two Helm charts with the snapshot version and, with PUSH=true, pushes them to
# oci://ghcr.io/robotelos/charts (plan R5.5). Stdout holds one ghcr.io/robotelos/charts/<chart>@<digest> line per chart
# (for cosign); messages go to stderr.
#
# Environment: VERSION and TREE_STATE (scripts/release-env.sh snapshot), PUSH (true or false, default false),
# GITHUB_REF (a push needs refs/heads/main), CHARTS_OUT (directory for the packages; default: a temporary directory).
# Acts only when VERSION contains + AND TREE_STATE is clean; otherwise prints "not a snapshot: nothing to publish" and
# exits 0. Refuses a version without a pre-release part (a release version is never published by the snapshot path).
# Verified: `helm push` stores a version with + under the tag with _ (snapshot run 47394107627 on GHCR, and the CI job
# chart-registry on every pull request, scripts/chart-registry-check.sh). The digest is read from the "Digest:" line of
# the push output; the script prints the "Pushed:" line.
# Tested by scripts/snapshot-charts_test.sh (make release-scripts-test) with a fake helm.
set -uo pipefail

CHART_REGISTRY="oci://ghcr.io/robotelos/charts"
CHARTS="robotelos-control robotelos-data"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

fail() {
  echo "snapshot-charts: FAIL: $*" >&2
  exit 1
}
say() { echo "snapshot-charts: $*" >&2; }

main() {
  local push="${PUSH:-false}"
  case "$push" in
    true | false) ;;
    *) fail "PUSH must be true or false, got '$push'" ;;
  esac
  [ -n "${VERSION:-}" ] || fail "VERSION is not set (eval \"\$(bash scripts/release-env.sh snapshot)\")"
  if [[ "$VERSION" != *+* ]] || [ "${TREE_STATE:-}" != clean ]; then
    say "not a snapshot: nothing to publish (VERSION=$VERSION TREE_STATE=${TREE_STATE:-})"
    return 0
  fi
  [[ "${VERSION%%+*}" == *-* ]] || fail "VERSION $VERSION has no pre-release part: a release version is never published by the snapshot path"
  if [ "$push" = true ] && [ "${GITHUB_REF:-}" != refs/heads/main ]; then
    fail "a push needs GITHUB_REF=refs/heads/main, got '${GITHUB_REF:-}': no publishing from a branch"
  fi
  local outdir="${CHARTS_OUT:-}"
  if [ -z "$outdir" ]; then
    outdir="$(mktemp -d)" || fail "cannot make a temporary directory"
  fi
  mkdir -p "$outdir" || fail "cannot make $outdir"

  local c pkg res digest lines=""
  for c in $CHARTS; do
    helm package "$root/deploy/helm/$c" --version "$VERSION" --app-version "$VERSION" --destination "$outdir" >&2 || fail "helm package $c"
    pkg="$outdir/$c-$VERSION.tgz"
    if [ "$push" != true ]; then
      say "would: helm push $pkg $CHART_REGISTRY"
      continue
    fi
    res="$(helm push "$pkg" "$CHART_REGISTRY" 2>&1)" || fail "helm push $c: $res"
    printf '%s\n' "$res" >&2
    digest="$(sed -n 's/^Digest:[[:space:]]*\(sha256:[0-9a-f]\{64\}\)[[:space:]]*$/\1/p' <<<"${res//$'\r'/}" | head -1)"
    [ -n "$digest" ] || fail "no digest in the helm push output of $c"
    lines+="${CHART_REGISTRY#oci://}/$c@$digest"$'\n'
  done
  printf '%s' "$lines"
}

main "$@"
