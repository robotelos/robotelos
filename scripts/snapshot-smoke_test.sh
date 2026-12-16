#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-smoke.sh with a fake `docker` and a fake `helm` on PATH. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/snapshot-smoke.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log"
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
if [ -n "${FAKE_DOCKER_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_DOCKER_FAIL_ON"* ]]; then
  echo "ERROR: not found or denied" >&2
  exit 1
fi
printf 'Name: %s\nMediaType: application/vnd.oci.image.index.v1+json\nManifests:\n  Name: x@sha256:a\n  Platform: linux/amd64\n' "$4"
if [ -z "${FAKE_DOCKER_NO_ARM:-}" ] || [[ "$4" != *"$FAKE_DOCKER_NO_ARM"* ]]; then
  printf '  Name: x@sha256:b\n  Platform: linux/arm64\n'
fi
exit 0
FAKE
cat >"$fakebin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"$FAKE_LOG"
if [ -n "${FAKE_HELM_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_HELM_FAIL_ON"* ]]; then
  echo "Error: unauthorized" >&2
  exit 1
fi
exit 0
FAKE
chmod +x "$fakebin/docker" "$fakebin/helm"

snap="0.0.0-dev.17+31af28a"
tag="0.0.0-dev.17-31af28a"
images="robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock"
run_sm() {
  : >"$FAKE_LOG"
  out="$(env -i PATH="$fakebin:$PATH" HOME="$HOME" FAKE_LOG="$FAKE_LOG" FAKE_DOCKER_FAIL_ON="${FAKE_DOCKER_FAIL_ON:-}" FAKE_DOCKER_NO_ARM="${FAKE_DOCKER_NO_ARM:-}" FAKE_HELM_FAIL_ON="${FAKE_HELM_FAIL_ON:-}" VERSION="${V-$snap}" bash "$script" 2>&1)"
  code=$?
}

run_sm
check "all present: succeeds" 0 "$code" "$out"
for img in $images; do
  grep -qx "docker buildx imagetools inspect ghcr.io/robotelos/$img:$tag" "$FAKE_LOG" && pass "inspects $img at the snapshot tag" || bad "calls: $(cat "$FAKE_LOG")"
done
grep -qx "docker buildx imagetools inspect ghcr.io/robotelos/robotelos-control-plane:main" "$FAKE_LOG" && pass "inspects the control-plane image at :main" || bad "calls: $(cat "$FAKE_LOG")"
for c in robotelos-control robotelos-data; do
  grep -q "^helm pull oci://ghcr.io/robotelos/charts/$c --version $snap" "$FAKE_LOG" && pass "pulls $c at the snapshot version" || bad "calls: $(cat "$FAKE_LOG")"
done
grep -qE '^(docker (login|push)|helm (registry login|push))' "$FAKE_LOG" && bad "a login or write call: $(cat "$FAKE_LOG")" || pass "no login and no write call"

FAKE_DOCKER_FAIL_ON="robotelos-operator:$tag" run_sm
check "an image that cannot be inspected: fails" 1 "$code" "$out" "set the package to public (MAINTAINERS.md)"
grep -q "robotelos-operator" <<<"$out" && pass "the failing image is named" || bad "output: $out"
FAKE_DOCKER_NO_ARM="robotelos-migrate" run_sm
check "missing linux/arm64: fails" 1 "$code" "$out" "linux/arm64"
FAKE_DOCKER_FAIL_ON="robotelos-control-plane:main" run_sm
check "missing :main of the control-plane image: fails" 1 "$code" "$out" ":main"
FAKE_HELM_FAIL_ON="robotelos-data" run_sm
check "a chart that cannot be pulled: fails" 1 "$code" "$out" "set the package to public (MAINTAINERS.md)"
V="" run_sm
check "missing VERSION: fails" 1 "$code" "$out" "VERSION"
V="0.1.0" run_sm
check "a version without + is not a snapshot: fails" 1 "$code" "$out" "not a snapshot"

exit "$fail"
