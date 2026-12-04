# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Filter runner of the bash tests of the release scripts: the fake `gh` applies the real `--jq` filter of the script
# under test with it. Source it; it is not run. Order: gojq on PATH, then jq, then `go run` of a pinned gojq.
# shellcheck shell=bash

GOJQ_PINNED="github.com/itchyny/gojq/cmd/gojq@v0.12.20"
FILTER_BRANCH=""
FILTER_RUN=()

# select_filter_runner: sets FILTER_BRANCH ("gojq", "jq", "go run gojq" or "") and FILTER_RUN. A candidate counts only
# when it really runs (`-n 1`). Uses only builtins besides the candidates, so a test can control it with PATH.
select_filter_runner() {
  FILTER_BRANCH=""
  FILTER_RUN=()
  if command -v gojq >/dev/null 2>&1 && gojq -n 1 >/dev/null 2>&1; then
    FILTER_BRANCH="gojq"
    FILTER_RUN=("$(command -v gojq)")
  elif command -v jq >/dev/null 2>&1 && jq -n 1 >/dev/null 2>&1; then
    FILTER_BRANCH="jq"
    FILTER_RUN=("$(command -v jq)")  # absolute: a test puts a fake `jq` first on PATH, which would run itself forever
  elif command -v go >/dev/null 2>&1 && go run "$GOJQ_PINNED" -n 1 >/dev/null 2>&1; then
    FILTER_BRANCH="go run gojq"
    FILTER_RUN=(go run "$GOJQ_PINNED")
  fi
}

# require_filter_runner: selects a runner. Without one it prints UNVERIFIED (never a pass) and exits non-zero when
# CI=true; locally it exits 0 so that the rest of `make release-scripts-test` still runs.
require_filter_runner() {
  select_filter_runner
  if [ -z "$FILTER_BRANCH" ]; then
    echo "UNVERIFIED: no filter runner (gojq, jq, go run $GOJQ_PINNED) works; the --jq filters of $0 were NOT tested"
    if [ "${CI:-}" = true ]; then exit 1; fi
    exit 0
  fi
  echo "filter runner: $FILTER_BRANCH"
}
