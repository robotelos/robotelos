#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The before hook of GoReleaser (.goreleaser.yaml, ADR 0037, plan R3.4): the third-party license texts of every
# released binary go to build/licenses/<app>/third-party, and the repository LICENSE to build/licenses/<app>/LICENSE.
# The output is outside dist/ because a hook that writes into dist/ makes the run fail. The texts are generated for
# linux amd64: go-licenses output differs by platform when build tags differ.
# Runs under git bash and Linux, from any directory.
# Usage: release-licenses.sh [app]   (no argument: all eleven apps; an unknown app exits non-zero)
set -euo pipefail

# The version of go-licenses is the one of .github/workflows/license.yml.
GO_LICENSES_VERSION=v2.0.1

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

# app:package, one entry per released Go binary.
apps=(
	robotelos:./cmd/robotelos
	robotelos-control-plane:./cmd/robotelos-control-plane
	robotelos-data-plane:./cmd/robotelos-data-plane
	robotelos-fleet-agent:./cmd/robotelos-fleet-agent
	robotelos-operator:./cmd/robotelos-operator
	robotelos-mcp-server:./cmd/robotelos-mcp-server
	robotelos-migrate:./cmd/robotelos-migrate
	robotelos-load:./cmd/robotelos-load
	robotelos-arc:./cmd/robotelos-arc
	robotelos-chat:./cmd/robotelos-chat
	robotelos-mcpmock:./cmd/robotelos-mcpmock
)

if [ "$#" -gt 1 ]; then
	echo "usage: release-licenses.sh [app]" >&2
	exit 2
fi
selected=("${apps[@]}")
if [ "$#" -eq 1 ]; then
	selected=()
	for entry in "${apps[@]}"; do
		if [ "${entry%%:*}" = "$1" ]; then selected=("$entry"); fi
	done
	if [ "${#selected[@]}" -eq 0 ]; then
		echo "release-licenses: unknown app '$1'" >&2
		exit 2
	fi
fi

# go-licenses comes from PATH, and only when its module version is the pinned one. A (devel) build, another version
# or a binary that go cannot read counts as the wrong version (not an abort): the pinned tool is installed into a
# temporary GOBIN, which is removed on exit.
# Git bash finds go-licenses.exe as "go-licenses"; go needs the real file name.
with_exe() {
	if [ -f "$1.exe" ]; then printf '%s.exe' "$1"; else printf '%s' "$1"; fi
}

is_pinned() {
	local out
	out=$(go version -m "$(with_exe "$1")" 2>/dev/null) || return 1
	printf '%s\n' "$out" | grep -Eq "^[[:space:]]*mod[[:space:]]+github\.com/google/go-licenses/v2[[:space:]]+${GO_LICENSES_VERSION}([[:space:]]|$)"
}

go_licenses=""
if found=$(command -v go-licenses 2>/dev/null) && is_pinned "$found"; then
	go_licenses=$found
else
	if [ -n "${found:-}" ]; then
		echo "release-licenses: go-licenses on PATH ($found) is not ${GO_LICENSES_VERSION}, installing the pinned one"
	else
		echo "release-licenses: go-licenses is not on PATH, installing ${GO_LICENSES_VERSION}"
	fi
	tmpbin=$(mktemp -d)
	trap 'rm -rf "$tmpbin"' EXIT
	env -u GOOS -u GOARCH GOBIN="$tmpbin" go install "github.com/google/go-licenses/v2@${GO_LICENSES_VERSION}"
	go_licenses=$(with_exe "$tmpbin/go-licenses")
	if ! is_pinned "$go_licenses"; then
		echo "release-licenses: the installed go-licenses is not ${GO_LICENSES_VERSION}" >&2
		exit 1
	fi
fi

for entry in "${selected[@]}"; do
	app=${entry%%:*}
	pkg=${entry#*:}
	out="build/licenses/$app"
	echo "== licenses of $app ($pkg) into $out"
	rm -rf "$out"
	mkdir -p "$out"
	GOOS=linux GOARCH=amd64 "$go_licenses" save "$pkg" --save_path "$out/third-party" --force --ignore github.com/robotelos/robotelos
	# After the save, so that nothing it writes can replace the project license.
	cp LICENSE "$out/LICENSE"
done
