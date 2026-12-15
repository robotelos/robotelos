#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Read-only check, WITHOUT a registry login, of what snapshot-publish.sh and snapshot-charts.sh published (plan R5.3,
# R5.5): the seven images at the snapshot tag list linux/amd64 and linux/arm64, the control-plane image exists at :main,
# and both charts can be pulled at the snapshot version. A package that is still private fails clearly: set it to public
# (MAINTAINERS.md). That is the expected state of the first run until the owner makes the packages public.
# Environment: VERSION, the snapshot version (with +). Tested by scripts/snapshot-smoke_test.sh with a fake docker and helm.
set -uo pipefail

IMAGE_REGISTRY="ghcr.io/robotelos"
IMAGES="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
CHART_REGISTRY="oci://ghcr.io/robotelos/charts"
CHARTS="robotelos-control robotelos-data"
problems=0

note() {
  echo "snapshot-smoke: FAIL: $*" >&2
  problems=$((problems + 1))
}

main() {
  [ -n "${VERSION:-}" ] || {
    echo "snapshot-smoke: FAIL: VERSION is not set" >&2
    exit 1
  }
  [[ "$VERSION" == *+* ]] || {
    echo "snapshot-smoke: FAIL: VERSION $VERSION is not a snapshot version (it has no +)" >&2
    exit 1
  }
  local tag="${VERSION//+/-}" img out c tmp
  for img in $IMAGES; do
    if ! out="$(docker buildx imagetools inspect "$IMAGE_REGISTRY/$img:$tag" 2>&1)"; then
      note "cannot inspect $IMAGE_REGISTRY/$img:$tag: $out"
      continue
    fi
    for p in linux/amd64 linux/arm64; do
      [[ "$out" == *"$p"* ]] || note "$IMAGE_REGISTRY/$img:$tag does not list $p"
    done
  done
  out="$(docker buildx imagetools inspect "$IMAGE_REGISTRY/robotelos-control-plane:main" 2>&1)" || note "cannot inspect $IMAGE_REGISTRY/robotelos-control-plane:main: $out"
  tmp="$(mktemp -d)" || exit 1
  for c in $CHARTS; do
    out="$(helm pull "$CHART_REGISTRY/$c" --version "$VERSION" --destination "$tmp" 2>&1)" || note "cannot pull $CHART_REGISTRY/$c --version $VERSION: $out"
  done
  rm -rf "$tmp"
  if [ "$problems" -gt 0 ]; then
    echo "snapshot-smoke: $problems problem(s). If a package is private or does not exist yet: set the package to public (MAINTAINERS.md)" >&2
    exit 1
  fi
  echo "snapshot-smoke: ok: seven images at $tag with both architectures, :main, both charts at $VERSION"
}

main "$@"
