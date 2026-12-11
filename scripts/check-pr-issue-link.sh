#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Checks that a pull request names its issue in the title and the body.
# Inputs (environment): PR_TITLE, PR_BODY, PR_HEAD_REF, PR_AUTHOR, PR_LABELS (comma separated).
# Convention: the "github-pr-workflow" skill and AGENTS.md.
#   branch: <type>/<issue>-<slug>
#   title:  type(scope): subject (#issue)   (type equals the branch prefix)
#   body:   Closes|Refs robotelos/robotelos#issue (or the issue URL)
# A docs pull request may omit the number, or carry the no-issue label, and then
# needs no body link. The label exempts nothing else.
#
# Pull requests created before the cutoff are not checked, so the many PRs that
# were open when the rule was introduced do not start failing. Both timestamps
# are UTC in the same fixed format, so a string comparison orders them.
set -u

cutoff="2026-12-08T00:00:00Z"
created_at="${PR_CREATED_AT:-}"
if [[ -n "$created_at" && "$created_at" < "$cutoff" ]]; then
  echo "pr-issue-link: skipped, this pull request was created ${created_at}, before the rule started (${cutoff})"
  exit 0
fi

# Dependabot pull requests carry the bot's own title and no issue, and the bot
# cannot follow the convention. They are exempt when the author is the bot and the
# branch has the prefix Dependabot uses; a branch name alone exempts nothing.
if [[ "${PR_AUTHOR:-}" == "dependabot[bot]" && "${PR_HEAD_REF:-}" == dependabot/* ]]; then
  echo "pr-issue-link: skipped, Dependabot pull requests need no issue link"
  exit 0
fi

repo="robotelos/robotelos"
types="feat|fix|refactor|perf|test|docs|ci|chore"
scopes="cli|control-plane|data-plane|mcp|ui|e2e"

title="${PR_TITLE:-}"
body="${PR_BODY:-}"
head_ref="${PR_HEAD_REF:-}"
labels=",${PR_LABELS:-},"

errors=()

# Title: type(scope): subject
title_type=""
head_re="^(${types})(\((${scopes})\))?: [^ ].*"
type_re="^([a-z]+)(\(([^)]*)\))?: "
if [[ "$title" =~ $head_re ]]; then
  title_type="${title%%[(:]*}"
elif [[ "$title" =~ $type_re ]]; then
  t="${BASH_REMATCH[1]}"
  s="${BASH_REMATCH[3]}"
  if [[ ! "$t" =~ ^(${types})$ ]]; then
    errors+=("unknown type '${t}': use one of ${types//|/, }")
  fi
  if [[ -n "$s" && ! "$s" =~ ^(${scopes})$ ]]; then
    errors+=("unknown scope '${s}': use one of ${scopes//|/, }, or leave the scope out")
  fi
  [[ ${#errors[@]} -eq 0 ]] && errors+=("title must read 'type(scope): subject (#issue)'")
else
  errors+=("title must start with 'type(scope): ' where type is one of ${types//|/, } and scope (optional) is one of ${scopes//|/, }")
fi

# Type must equal the head branch prefix.
if [[ -n "$title_type" ]]; then
  branch_type="${head_ref%%/*}"
  if [[ "$head_ref" != */* || "$branch_type" != "$title_type" ]]; then
    errors+=("title type '${title_type}' does not match the branch '${head_ref}': name the branch '${title_type}/<issue>-<slug>'")
  fi
fi

# Issue number in the title.
title_num=""
num_re=' \(#([0-9]+)\)$'
if [[ "$title" =~ $num_re ]]; then
  title_num="${BASH_REMATCH[1]}"
fi

# Docs-only exemption: docs type, and no number or the no-issue label.
exempt=false
if [[ "$title_type" == "docs" ]]; then
  if [[ -z "$title_num" || "$labels" == *",no-issue,"* ]]; then
    exempt=true
  fi
fi

if [[ "$exempt" == false ]]; then
  if [[ -z "$title_num" ]]; then
    errors+=("title must end with the issue number, for example '(#151)'; only a docs pull request may omit it")
  fi

  # Every issue the body closes or refers to, in either link form.
  link_re="(^|[^[:alnum:]])(closes|refs):? (${repo}#[0-9]+|https://github\.com/${repo}/issues/[0-9]+)"
  linked=$(printf '%s\n' "$body" | tr -d '\r' \
    | grep -Eio "$link_re" \
    | grep -Eo '[0-9]+$' || true)
  if [[ -z "$linked" ]]; then
    errors+=("body must contain 'Closes ${repo}#<n>' or 'Refs ${repo}#<n>' (or the issue URL after Closes or Refs)")
  elif [[ -n "$title_num" ]] && ! grep -qx "$title_num" <<<"$linked"; then
    errors+=("title says (#${title_num}) but the body links ${linked//$'\n'/, }: they must name the same issue")
  fi
fi

if ((${#errors[@]} > 0)); then
  echo "pr-issue-link: this pull request does not follow the convention:"
  for e in "${errors[@]}"; do
    echo "  - $e"
  done
  echo "Example: branch fix/151-revocation-writer-fence, title 'fix(data-plane): cancel blocked writes after revocation (#151)'"
  echo "See .claude/skills/github-pr-workflow/SKILL.md"
  exit 1
fi

echo "pr-issue-link: ok"
