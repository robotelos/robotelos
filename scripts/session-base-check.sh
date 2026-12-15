#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# SessionStart hook (.claude/settings.json, issue robotelos/robotelos#504): warns when HEAD is behind origin/main.
# Read-only: it never fetches and never writes (no checkout, no status, no diff). It compares HEAD with the
# remote-tracking ref refs/remotes/origin/main as last fetched.
#   up to date (or only ahead)                  -> no output
#   behind                                      -> one JSON line naming the count, and AGENTS.md if it differs
#   no origin/main, shallow clone, no merge base -> one JSON line saying the base cannot be compared
#   not inside a git work tree                  -> no output
# Always exits 0, so the session starts in every case.
# Test: scripts/session-base-check_test.sh (make session-base-check-test).

set -u
export GIT_OPTIONAL_LOCKS=0
base_ref="refs/remotes/origin/main"

# emit MESSAGE: one SessionStart hook object. MESSAGE is built only from the fixed texts below and a
# validated number, so it holds no quote or backslash and needs no JSON escaping.
emit() {
  printf '{"systemMessage":"%s","hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$1" "$1"
  exit 0
}

cannot() {
  emit "Base check: cannot compare this checkout with origin/main ($1). The checkout may be behind main; nothing was changed."
}

[ "$(git rev-parse --is-inside-work-tree 2>/dev/null)" = true ] || exit 0

git rev-parse -q --verify 'HEAD^{commit}' >/dev/null 2>&1 || cannot "HEAD has no commit"
git rev-parse -q --verify "$base_ref^{commit}" >/dev/null 2>&1 || cannot "no origin/main ref"
[ "$(git rev-parse --is-shallow-repository 2>/dev/null)" = false ] || cannot "shallow clone"
git merge-base HEAD "$base_ref" >/dev/null 2>&1 || cannot "no common history"

behind="$(git rev-list --count "HEAD..$base_ref" 2>/dev/null)" || cannot "git rev-list failed"
case "$behind" in
  '' | *[!0-9]*) cannot "unexpected commit count" ;;
esac
[ "$behind" -eq 0 ] && exit 0

unit=commits
[ "$behind" -eq 1 ] && unit=commit
msg="Base check: this checkout is $behind $unit behind origin/main (as of the last fetch; nothing was fetched or changed)."
here_agents="$(git rev-parse -q --verify 'HEAD:AGENTS.md' 2>/dev/null)"
main_agents="$(git rev-parse -q --verify "$base_ref:AGENTS.md" 2>/dev/null)"
if [ "$here_agents" != "$main_agents" ]; then
  msg="$msg AGENTS.md differs from origin/main, so the instructions read here may be outdated."
fi
emit "$msg"
