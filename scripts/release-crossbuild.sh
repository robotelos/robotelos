#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Cross-builds every main package for every system and architecture that .goreleaser.yaml lists (ADR 0037, plan R3.7),
# with CGO_ENABLED=0 and -trimpath; nothing is written. It runs on every pull request in ci.yml (job
# `release-crossbuild`), so that a package that no longer builds for darwin, windows or arm64 fails there and not only
# in the release-build job, which the path gate may skip. The list is read from .goreleaser.yaml, so the two cannot drift apart.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

config="${1:-.goreleaser.yaml}"

# Prints `<main package> <goos> <goarch>` for every combination of every entry under `builds:`.
combinations() {
  awk '
    function flush(   i, j) {
      if (main != "") for (i = 1; i <= no; i++) for (j = 1; j <= na; j++) print main, oses[i], arches[j]
      main = ""; no = 0; na = 0; mode = ""
    }
    /^builds:/ { inbuilds = 1; next }
    /^[a-z]/ { if (inbuilds) flush(); inbuilds = 0 }
    !inbuilds { next }
    /^  - id:/ { flush(); next }
    /^    main:/ { main = $2; sub(/^\.\//, "", main); mode = ""; next }
    /^    goos:/ { mode = "os"; next }
    /^    goarch:/ { mode = "arch"; next }
    /^    [a-z_]+:/ { mode = ""; next }
    /^      - / { if (mode == "os") oses[++no] = $2; else if (mode == "arch") arches[++na] = $2 }
    END { flush() }
  ' "$config"
}

# One `go build` per system and architecture with all its packages. With several packages Go compiles them and writes
# nothing, and it does not link, which is the expensive part (measured on Windows: 5 s against 18 s per pair for 7
# packages). A link error that the compiler does not see is left to the release-build job.
all="$(combinations)"
if [ -z "$all" ]; then
  echo "release-crossbuild: no build found in $config" >&2
  exit 1
fi
count=0
while read -r goos goarch; do
  pkgs=()
  while read -r pkg o a; do
    if [ "$o" = "$goos" ] && [ "$a" = "$goarch" ]; then pkgs+=("./$pkg"); fi
  done <<<"$all"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath "${pkgs[@]}"
  count=$((count + ${#pkgs[@]}))
done < <(awk '{print $2, $3}' <<<"$all" | sort -u)
echo "release-crossbuild: $count builds ok"
