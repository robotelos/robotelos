#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Round trip of the two Helm charts through a real OCI registry (plan R4.6, ADR 0037 decision 18): package with
# --version and --app-version, push, read the registry's tags, pull back with --version, then compare. Nothing goes to
# GHCR; the registry is a local container without credentials (CI job chart-registry).
#
# Checks: the registry holds the tag with + written as _ and no tag with +; the pulled chart is byte-identical to the
# packaged one; its version and appVersion equal VERSION; every robotelos image of its render has the tag VERSION with +
# written as -; and a chart the registry does not hold cannot be pulled.
# Environment: VERSION (a pre-release with a build part, 0.0.0-dev.17+31af28a), REGISTRY (host:port, default
# localhost:5000, plain HTTP), APP_VERSION (what is passed to --app-version; default VERSION; set it differently on
# purpose to see the comparison fail), CHARTS_OUT (work directory; default: a temporary directory).
# Tested by scripts/chart-registry-check_test.sh (make release-scripts-test) with a fake helm and curl.
set -uo pipefail

CHARTS="robotelos-control robotelos-data"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

fail() {
  echo "chart-registry-check: FAIL: $*" >&2
  exit 1
}
say() { echo "chart-registry-check: $*" >&2; }

# The arguments that make each chart render (the same as scripts/helm-check.sh).
render_args() {
  case "$1" in
    robotelos-control) echo --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" --set fleets[0].name=nonprod --set fleets[0].class=nonprod --set fleets[0].credentialHash=00 ;;
    robotelos-data) echo --namespace robotelos-data --set controlPlane.address=172.18.0.2:30443 ;;
  esac
}

main() {
  local version="${VERSION:-}" registry="${REGISTRY:-localhost:5000}"
  [ -n "$version" ] || fail "VERSION is not set"
  [[ "$version" == *+* ]] || fail "VERSION $version has no + build part: the + to _ rule is not exercised"
  [[ "${version%%+*}" == *-* ]] || fail "VERSION $version has no pre-release part"
  local app="${APP_VERSION:-$version}" tag="${version//+/_}" imgtag="${version//+/-}"
  local outdir="${CHARTS_OUT:-}"
  if [ -z "$outdir" ]; then
    outdir="$(mktemp -d)" || fail "cannot make a temporary directory"
  fi
  mkdir -p "$outdir/packaged" || fail "cannot make $outdir"
  helm version >&2 || fail "helm is not usable"

  local c pkg pulled tags got_version got_app args line img t
  for c in $CHARTS; do
    helm package "$root/deploy/helm/$c" --version "$version" --app-version "$app" --destination "$outdir/packaged" >&2 || fail "$c: helm package"
    pkg="$outdir/packaged/$c-$version.tgz"
    [ -f "$pkg" ] || fail "$c: helm package left no $pkg"
    helm push "$pkg" "oci://$registry/charts" --plain-http >&2 || fail "$c: helm push"

    tags="$(curl -fsS "http://$registry/v2/charts/$c/tags/list")" || fail "$c: cannot list the tags of the registry"
    grep -qF "\"$tag\"" <<<"$tags" || fail "$c: the registry holds no tag $tag (tags: $tags)"
    grep -qF "\"$version\"" <<<"$tags" && fail "$c: the registry holds a tag with + (tags: $tags)"

    # A fresh directory per chart: the packaged file must not satisfy the check.
    pulled="$outdir/pulled/$c"
    rm -rf "$pulled"
    mkdir -p "$pulled" || fail "cannot make $pulled"
    helm pull "oci://$registry/charts/$c" --version "$version" --destination "$pulled" --plain-http >&2 || fail "$c: helm pull --version $version"
    pulled="$(find "$pulled" -maxdepth 1 -name '*.tgz' | head -1)"
    [ -n "$pulled" ] || fail "$c: helm pull left no chart file"
    cmp -s "$pkg" "$pulled" || fail "$c: the pulled chart differs from the packaged chart"

    local meta
    meta="$(helm show chart "$pulled")" || fail "$c: helm show chart"
    got_version="$(sed -n 's/^version:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' <<<"$meta" | head -1)"
    got_app="$(sed -n 's/^appVersion:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' <<<"$meta" | head -1)"
    [ "$got_version" = "$version" ] || fail "$c: chart version is '$got_version', want $version"
    [ "$got_app" = "$version" ] || fail "$c: chart appVersion is '$got_app', want $version"

    # shellcheck disable=SC2046
    args="$(helm template "$c" "$pulled" $(render_args "$c"))" || fail "$c: helm template of the pulled chart"
    local owned=0
    while IFS= read -r line; do
      img="${line#*image:}"
      img="${img//[\" ]/}"
      case "$img" in
        ghcr.io/robotelos/*)
          owned=$((owned + 1))
          t="${img##*:}"
          [ "$t" = "$imgtag" ] || fail "$c: the image $img has not the tag $imgtag"
          ;;
      esac
    done < <(grep -E '^[[:space:]]*(- )?image:' <<<"$args")
    [ "$owned" -gt 0 ] || fail "$c: the render names no image of ghcr.io/robotelos"
    say "ok: $c $version round trip, tag $tag, images tagged $imgtag"
  done

  # An empty registry answer must not pass: a chart that was never pushed cannot be pulled.
  mkdir -p "$outdir/absent" || fail "cannot make $outdir/absent"
  if helm pull "oci://$registry/charts/robotelos-absent" --version "$version" --destination "$outdir/absent" --plain-http >/dev/null 2>&1; then
    fail "helm pull of a chart that was never pushed (robotelos-absent) succeeded"
  fi
  say "ok: a chart that was never pushed cannot be pulled"
}

main "$@"
