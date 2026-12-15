#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/session-base-check.sh in throwaway git repositories. Run: make session-base-check-test
# Needs bash, git and python3 or node (to parse the JSON output).
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
script="$here/session-base-check.sh"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
# Keep git from finding a repository above the fixtures (the "not a git repository" case).
export GIT_CEILING_DIRECTORIES="$work"
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR

# json_ok TEXT: TEXT parses as one JSON object with the fields the hook output needs.
json_ok() {
  local prog='const s=require("fs").readFileSync(0,"utf8");const o=JSON.parse(s);
if(typeof o.systemMessage!=="string"||!o.hookSpecificOutput||o.hookSpecificOutput.hookEventName!=="SessionStart"||typeof o.hookSpecificOutput.additionalContext!=="string")process.exit(1);'
  local py='import json,sys
o=json.load(sys.stdin)
h=o["hookSpecificOutput"]
assert isinstance(o["systemMessage"],str) and h["hookEventName"]=="SessionStart" and isinstance(h["additionalContext"],str)'
  if python3 -c 'pass' >/dev/null 2>&1; then
    printf '%s' "$1" | python3 -c "$py" >/dev/null 2>&1
  elif node -e '0' >/dev/null 2>&1; then
    printf '%s' "$1" | node -e "$prog" >/dev/null 2>&1
  else
    echo "no python3 or node to parse JSON"
    return 1
  fi
}

# file_url DIR: a file:// URL of DIR (a plain local path makes git clone ignore --depth).
file_url() {
  local p
  p="$(cd "$1" && { pwd -W 2>/dev/null || pwd; })"
  case "$p" in
    /*) echo "file://$p" ;;
    *) echo "file:///$p" ;;
  esac
}

# upstream DIR: a repository on main with AGENTS.md and 5 commits; the last 3 change AGENTS.md only if $2 is "agents".
upstream() {
  local dir="$1" mode="${2:-}" i
  mkdir -p "$dir"
  (
    cd "$dir"
    gitq init -q -b main
    echo "v0" >AGENTS.md
    gitq add AGENTS.md
    gitq commit -q -m c0
    gitq commit -q --allow-empty -m c1
    for i in 2 3 4; do
      if [ "$mode" = agents ]; then
        echo "v$i" >AGENTS.md
        gitq commit -q -am "c$i"
      else
        gitq commit -q --allow-empty -m "c$i"
      fi
    done
  )
}

# behind_clone UP DIR: a clone of UP whose HEAD (branch main) is 3 commits behind origin/main.
behind_clone() {
  gitq clone -q "$1" "$2"
  (cd "$2" && gitq reset -q --hard HEAD~3)
}

# state DIR: HEAD, status, AGENTS.md and the index bytes, to compare before and after a run.
state() {
  (
    cd "$1"
    git rev-parse HEAD 2>&1
    git status --porcelain 2>&1
    if [ -f AGENTS.md ]; then git hash-object AGENTS.md; else echo "no AGENTS.md"; fi
    if [ -f .git/index ]; then cksum <.git/index; fi
  )
}

out=""
code=0
# run DIR: runs the script in DIR; sets $out and $code.
run() {
  out="$(cd "$1" && bash "$script" 2>&1)"
  code=$?
}

lines() { [ -z "$1" ] && echo 0 || printf '%s\n' "$1" | wc -l | tr -d ' '; }

expect_quiet() {
  local name="$1"
  if [ "$code" != 0 ]; then
    bad "$name: exit code $code, want 0; output: $out"
  elif [ -n "$out" ]; then
    bad "$name: want no output, got: $out"
  else
    pass "$name"
  fi
}

# expect_warning NAME SUBSTRING...: exit 0, exactly one line, valid hook JSON, containing every SUBSTRING.
expect_warning() {
  local name="$1" s
  shift
  if [ "$code" != 0 ]; then
    bad "$name: exit code $code, want 0; output: $out"
    return
  fi
  if [ "$(lines "$out")" != 1 ]; then
    bad "$name: want exactly one line, got: $out"
    return
  fi
  if ! json_ok "$out"; then
    bad "$name: output is not the hook JSON: $out"
    return
  fi
  for s in "$@"; do
    if [[ "$out" != *"$s"* ]]; then
      bad "$name: output lacks '$s'; output: $out"
      return
    fi
  done
  pass "$name"
}

# expect_lacks NAME SUBSTRING: the last output does not contain SUBSTRING.
expect_lacks() {
  if [[ "$out" == *"$2"* ]]; then bad "$1: output contains '$2': $out"; else pass "$1"; fi
}

# Behind by 3, AGENTS.md changed on origin/main.
upstream "$work/up-agents" agents
behind_clone "$work/up-agents" "$work/behind-agents"
before="$(state "$work/behind-agents")"
run "$work/behind-agents"
expect_warning "behind by 3 gives one warning naming 3" "3 commits behind origin/main" "as of the last fetch"
expect_warning "the warning names AGENTS.md when it differs" "AGENTS.md"
case "$out" in
  *'"systemMessage":"'*'3 commits behind origin/main'*'"hookSpecificOutput"'*'"additionalContext":"'*'3 commits behind origin/main'*) pass "both the person and the model get the count" ;;
  *) bad "both the person and the model get the count: $out" ;;
esac
after="$(state "$work/behind-agents")"
if [ "$before" = "$after" ]; then pass "HEAD, status, AGENTS.md and index unchanged"; else bad "state changed: before=$before after=$after"; fi

# Behind by 3, AGENTS.md the same.
upstream "$work/up-same"
behind_clone "$work/up-same" "$work/behind-same"
run "$work/behind-same"
expect_warning "behind by 3 with the same AGENTS.md warns" "3 commits behind origin/main"
expect_lacks "the warning does not name AGENTS.md when it is the same" "AGENTS.md"

# AGENTS.md only on origin/main.
upstream "$work/up-only"
gitq clone -q "$work/up-only" "$work/only"
(cd "$work/only" && gitq reset -q --hard HEAD~3 && gitq rm -q AGENTS.md && gitq commit -q -m "drop agents")
run "$work/only"
expect_warning "AGENTS.md missing in HEAD but present on origin/main counts as different" "3 commits behind origin/main" "AGENTS.md"

# Up to date.
gitq clone -q "$work/up-agents" "$work/current"
before="$(state "$work/current")"
run "$work/current"
expect_quiet "up to date gives no output"
after="$(state "$work/current")"
if [ "$before" = "$after" ]; then pass "up to date: state unchanged"; else bad "up to date: state changed"; fi

# Ahead of origin/main but not behind.
gitq clone -q "$work/up-agents" "$work/ahead"
(cd "$work/ahead" && gitq commit -q --allow-empty -m local)
run "$work/ahead"
expect_quiet "ahead and not behind gives no output"

# No origin/main.
new_repo "$work/noremote" 2
run "$work/noremote"
expect_warning "no origin/main says cannot compare" "cannot compare"
expect_lacks "no origin/main gives no count" "commits behind"

# A tag named origin/main is not the remote-tracking ref.
new_repo "$work/tagged" 2
(cd "$work/tagged" && gitq tag origin/main HEAD~1)
run "$work/tagged"
expect_warning "a tag named origin/main still says cannot compare" "cannot compare"
expect_lacks "a tag named origin/main gives no count" "commits behind"

# Shallow clone.
gitq clone -q --depth 1 "$(file_url "$work/up-agents")" "$work/shallow"
if [ "$(git -C "$work/shallow" rev-parse --is-shallow-repository)" = true ]; then
  pass "the shallow fixture is shallow"
else
  bad "the shallow fixture is not shallow"
fi
run "$work/shallow"
expect_warning "a shallow clone says cannot compare" "cannot compare"
expect_lacks "a shallow clone gives no count" "commits behind"

# No merge base: origin/main points at an unrelated commit.
new_repo "$work/unrelated" 2
(
  cd "$work/unrelated"
  orphan="$(gitq commit-tree "$(git mktree </dev/null)" -m orphan)"
  git update-ref refs/remotes/origin/main "$orphan"
)
run "$work/unrelated"
expect_warning "no merge base says cannot compare" "cannot compare"
expect_lacks "no merge base gives no count" "commits behind"

# Detached HEAD.
behind_clone "$work/up-agents" "$work/detached"
(cd "$work/detached" && gitq checkout -q --detach HEAD)
run "$work/detached"
expect_warning "detached HEAD behind by 3 warns" "3 commits behind origin/main"

# Started from a subdirectory.
mkdir -p "$work/behind-agents/sub/dir"
run "$work/behind-agents/sub/dir"
expect_warning "a subdirectory start warns like the root" "3 commits behind origin/main" "AGENTS.md"

# Linked worktree.
(cd "$work/behind-agents" && gitq worktree add -q --detach "$work/linked" HEAD)
run "$work/linked"
expect_warning "a linked worktree warns" "3 commits behind origin/main"

# Not a git repository.
mkdir -p "$work/plain"
run "$work/plain"
expect_quiet "not a git repository gives no output"

exit "$fail"
