#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Compatibility entry point for CI. The lab topology and builds live in
# deploy/ims-lab; developers can also use Compose directly.
set -euo pipefail
mode=${1:-config}
if [[ $# -gt 1 ]]; then
  echo "usage: $0 [config|boot|cx|register|access|isc]" >&2
  exit 2
fi
case "$mode" in
  config|boot|cx|register|access|isc) ;;
  *) echo "usage: $0 [config|boot|cx|register|access|isc]" >&2; exit 2 ;;
esac
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
project="robotelos-ims-ci-${GITHUB_RUN_ID:-$$}-${GITHUB_RUN_ATTEMPT:-1}"
compose=(docker compose --project-name "$project" -f "$root/deploy/ims-lab/compose.yaml")
services=(dns mysql pyhss icscf scscf)
if [[ "$mode" == access || "$mode" == isc ]]; then
  services+=(pcscf)
fi
"${compose[@]}" config --quiet
[[ "$mode" != config ]] || exit 0
if [[ "$mode" == isc ]]; then
  test -x "${ROBOTELOS_IMS_AS_BINARY:?build cmd/robotelos-ims-as first}"
fi
cleanup() {
  local result=$?
  trap - EXIT
  if (( result != 0 )); then
    "${compose[@]}" logs --tail 180 "${services[@]}" >&2 || true
  fi
  "${compose[@]}" down --volumes --rmi all || result=1
  exit "$result"
}
trap cleanup EXIT
# One Kamailio image build, then reuse it for all CSCFs.
"${compose[@]}" build dns mysql pyhss scscf
"${compose[@]}" up --no-build --pull never --wait --wait-timeout 300 "${services[@]}"
"${compose[@]}" images
if [[ "$mode" == isc ]]; then
  "${compose[@]}" cp "$ROBOTELOS_IMS_AS_BINARY" pyhss:/tmp/robotelos-ims-as
fi
if [[ "$mode" != boot ]]; then
  "${compose[@]}" exec -T pyhss ims-lab-test "$mode"
fi
