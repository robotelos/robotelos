#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Decides what the job `release build (snapshot)` of ci.yml and the dry run of release.yml build (plan R3.7). The jobs
# always run, so that the job `ready` never sees `skipped`; this script only says whether their later steps run. Two
# outputs: `build` for the GoReleaser build, `ui` for the web UI image (issue 660), so that a pull request that changes
# only the UI runs no GoReleaser.
#   push (to main)  build=true, ui=true (so does every event but pull_request)
#   pull_request    both true when `git diff --name-only HEAD^1 HEAD` fails (no decision is possible, so build);
#                   otherwise each is true when a changed file is in its set below, and false when none is.
# Usage: release-gate.sh <event name>. Prints `build=true|false` and `ui=true|false`, also to $GITHUB_OUTPUT, and a
# log of the decision to stderr. Tested by scripts/release-gate_test.sh (make release-gate-test).
set -uo pipefail

# The files whose change can change a release build: the GoReleaser configuration, the release Dockerfiles, the Make
# and script files of the release, every main package GoReleaser builds (see .goreleaser.yaml), the version package,
# the module files, the license, the migration chains that the migrate image copies, the Helm charts and their scripts
# (deploy/helm, snapshot-charts.sh, release-charts.sh), and the workflows ci.yml and release.yml.
is_gate_file() {
  case "$1" in
    .goreleaser.yaml | Makefile | go.mod | go.sum | LICENSE | .github/workflows/ci.yml | .github/workflows/release.yml) return 0 ;;
    deploy/release/* | scripts/buildversion/* | scripts/release-*) return 0 ;;
    deploy/helm/* | scripts/snapshot-charts.sh) return 0 ;; # the release charts (issue 659; release-charts.sh is a release-*)
    cmd/* | runtime/cmd/* | evalkit/cmd/* | protocol/cmd/* | internal/version/*) return 0 ;;
    db/migrations/* | db/control/migrations/* | db/data/migrations/*) return 0 ;;
  esac
  return 1
}

# The files whose change can change the web UI image: what ui/Dockerfile copies from the UI, its client and the design
# tokens, and the filter of the build context; the license, which the image carries; and what decides whether and how the
# image is built: the workflows ci.yml and release.yml and this script.
is_ui_file() {
  case "$1" in
    ui/* | sdk/control-api-ts/* | design/robotelos-design-system/tokens/* | .dockerignore | LICENSE) return 0 ;;
    .github/workflows/ci.yml | .github/workflows/release.yml | scripts/release-gate.sh) return 0 ;;
  esac
  return 1
}

# The changed files of a pull request, one per line. The checkout of a pull request is the merge commit, whose first
# parent is the base branch. Replaced by the test.
changed_files() {
  git diff --name-only HEAD^1 HEAD
}

release_gate_decide() {
  local event="$1" changed f build=false ui=false
  if [ "$event" != "pull_request" ]; then
    echo "release-gate: event '$event': build both" >&2
    printf 'build=true\nui=true\n'
    return 0
  fi
  # The diff goes into a variable first: a pipe into `grep -q` would fail under pipefail when grep exits early.
  if ! changed="$(changed_files)"; then
    echo "release-gate: the diff command failed: build both" >&2
    printf 'build=true\nui=true\n'
    return 0
  fi
  echo "release-gate: changed files:" >&2
  if [ -z "$changed" ]; then
    echo "  (none)" >&2
  else
    printf '  %s\n' "$changed" >&2
  fi
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    if is_gate_file "$f"; then
      echo "release-gate: '$f' is in the gate set: build" >&2
      build=true
    fi
    if is_ui_file "$f"; then
      echo "release-gate: '$f' is in the UI set: build the UI image" >&2
      ui=true
    fi
  done <<<"$changed"
  [ "$build" = true ] || echo "release-gate: no file of the gate set changed: skip the GoReleaser steps" >&2
  [ "$ui" = true ] || echo "release-gate: no file of the UI set changed: skip the UI image" >&2
  printf 'build=%s\nui=%s\n' "$build" "$ui"
}

main() {
  local out
  out="$(release_gate_decide "${1:-}")" || return 1
  echo "$out"
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    echo "$out" >>"$GITHUB_OUTPUT"
  fi
}

# Run only when executed, not when the test sources this file.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  main "$@"
fi
