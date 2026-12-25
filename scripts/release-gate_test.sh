#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-gate.sh: the decision of the release-build job in ci.yml (plan R3.7). Run: make release-gate-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-gate.sh
source "$here/release-gate.sh"

fail=0
# expect NAME WANT EVENT FILES...   (FILES is a newline separated list; "DIFFFAIL" makes the diff command fail)
expect() {
  local name="$1" want="$2" event="$3" files="$4" got
  if [ "$files" = "DIFFFAIL" ]; then
    changed_files() { return 1; }
  else
    changed_files() { printf '%s' "$files"; }
  fi
  got="$(release_gate_decide "$event" 2>/dev/null)"
  if [ "$got" = "build=$want" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: want build=$want, got '$got'"
    fail=1
  fi
}

expect "push to main builds without looking at files" true push "README.md"
expect "pull request with docs only is skipped" false pull_request $'docs/README.md\nui/app/page.tsx'
expect "pull request with an empty diff is skipped" false pull_request ""
expect "diff failure builds" true pull_request DIFFFAIL
expect ".goreleaser.yaml" true pull_request $'docs/a.md\n.goreleaser.yaml'
expect "deploy/release/" true pull_request "deploy/release/Dockerfile"
expect "Makefile" true pull_request "Makefile"
expect "scripts/buildversion/" true pull_request "scripts/buildversion/main.go"
expect "scripts/release-verify.sh" true pull_request "scripts/release-verify.sh"
expect "ci.yml" true pull_request ".github/workflows/ci.yml"
expect "release.yml" true pull_request ".github/workflows/release.yml"
expect "scripts/release-env.sh" true pull_request "scripts/release-env.sh"
expect "scripts/release-preflight.sh" true pull_request "scripts/release-preflight.sh"
expect "scripts/release-charts.sh" true pull_request "scripts/release-charts.sh"
expect "scripts/snapshot-charts.sh" true pull_request "scripts/snapshot-charts.sh"
expect "a chart template" true pull_request "deploy/helm/robotelos-data/templates/deployment.yaml"
expect "a chart values file" true pull_request "deploy/helm/robotelos-control/values.yaml"
expect "cmd/" true pull_request "cmd/robotelos/main.go"
expect "runtime/cmd/" true pull_request "runtime/cmd/retention/main.go"
expect "evalkit/cmd/" true pull_request "evalkit/cmd/robotelos-e2e/main.go"
expect "protocol/cmd/" true pull_request "protocol/cmd/robotelos-mockserver/main.go"
expect "internal/version/" true pull_request "internal/version/version.go"
expect "go.mod" true pull_request "go.mod"
expect "go.sum" true pull_request "go.sum"
expect "LICENSE" true pull_request "LICENSE"
expect "db/migrations/" true pull_request "db/migrations/0001_x.sql"
expect "db/control/migrations/" true pull_request "db/control/migrations/0001_x.sql"
expect "db/data/migrations/" true pull_request "db/data/migrations/0001_x.sql"
# Near misses must not build.
expect "other workflow" false pull_request ".github/workflows/license.yml"
expect "other workflow, snapshot" false pull_request ".github/workflows/snapshot.yml"
expect "runtime/internal is not runtime/cmd" false pull_request "runtime/internal/cmdx/a.go"
expect "go.mod of a nested module" false pull_request "voice/go.mod"
expect "scripts/check.ps1" false pull_request "scripts/check.ps1"
expect "LICENSES directory" false pull_request "LICENSES/Apache-2.0.txt"
expect "db/ other than migrations" false pull_request "db/tests/a.sql"

exit "$fail"
