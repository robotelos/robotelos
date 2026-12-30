#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Checks the result of `goreleaser release --snapshot` (ADR 0037, plan R3.7 and R3.8). Every check is printed.
# Needs in the environment what `make release-snapshot` sets: VERSION and IMAGE_TAG_1 (the first image tag).
# Runs under git bash and Linux, from any directory, with Docker.
set -euo pipefail

# Git bash rewrites an argument that looks like a Unix path (/usr/local/bin/app) into a Windows path.
export MSYS_NO_PATHCONV=1

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

: "${VERSION:?VERSION is not set (run make release-snapshot)}"
: "${IMAGE_TAG_1:?IMAGE_TAG_1 is not set (run make release-snapshot)}"
dist=${DIST_DIR:-dist}
tag=$IMAGE_TAG_1
images=(robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock)
work=build/release-verify.$$
mkdir -p "$work"
container=""
cleanup() {
	if [ -n "$container" ]; then docker rm -f "$container" >/dev/null 2>&1 || true; fi
	rm -rf "$work"
}
trap cleanup EXIT

fail() {
	echo "FAIL: $*" >&2
	exit 1
}
ok() {
	echo "ok:   $*"
}

# 1. checksums.txt
[ -s "$dist/checksums.txt" ] || fail "$dist/checksums.txt is missing or empty"
ok "$dist/checksums.txt exists ($(wc -l <"$dist/checksums.txt" | tr -d ' ') lines)"

# 2. every image, every architecture
for image in "${images[@]}"; do
	for arch in amd64 arm64; do
		ref="ghcr.io/robotelos/$image:$tag-$arch"
		got=$(docker image inspect --format '{{.Architecture}}' "$ref") || fail "$ref does not exist"
		[ "$got" = "$arch" ] || fail "$ref has architecture $got, want $arch"
		ok "$ref architecture $got"
	done
done

# 3. every amd64 image runs and prints the version
for image in "${images[@]}"; do
	ref="ghcr.io/robotelos/$image:$tag-amd64"
	out=$(docker run --rm "$ref" --version 2>&1) || fail "$ref --version failed: $out"
	case "$out" in
	*"$VERSION"*) ok "$ref --version contains $VERSION" ;;
	*) fail "$ref --version printed '$out', which does not contain $VERSION" ;;
	esac
done

# 4. the binary in the control-plane image is the one in the server archive
server_archive="$dist/robotelos-server_${VERSION}_linux_amd64.tar.gz"
[ -f "$server_archive" ] || fail "$server_archive is missing"
want=$(tar -xzOf "$server_archive" robotelos-control-plane | sha256sum | cut -d' ' -f1)
ref="ghcr.io/robotelos/robotelos-control-plane:$tag-amd64"
container=$(docker create "$ref")
docker cp "$container:/usr/local/bin/app" "$work/app"
got=$(sha256sum "$work/app" | cut -d' ' -f1)
[ -n "$want" ] && [ "$got" = "$want" ] || fail "sha256 of /usr/local/bin/app in $ref is $got, the archive has $want"
ok "sha256 of /usr/local/bin/app in $ref equals robotelos-control-plane in $(basename "$server_archive") ($got)"

# 5. the CLI archive of this host
host_os=$(go env GOOS)
host_arch=$(go env GOARCH)
ext=tar.gz
exe=robotelos
if [ "$host_os" = windows ]; then
	ext=zip
	exe=robotelos.exe
fi
cli_archive="$dist/robotelos_${VERSION}_${host_os}_${host_arch}.$ext"
[ -f "$cli_archive" ] || fail "$cli_archive is missing"
mkdir -p "$work/cli"
if [ "$ext" = zip ]; then
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$cli_archive" -d "$work/cli"
	else
		powershell.exe -NoProfile -Command "Expand-Archive -LiteralPath '$(cygpath -w "$cli_archive")' -DestinationPath '$(cygpath -w "$work/cli")'" >/dev/null
	fi
else
	tar -xzf "$cli_archive" -C "$work/cli"
fi
out=$("$work/cli/$exe" version 2>&1) || fail "$cli_archive: $exe version failed: $out"
case "$out" in
*"$VERSION"*) ok "$(basename "$cli_archive"): robotelos version contains $VERSION" ;;
*) fail "$(basename "$cli_archive"): robotelos version printed '$out', which does not contain $VERSION" ;;
esac

# 5b. the load test archive of this host: the binary reports the version, the archive holds LICENSE and third-party
load_archive="$dist/robotelos-load_${VERSION}_${host_os}_${host_arch}.$ext"
[ -f "$load_archive" ] || fail "$load_archive is missing"
mkdir -p "$work/load"
if [ "$ext" = zip ]; then
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$load_archive" -d "$work/load"
	else
		powershell.exe -NoProfile -Command "Expand-Archive -LiteralPath '$(cygpath -w "$load_archive")' -DestinationPath '$(cygpath -w "$work/load")'" >/dev/null
	fi
else
	tar -xzf "$load_archive" -C "$work/load"
fi
[ -f "$work/load/LICENSE" ] && [ -d "$work/load/third-party" ] || fail "$load_archive lacks LICENSE or third-party/"
out=$("$work/load/${exe/robotelos/robotelos-load}" --version 2>&1) || fail "$load_archive: robotelos-load --version failed: $out"
case "$out" in
"robotelos-load $VERSION "*) ok "$(basename "$load_archive"): robotelos-load --version reports $VERSION" ;;
*) fail "$(basename "$load_archive"): robotelos-load --version printed '$out'" ;;
esac

# 5c. the tools archive of this host (issue 529; the host's, because a linux binary does not run on Windows): both
# tools report the version, the archive holds LICENSE and the third-party texts of each
tools_archive="$dist/robotelos-tools_${VERSION}_${host_os}_${host_arch}.$ext"
[ -f "$tools_archive" ] || fail "$tools_archive is missing"
mkdir -p "$work/tools"
if [ "$ext" = zip ]; then
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$tools_archive" -d "$work/tools"
	else
		powershell.exe -NoProfile -Command "Expand-Archive -LiteralPath '$(cygpath -w "$tools_archive")' -DestinationPath '$(cygpath -w "$work/tools")'" >/dev/null
	fi
else
	tar -xzf "$tools_archive" -C "$work/tools"
fi
[ -f "$work/tools/LICENSE" ] || fail "$tools_archive lacks LICENSE"
# The specification templates in robotelos-arc are CC BY-SA 4.0: licence text and attribution travel with them.
for notice in LICENSE-CC-BY-SA-4.0.txt NOTICE.md; do
	[ -f "$work/tools/third-party/systems42/$notice" ] || fail "$tools_archive lacks third-party/systems42/$notice"
done
for tool in robotelos-arc robotelos-chat robotelos-mcpmock; do
	[ -d "$work/tools/third-party/$tool" ] || fail "$tools_archive lacks third-party/$tool"
	bin="$work/tools/${exe/robotelos/$tool}"
	[ -f "$bin" ] || fail "$tools_archive holds no $tool"
	out=$("$bin" --version 2>&1) || fail "$tools_archive: $tool --version failed: $out"
	case "$out" in
	"$tool $VERSION "*) ok "$(basename "$tools_archive"): $tool --version reports $VERSION" ;;
	*) fail "$(basename "$tools_archive"): $tool --version printed '$out'" ;;
	esac
done

# 5d. the mock image refuses to start unauthenticated off loopback (the text of mcpmock/app/config.go,
# checkAuth). Bounded: a regressed guard would start the server and docker run would never return.
ref="ghcr.io/robotelos/robotelos-mcpmock:$tag-amd64"
cname="release-verify-mcpmock-$$"
set +e
out=$(timeout -k 10 60 docker run --rm --name "$cname" -e ROBOTELOS_MCPMOCK_ADDR=0.0.0.0:3030 -e ROBOTELOS_MCPMOCK_AUTH=none "$ref" 2>&1)
code=$?
set -e
if [ "$code" -eq 124 ] || [ "$code" -eq 137 ]; then
	docker rm -f "$cname" >/dev/null 2>&1 || true
	fail "$ref with ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0 did not exit within 60s: $out"
fi
[ "$code" -ne 0 ] || fail "$ref started with ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0: $out"
case "$out" in
*"ROBOTELOS_MCPMOCK_AUTH is none, which is accepted only on a loopback address"*) ok "$ref refuses ROBOTELOS_MCPMOCK_AUTH=none on 0.0.0.0 (exit $code)" ;;
*) fail "$ref exited $code without the refusal text: $out" ;;
esac

# 6. one SBOM per archive. With `sboms: artifacts: archive` GoReleaser writes <archive>.sbom.json next to every
# archive, so the counts must be equal and not zero. Only checked when syft ran (make sets RELEASE_REQUIRE_SBOM=1
# when syft is on PATH; without syft the SBOMs are skipped on purpose). In snapshot mode dockers_v2 adds no image
# SBOM attestation (only a publish does), so this proves the archive SBOMs only.
if [ "${RELEASE_REQUIRE_SBOM:-0}" = 1 ]; then
	archives=$(find "$dist" -maxdepth 1 -type f \( -name '*.tar.gz' -o -name '*.zip' \) | wc -l | tr -d ' ')
	sboms=$(find "$dist" -maxdepth 1 -type f -name '*.sbom.json' | wc -l | tr -d ' ')
	[ "$archives" -gt 0 ] || fail "no archives in $dist"
	[ "$archives" = "$sboms" ] || fail "$archives archives but $sboms *.sbom.json files in $dist"
	ok "$sboms SBOM files for $archives archives"
else
	echo "skip: SBOM check (RELEASE_REQUIRE_SBOM is not 1)"
fi

echo "release-verify: all checks passed"
