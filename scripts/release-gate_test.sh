#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-gate.sh: the decision of the release-build job in ci.yml (plan R3.7). Run: make release-gate-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-gate.sh
source "$here/release-gate.sh"

fail=0
# expect NAME BUILD UI EVENT FILES...   (BUILD and UI: the wanted outputs; FILES is a newline separated list; "DIFFFAIL" makes the diff command fail)
expect() {
  local name="$1" want="build=$2 ui=$3" event="$4" files="$5" got
  if [ "$files" = "DIFFFAIL" ]; then
    changed_files() { return 1; }
  else
    changed_files() { printf '%s' "$files"; }
  fi
  got="$(release_gate_decide "$event" 2>/dev/null | paste -sd ' ' -)"
  if [ "$got" = "$want" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: want '$want', got '$got'"
    fail=1
  fi
}

expect "push to main builds both without looking at files" true true push "README.md"
expect "pull request with docs only is skipped" false false pull_request $'docs/README.md\nfeatures/a.md'
expect "pull request with an empty diff is skipped" false false pull_request ""
expect "diff failure builds both" true true pull_request DIFFFAIL
expect ".goreleaser.yaml" true false pull_request $'docs/a.md\n.goreleaser.yaml'
expect "deploy/release/" true false pull_request "deploy/release/Dockerfile"
expect "Makefile" true false pull_request "Makefile"
expect "scripts/buildversion/" true false pull_request "scripts/buildversion/main.go"
expect "scripts/release-verify.sh" true false pull_request "scripts/release-verify.sh"
expect "ci.yml" true true pull_request ".github/workflows/ci.yml"
expect "release.yml" true true pull_request ".github/workflows/release.yml"
expect "scripts/release-gate.sh" true true pull_request "scripts/release-gate.sh"
expect "scripts/release-gate_test.sh" true false pull_request "scripts/release-gate_test.sh"
expect "scripts/release-env.sh" true false pull_request "scripts/release-env.sh"
expect "scripts/release-preflight.sh" true false pull_request "scripts/release-preflight.sh"
expect "scripts/release-charts.sh" true false pull_request "scripts/release-charts.sh"
expect "scripts/snapshot-charts.sh" true false pull_request "scripts/snapshot-charts.sh"
expect "a chart template" true false pull_request "deploy/helm/robotelos-data/templates/deployment.yaml"
expect "a chart values file" true false pull_request "deploy/helm/robotelos-control/values.yaml"
expect "cmd/" true false pull_request "cmd/robotelos/main.go"
expect "runtime/cmd/" true false pull_request "runtime/cmd/retention/main.go"
expect "evalkit/cmd/" true false pull_request "evalkit/cmd/robotelos-e2e/main.go"
expect "protocol/cmd/" true false pull_request "protocol/cmd/robotelos-mockserver/main.go"
expect "internal/version/" true false pull_request "internal/version/version.go"
expect "go.mod" true false pull_request "go.mod"
expect "go.sum" true false pull_request "go.sum"
expect "LICENSE" true true pull_request "LICENSE"
expect "db/migrations/" true false pull_request "db/migrations/0001_x.sql"
expect "db/control/migrations/" true false pull_request "db/control/migrations/0001_x.sql"
expect "db/data/migrations/" true false pull_request "db/data/migrations/0001_x.sql"
# Near misses must not build.
expect "other workflow" false false pull_request ".github/workflows/license.yml"
expect "other workflow, snapshot" false false pull_request ".github/workflows/snapshot.yml"
expect "runtime/internal is not runtime/cmd" false false pull_request "runtime/internal/cmdx/a.go"
expect "go.mod of a nested module" false false pull_request "voice/go.mod"
expect "scripts/check.ps1" false false pull_request "scripts/check.ps1"
expect "LICENSES directory" false false pull_request "LICENSES/Apache-2.0.txt"
expect "db/ other than migrations" false false pull_request "db/tests/a.sql"

# The web UI image (issue 660) has an output of its own: a UI-only pull request runs no GoReleaser.
expect "a UI page builds only the UI image" false true pull_request $'docs/README.md\nui/app/page.tsx'
expect "ui/Dockerfile" false true pull_request "ui/Dockerfile"
expect "the TypeScript client" false true pull_request "sdk/control-api-ts/src/index.ts"
expect "a design token" false true pull_request "design/robotelos-design-system/tokens/colors.css"
expect ".dockerignore" false true pull_request ".dockerignore"
expect "a release file, then a UI file" true true pull_request $'go.mod\nui/app/page.tsx'
expect "a UI file, then a release file" true true pull_request $'ui/app/page.tsx\ngo.mod'
expect "design other than tokens" false false pull_request "design/robotelos-design-system/README.md"
expect "another SDK folder" false false pull_request "sdk/other/a.ts"
expect "a nested .dockerignore" false false pull_request "voice/.dockerignore"
expect "a nested LICENSE" false false pull_request "voice/LICENSE"
expect "a folder that starts with ui" false false pull_request "uix/a.ts"

# main writes both outputs, one per line, to $GITHUB_OUTPUT.
out_file="$(mktemp)"
changed_files() { printf '%s' "ui/app/page.tsx"; }
GITHUB_OUTPUT="$out_file" main pull_request >/dev/null 2>&1
if [ "$(cat "$out_file")" = $'build=false\nui=true' ]; then
  echo "ok   main writes both outputs"
else
  echo "FAIL main writes both outputs: got '$(cat "$out_file")'"
  fail=1
fi
rm -f "$out_file"

exit "$fail"
