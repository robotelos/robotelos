# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Helpers of the bash tests of the release scripts (scripts/release-*_test.sh). Source it; it is not run.
# shellcheck shell=bash

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fail=0
work=""

pass() { echo "ok   $1"; }
bad() {
  echo "FAIL $1"
  fail=1
}

# check NAME WANT_CODE GOT_CODE [OUTPUT WANT_SUBSTRING]
check() {
  local name="$1" want="$2" got="$3" out="${4:-}" sub="${5:-}"
  if [ "$want" != "$got" ]; then
    bad "$name: exit code $got, want $want; output: $out"
  elif [ -n "$sub" ] && [[ "$out" != *"$sub"* ]]; then
    bad "$name: output lacks '$sub'; output: $out"
  else
    pass "$name"
  fi
}

# setup_work builds scripts/buildversion once into a temporary directory ($work) and sets BUILDVERSION to it.
setup_work() {
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  local exe
  exe="$(go env GOEXE)"
  (cd "$repo_root" && go build -o "$work/buildversion$exe" ./scripts/buildversion) || {
    echo "cannot build scripts/buildversion"
    exit 1
  }
  export BUILDVERSION="$work/buildversion$exe"
}

# gitq runs git with an identity and without signing.
gitq() {
  git -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false -c tag.gpgsign=false "$@"
}

# new_repo DIR [COMMITS]: a repository on branch main with COMMITS (default 2) empty commits.
new_repo() {
  local dir="$1" n="${2:-2}" i
  mkdir -p "$dir"
  (
    cd "$dir"
    gitq init -q -b main
    for ((i = 0; i < n; i++)); do gitq commit -q --allow-empty -m "c$i"; done
  )
}
