#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-digests.sh with a fake `docker` on PATH. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/release-digests.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
# The fake docker of release-digests_test.sh. Arguments: buildx imagetools inspect REF --format FORMAT.
echo "$*" >>"$FAKE_DOCKER_LOG"
ref="$4"
fmt="$6"
img="${ref##*/}"
img="${img%%:*}"
dig="sha256:$(printf '%s' "$img" | od -An -tx1 | tr -d ' \n' | head -c 64 | sed -e :a -e 's/^.\{1,63\}$/&0/;ta')"
if [ "$FAKE_DOCKER_MODE" = missing ] && [ "$img" = "$FAKE_DOCKER_BAD_IMAGE" ]; then echo "ERROR: $ref: not found" >&2; exit 1; fi
case "$fmt" in
  '{{json .Manifest}}')
    if [ "$FAKE_DOCKER_MODE" = malformed ] && [ "$img" = "$FAKE_DOCKER_BAD_IMAGE" ]; then dig="sha512:abc"; fi
    if [ "$FAKE_DOCKER_MODE" = nodigest ] && [ "$img" = "$FAKE_DOCKER_BAD_IMAGE" ]; then printf '{\n  "schemaVersion": 2\n}\n'; exit 0; fi
    printf '{\n  "mediaType": "application/vnd.oci.image.index.v1+json",\n  "digest": "%s",\n  "size": 1514,\n  "manifests": [\n    {\n      "digest": "sha256:%064d"\n    }\n  ]\n}\n' "$dig" 1
    ;;
  '{{json .Image}}')
    rev="${FAKE_REVISION:-}"
    if [ "$FAKE_DOCKER_MODE" = wrongrev ] && [ "$img" = "$FAKE_DOCKER_BAD_IMAGE" ]; then rev="ffffffffffffffffffffffffffffffffffffffff"; fi
    printf '{\n  "linux/amd64": {\n    "architecture": "amd64",\n    "config": {\n      "Labels": {\n        "org.opencontainers.image.revision": "%s"\n      }\n    }\n  },\n  "linux/arm64": {\n    "architecture": "arm64",\n    "config": {\n      "Labels": {\n' "$rev"
    if [ "$FAKE_DOCKER_MODE" = nolabel ] && [ "$img" = "$FAKE_DOCKER_BAD_IMAGE" ]; then printf '        "other": "x"\n'; else printf '        "org.opencontainers.image.revision": "%s"\n' "$rev"; fi
    printf '      }\n    }\n  }\n}\n'
    ;;
  *) echo "fake docker: unknown format $fmt" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/docker"
export FAKE_DOCKER_LOG="$work/docker.log"
export FAKE_DOCKER_BAD_IMAGE=robotelos-operator
rev=0123456789abcdef0123456789abcdef01234567

run() {
  : >"$FAKE_DOCKER_LOG"
  out="$(PATH="$fakebin:$PATH" bash "$script" "$@" 2>&1)"
  code=$?
}

FAKE_DOCKER_MODE=ok run 0.1.0
check "digests: success" 0 "$code" "$out" "ghcr.io/robotelos/robotelos-migrate@sha256:"
n="$(printf '%s\n' "$out" | grep -cE '^ghcr\.io/robotelos/robotelos-[a-z-]+@sha256:[0-9a-f]{64}$')"
[ "$n" = 7 ] && pass "digests: seven well-formed lines" || bad "digests: $n well-formed lines: $out"
for img in robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock; do
  grep -q "^buildx imagetools inspect ghcr.io/robotelos/$img:0.1.0 --format" "$FAKE_DOCKER_LOG" && pass "digests: inspects $img" || bad "$img not inspected: $(cat "$FAKE_DOCKER_LOG")"
done
grep -q '{{json .Image}}' "$FAKE_DOCKER_LOG" && bad "digests: reads labels without --revision" || pass "digests: no label read without --revision"

FAKE_DOCKER_MODE=missing run 0.1.0
check "digests: one image missing fails" 1 "$code" "$out" "robotelos-operator"
FAKE_DOCKER_MODE=malformed run 0.1.0
check "digests: malformed digest fails" 1 "$code" "$out" "not a sha256 digest"
FAKE_DOCKER_MODE=nodigest run 0.1.0
check "digests: no digest in the output fails" 1 "$code" "$out" "no digest"
FAKE_DOCKER_MODE=ok run
check "digests: no version fails" 1 "$code" "$out" "usage"
FAKE_DOCKER_MODE=ok run v0.1.0
check "digests: leading v fails" 1 "$code" "$out" "without the leading v"
for bad_version in latest 0x1x0 "0.1.0@sha256:0000000000000000000000000000000000000000000000000000000000000000" 0.1 "0.1.0 " "0.1.0;x" "0.1.0+meta" "01.2.3"; do
  FAKE_DOCKER_MODE=ok run "$bad_version"
  check "digests: '$bad_version' is not SemVer and is refused" 1 "$code" "$out" "Semantic Versioning"
  [ ! -s "${FAKE_DOCKER_LOG:-/dev/null}" ] && pass "digests: '$bad_version' reaches no docker call" || bad "docker was called for '$bad_version'"
done
FAKE_DOCKER_MODE=ok run 0.1.0-rc.1
check "digests: a pre-release version is accepted" 0 "$code" "$out" "robotelos-migrate@sha256:"
FAKE_DOCKER_MODE=ok run --bogus 0.1.0
check "digests: unknown flag fails" 1 "$code" "$out" "unknown flag"

FAKE_REVISION=$rev FAKE_DOCKER_MODE=ok run --revision "$rev" 0.1.0
check "revision: matching labels pass" 0 "$code" "$out" "robotelos-migrate@sha256:"
FAKE_REVISION=$rev FAKE_DOCKER_MODE=wrongrev run --revision "$rev" 0.1.0
check "revision: a wrong label fails" 1 "$code" "$out" "robotelos-operator"
FAKE_REVISION=$rev FAKE_DOCKER_MODE=nolabel run --revision "$rev" 0.1.0
check "revision: a platform without the label fails" 1 "$code" "$out" "label"
FAKE_REVISION=$rev FAKE_DOCKER_MODE=ok run --revision not-a-sha 0.1.0
check "revision: a malformed commit is refused" 1 "$code" "$out" "40"

exit "$fail"
