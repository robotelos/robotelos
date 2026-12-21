#!/usr/bin/env bash
#
# Create a fresh Systems42 requirements wiki from this one, or refresh the
# method files of an existing one — without ever copying project content
# (DR-031, resolving ISS-006).
#
#   _system/scripts/new-project.sh new     <target-dir> --name "<System>" [--tagline "<one line>"] [--language <code>] [--no-git]
#   _system/scripts/new-project.sh sync    <target-dir> [--force]
#   _system/scripts/new-project.sh harvest <target-dir> [--out <patch-file>]
#   _system/scripts/new-project.sh migrate-decisions <target-dir>
#   _system/scripts/new-project.sh migrate-requirements <target-dir>
#   _system/scripts/new-project.sh migrate-domain-terms <target-dir>
#   _system/scripts/new-project.sh migrate-stereotypes <target-dir>
#   _system/scripts/new-project.sh migrate-keys <target-dir>
#   _system/scripts/new-project.sh migrate-roadmap <target-dir> [--preview]
#
# `new`  copies the PRODUCT paths (schema, templates, anchors, workflows,
#        skills, dashboard, docs) into an empty <target-dir>, resets the
#        project files (wiki/, raw/, wiki.yaml, index.md), starts the
#        project's own README.md (a copy of this one), CHANGELOG.md (empty),
#        Makefile and .gitignore, installs the launcher dashboard.sh of the
#        dashboard release it pins, and makes an initial git commit.
#        `--language` sets the project language in wiki.yaml (ISO 639-1,
#        default en): pages are captured in it (meta#65).
# `sync` re-copies the product paths into an existing project so that method
#        fixes made here flow forward. It never touches wiki/, raw/, wiki.yaml,
#        index.md, README.md, CHANGELOG.md, Makefile, .gitignore, nor an older project's log.md (decision records are wiki content, so they never
#        travel either way), and keeps skills and docs the project added.
#        It stops when wiki.yaml names no `language:`, so a project whose
#        language is recorded only in a file sync replaces sets it first.
#        It replaces dashboard.sh with the launcher of the dashboard release
#        the project pins (meta#132).
#        A project's own stereotypes stay in custom/stereotypes/ and
#        custom/templates/.
#        It overwrites (and, in the mirrored folders, deletes) the project's
#        product files, so it refuses when a file it would change has
#        uncommitted changes or is ignored by git (inside a submodule too), or
#        when it would change any file in a project that is not a git
#        repository — that work could not be got back. If one of these checks
#        cannot be completed, it stops rather than guess.
#        Commit it (or `harvest` it first), or pass --force to overwrite anyway.
# `harvest` is the way BACK: it diffs the product paths of a project against
#        this repository and writes a patch you review and `git apply` here,
#        then lists the project's new wiki/ folders (new content types need
#        their folder here) and its own decision records (a method decision
#        among them gets re-recorded here as a DR under the next free number).
#        It writes nothing but the patch.
# `migrate-decisions` upgrades a project spawned before decisions became wiki
#        content: its own ADRs in _system/adr/ become wiki/decisions/DR-NNN
#        (same number), the inherited Systems42 ADRs are dropped, links and the
#        index follow, _system/adr/ goes. Uncommitted, for review. `sync`
#        refuses a project that still has _system/adr/.
# `migrate-requirements` upgrades a project spawned before functional
#        requirements carried `notation:` + `level:` (DR-038): `stereotype:`
#        becomes `notation: agile` + `level:`, and wiki/use-cases/ pages move
#        into wiki/functional-requirements/ in use-case notation, IDs kept.
#        Uncommitted, for review. `sync` refuses a project that still needs it.
# `migrate-stereotypes` upgrades a project to types and stereotypes (DR-044,
#        metamodel 0.5): `notation:` becomes `stereotype:`, `default_notation` becomes
#        `default_stereotypes`, links to old metamodel names are rewritten,
#        and `_templates/` and the old files go. It stops before deleting a
#        file git could not bring back, and at a project's own notations,
#        which no project had. Uncommitted, for review. `sync` refuses a
#        project that still needs it.
# `migrate-keys` upgrades a project's page keys to metamodel 0.6 (meta#140):
#        `short_title` becomes `short-title`, `context_role` `context-role`,
#        `tile_claim` goes (its values are printed), and `dashboard_version`
#        is pinned to the first release that reads 0.6. Run it after
#        migrate-stereotypes. Uncommitted, for review. `sync` refuses a
#        project that still needs it.
# `migrate-roadmap` moves legacy release assignments to the roadmap before
#        syncing metamodel 0.7. `--preview` validates the plan without writing.
#
# Run it from the project you want to copy FROM: every Systems42 instance
# carries this script, so a customised wiki can spawn another in its image.
#
set -euo pipefail

# Robotelos-arc import adaptation: keep the complete upstream MIT notice
# with the code when new and sync copy this entire scripts directory.
# MIT License
#
# Copyright (c) 2026 systems42 contributors
#
# Permission is hereby granted, free of charge, to any person obtaining a copy
# of this software and associated documentation files (the "Software"), to deal
# in the Software without restriction, including without limitation the rights
# to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
# copies of the Software, and to permit persons to whom the Software is
# furnished to do so, subject to the following conditions:
#
# The above copyright notice and this permission notice shall be included in all
# copies or substantial portions of the Software.
#
# THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
# IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
# FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
# AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
# LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
# OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
# SOFTWARE.

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_ROOT="$(cd "$HERE/../.." && pwd)"

# --- the product allow-list ---------------------------------------------------
# Single files, copied as-is. custom/stereotypes/ and custom/templates/
# belong to the project (its own stereotypes, FR-023, DR-044): only the READMEs
# there are product, so the folders are neither mirrored, merged nor harvested.
PRODUCT_FILES=(AGENTS.md CLAUDE.md _system/README.md _system/writing-style.md
               custom/stereotypes/README.md custom/templates/README.md)
# README.md and CHANGELOG.md belong to the project from its first commit on
# (meta#141): `new` copies this README as a start and writes a fresh
# changelog; `sync` and `harvest` never touch either.
# Makefile and .gitignore belong to the project too (meta#132): `new` copies
# them as a start, `sync` adds one only when it is missing.
PROJECT_STARTER_FILES=(Makefile .gitignore)
# The launcher dashboard.sh is developed in systems42-dashboard. `new` and
# `sync` take it from the dashboard release the project pins, never from a
# copy here (meta#132). DASH_LAUNCHER_URL overrides the address, with %s for
# the version (the tests use file://).
LAUNCHER_URL="${DASH_LAUNCHER_URL:-https://raw.githubusercontent.com/systems42-org/systems42-dashboard/v%s/dashboard.sh}"
# Directories owned entirely by the product: mirrored, stale files removed on sync.
PRODUCT_DIRS_MIRROR=(_system/templates _system/anchors _system/metamodel _system/workflows _system/scripts raw/examples)
# Directories the product ships but a project may add to: merged, nothing removed.
# .obsidian carries the vault settings the guide relies on (excluded files, themes);
# workspace.json is gitignored and never travels. Skills live in .agents/skills;
# .claude/skills holds one symlink per skill for Claude Code (DR-037).
PRODUCT_DIRS_MERGE=(docs .agents/skills .claude/skills .obsidian)
# Decision records are wiki content (wiki/decisions/, DR-034): a new project
# inherits none and starts at DR-001; the product states its rules in place.
DR_DIR=wiki/decisions
# Never shipped. Patterns are relative to each rsync'd directory, so the
# anchored '/superpowers/' hits docs/superpowers (this repo's own dev specs and
# plans) and nothing else.
RSYNC_EXCLUDES=(--exclude '/superpowers/' --exclude '.venv/' --exclude '__pycache__/'
                --exclude '*.pyc' --exclude '.pytest_cache/' --exclude '.DS_Store'
                --exclude 'workspace.json' --exclude 'workspace-mobile.json')

usage() { sed -n '2,/^set -euo/p' "${BASH_SOURCE[0]}" | sed '$d' | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }
die()   { echo "new-project.sh: $*" >&2; exit 1; }

copy_product() {  # copy_product <target> <mirror|merge-only>
  local target="$1" mode="$2" p
  for p in "${PRODUCT_FILES[@]}"; do
    mkdir -p "$target/$(dirname "$p")"
    rsync -a "$SRC_ROOT/$p" "$target/$p"
  done
  for p in "${PRODUCT_DIRS_MIRROR[@]}"; do
    [ -d "$SRC_ROOT/$p" ] || continue
    mkdir -p "$target/$p"
    if [ "$mode" = mirror ]; then
      rsync -a --delete "${RSYNC_EXCLUDES[@]}" "$SRC_ROOT/$p/" "$target/$p/"
    else
      rsync -a "${RSYNC_EXCLUDES[@]}" "$SRC_ROOT/$p/" "$target/$p/"
    fi
  done
  # A project from before DR-037 has real skill folders in .claude/skills where
  # the product now ships links; rsync cannot turn a folder into a link, so the
  # product's own copies go first. Skills the project added stay untouched.
  local s
  for s in "$SRC_ROOT"/.claude/skills/*; do
    [ -L "$s" ] || continue
    s="$target/.claude/skills/$(basename "$s")"
    if [ -d "$s" ] && [ ! -L "$s" ]; then rm -rf "$s"; fi
  done
  for p in "${PRODUCT_DIRS_MERGE[@]}"; do
    [ -d "$SRC_ROOT/$p" ] || continue
    mkdir -p "$target/$p"
    rsync -a "${RSYNC_EXCLUDES[@]}" "$SRC_ROOT/$p/" "$target/$p/"
  done
}

# The launcher of dashboard release <version> into <out>. Fails for an empty
# version, for `local`, without curl, or when the download fails.
fetch_launcher() {  # fetch_launcher <version> <out>
  local version="$1" out="$2"
  case "$version" in ""|local) return 1 ;; esac
  command -v curl >/dev/null 2>&1 || return 1
  # shellcheck disable=SC2059  # the address is the format
  curl -fsSL "$(printf "$LAUNCHER_URL" "$version")" -o "$out" 2>/dev/null || return 1
  head -n 1 "$out" | grep -q '^#!' || return 1
  chmod +x "$out"
}

pinned_version() {  # pinned_version <wiki.yaml>
  sed -n 's/^dashboard_version:[[:space:]]*"\{0,1\}\([^"#[:space:]]*\).*/\1/p' "$1" | head -n 1
}

language_problem() {  # language_problem <code> | language_problem --file <wiki.yaml>
  # Prints why the code (or wiki.yaml's language:) is no ISO 639-1 code; empty if it is one.
  # The same check as metamodel-lint.py; without PyYAML it reads the language: line itself.
  python3 - "$HERE" "$@" <<'PY'
import sys
sys.path.insert(0, sys.argv[1])
import metamodel
if sys.argv[2] == "--file":
    text = open(sys.argv[3], encoding="utf-8").read()
    try:
        import yaml
    except ImportError:  # sync runs without PyYAML: read the one top-level line
        import re
        m = re.search(r"^language:[ \t]*(.*?)[ \t]*(?:#.*)?$", text, re.M)
        raw = m[1] if m else ""
        value = raw[1:-1] if raw[:1] in "'\"" and raw[-1:] == raw[:1] and len(raw) > 1 else raw
        unquoted = value == raw
        data = {"language": None if unquoted and value in ("", "null", "~") else
                False if unquoted and value in ("no", "No", "NO", "false", "False", "off", "n") else value}
    else:
        try:
            data = yaml.safe_load(text) or {}
        except yaml.YAMLError as e:
            sys.exit(f"wiki.yaml does not parse: {e}")
    if not isinstance(data, dict) or data.get("language") is None:
        print("names no project language")
        sys.exit()
    code = data["language"]
else:
    code = sys.argv[2]
problem = metamodel.language_code_problem(code)
if problem:
    print(f"language {problem}")
PY
}

ensure_starter_files() {  # ensure_starter_files <target>: add a missing Makefile or .gitignore
  local p
  for p in "${PROJECT_STARTER_FILES[@]}"; do
    if [ -f "$SRC_ROOT/$p" ] && [ ! -e "$1/$p" ]; then
      cp "$SRC_ROOT/$p" "$1/$p"
      echo "  added $p"
    fi
  done
}

# --- what a sync would change -------------------------------------------------
# sync's safety check needs the files copy_product would create, overwrite or
# delete. It compares contents itself instead of reading rsync's dry-run
# output: that output differs between GNU rsync and Apple's openrsync (macOS
# reports deletions without the itemize column and lists unchanged single
# files as transfers), and a guard that misreads it either deletes unprotected
# work or blocks a sync that would change nothing.

# True when <path> (relative to a copied folder) matches RSYNC_EXCLUDES —
# such files are neither copied nor deleted. Keep the two lists together.
is_excluded() {  # is_excluded <path relative to the copied folder>
  local rel="$1" part n i=0 IFS=/
  case "$rel" in superpowers/*) return 0 ;; esac          # '/superpowers/' (anchored)
  set -f; set -- $rel; set +f
  n=$#
  for part; do
    i=$((i + 1))
    case "$part" in .DS_Store|workspace.json|workspace-mobile.json|*.pyc) return 0 ;; esac
    if [ "$i" -lt "$n" ]; then                             # folder patterns: '.venv/' …
      case "$part" in .venv|__pycache__|.pytest_cache) return 0 ;; esac
    fi
  done
  return 1
}

# Files and symlinks below <dir>, relative to it, without excluded ones.
list_files() {  # list_files <dir>
  local f
  # prune the excluded folders instead of walking them (a local .venv holds
  # thousands of files); is_excluded still has the final word on every path
  (cd "$1" && find . \( -path ./superpowers -o -name .venv -o -name __pycache__ -o -name .pytest_cache \) \
     -type d -prune -o \( -type f -o -type l \) -print) | sed 's#^\./##' \
    | while IFS= read -r f; do is_excluded "$f" || printf '%s\n' "$f"; done
}

# True when <dst> already is what rsync -a would make of <src>: the same
# symlink target, or a regular file with the same content and the same
# executable bit (rsync -a copies the mode too; git tracks only that bit).
same_entry() {  # same_entry <src> <dst>
  if [ -L "$1" ] || [ -L "$2" ]; then
    [ -L "$1" ] && [ -L "$2" ] && [ "$(readlink "$1")" = "$(readlink "$2")" ]
  else
    [ -f "$2" ] && cmp -s "$1" "$2" || return 1
    if [ -x "$1" ]; then [ -x "$2" ]; else [ ! -x "$2" ]; fi
  fi
}

# What copying the source entry <src> to <target>/<rel> would change, as
# paths relative to <target>. rsync -a puts a real folder at every ancestor
# of <rel>, so a file or symlink sitting at one of them is replaced; a folder
# sitting at <rel> itself is replaced by the file, with everything in it.
entry_changes() {  # entry_changes <src> <target> <rel>
  local src="$1" target="$2" rel="$3" rest="$3" anc="" f
  while [ "${rest#*/}" != "$rest" ]; do
    anc="${anc:+$anc/}${rest%%/*}"
    rest="${rest#*/}"
    if [ -L "$target/$anc" ] || { [ -e "$target/$anc" ] && [ ! -d "$target/$anc" ]; }; then
      printf '%s\n' "$anc"
      return
    fi
  done
  if [ -d "$target/$rel" ] && [ ! -L "$target/$rel" ]; then
    list_files "$target/$rel" | while IFS= read -r f; do printf '%s\n' "$rel/$f"; done
    return
  fi
  same_entry "$src" "$target/$rel" || printf '%s\n' "$rel"
}

# The paths on stdin that are one of the <dirty> paths or lie below one.
# git reports a submodule with uncommitted changes as a single path
# (`docs/patterns`), not as the files inside it.
under_dirty() {  # under_dirty <dirty paths, one per line>  < paths
  DIRTY="$1" awk '
    BEGIN { n = split(ENVIRON["DIRTY"], D, "\n"); for (i = 1; i <= n; i++) if (D[i] != "") dirty[D[i]] = 1 }
    $0 != "" {
      p = $0
      while (1) {
        if (p in dirty) { print $0; next }
        if (index(p, "/") == 0) break
        sub(/\/[^\/]*$/, "", p)
      }
    }'
}

# The paths on stdin (relative to <repo>) that git ignores in <repo>, printed
# with <prefix> in front. Exit 2 when git cannot answer.
check_ignored_in() {  # check_ignored_in <repo> <prefix>  < paths
  local out rc=0 f
  out="$(git -C "$1" -c core.quotePath=false check-ignore --stdin)" || rc=$?
  [ "$rc" -le 1 ] || return 2                  # 0: some ignored, 1: none, else: failed
  [ -z "$out" ] || printf '%s\n' "$out" | while IFS= read -r f; do printf '%s%s\n' "$2" "$f"; done
}

# Those of <path>s (relative to <target>, one per line on stdin) that exist
# in <target> and that git ignores there: `git status` never shows them, and
# git could not bring them back after sync overwrote or deleted them. A path
# inside a submodule is asked of that submodule's repository (the outer one
# refuses to answer for it). Exit 2 when a check cannot be completed.
ignored_existing() {  # ignored_existing <target>  < paths
  local target="$1" f s existing subs pairs
  existing="$(while IFS= read -r f; do
                if [ -n "$f" ] && { [ -e "$target/$f" ] || [ -L "$target/$f" ]; }; then printf '%s\n' "$f"; fi
              done)"
  [ -n "$existing" ] || return 0
  # registered submodules (gitlinks, mode 160000), relative to <target>
  subs="$(git -C "$target" -c core.quotePath=false ls-files --stage -- . \
          | awk -F'\t' '{ split($1, m, " ") } m[1] == "160000" { print $2 }')" || return 2
  # "<submodule>\t<path inside it>", or "\t<path>" outside any submodule
  pairs="$(printf '%s\n' "$existing" | SUBS="$subs" awk '
    BEGIN { n = split(ENVIRON["SUBS"], S, "\n") }
    {
      best = ""
      for (i = 1; i <= n; i++)
        if (S[i] != "" && index($0, S[i] "/") == 1 && length(S[i]) > length(best)) best = S[i]
      print best "\t" (best == "" ? $0 : substr($0, length(best) + 2))
    }')"
  while IFS= read -r s; do
    printf '%s\n' "$pairs" | awk -F'\t' -v s="$s" '$1 == s { print $2 }' \
      | check_ignored_in "$target${s:+/$s}" "${s:+$s/}" || return 2
  done <<EOF
$(printf '%s\n' "$pairs" | cut -f1 | LC_ALL=C sort -u)
EOF
}

# Every file `sync` would create, overwrite or delete in <target>, one per
# line, relative to <target> (duplicates possible). Follows copy_product
# step by step.
changed_paths() {  # changed_paths <target>
  local target="$1" p f s name
  for p in "${PRODUCT_FILES[@]}"; do
    [ -e "$SRC_ROOT/$p" ] || continue
    entry_changes "$SRC_ROOT/$p" "$target" "$p"
  done
  for p in "${PRODUCT_DIRS_MIRROR[@]}" "${PRODUCT_DIRS_MERGE[@]}"; do
    [ -d "$SRC_ROOT/$p" ] || continue
    list_files "$SRC_ROOT/$p" | while IFS= read -r f; do
      entry_changes "$SRC_ROOT/$p/$f" "$target" "$p/$f"
    done
  done
  for p in "${PRODUCT_DIRS_MIRROR[@]}"; do                 # --delete: what the source lacks
    [ -d "$SRC_ROOT/$p" ] && [ -d "$target/$p" ] || continue
    list_files "$target/$p" | while IFS= read -r f; do
      [ -e "$SRC_ROOT/$p/$f" ] || [ -L "$SRC_ROOT/$p/$f" ] || printf '%s\n' "$p/$f"
    done
  done
  for s in "$SRC_ROOT"/.claude/skills/*; do                # real skill folders become links
    [ -L "$s" ] || continue
    name="$(basename "$s")"
    f="$target/.claude/skills/$name"
    if [ -d "$f" ] && [ ! -L "$f" ]; then
      list_files "$f" | sed "s#^#.claude/skills/$name/#"
    fi
  done
}

dr_title() {  # frontmatter "title:" of a decision record, unquoted
  sed -n 's/^title: *//p' "$1" | head -1 | sed -E 's/^"(.*)"$/\1/'
}

write_index() {  # write_index <target>
  local target="$1"
  {
    cat <<'EOF'
# Index

Content catalog, one line per page, grouped by type. The agent updates this on
every capture (`_system/workflows/capture.md`, step 7).

## Domain terms

## Goals

## Stakeholders

## Context

## External interfaces

## Diagrams

## Functional requirements

## Quality requirements

## Constraints

## Resources

## Roadmap

## Building blocks

## Decisions

## Issues

## Sources
EOF
  } > "$target/_system/index.md"
}

write_wiki_yaml() {  # write_wiki_yaml <target> <name> <tagline> <language>
  local target="$1" name="$2" tagline="$3" language="$4" version
  # The new project runs the dashboard release this repository runs.
  version="$(pinned_version "$SRC_ROOT/_system/wiki.yaml")"
  cat > "$target/_system/wiki.yaml" <<EOF
# Project identity for this requirements wiki.
#
# The dashboard reads this file live; edit it and refresh the browser.
system_name: "$name"  # the system whose requirements this vault holds
tagline: "$tagline"  # one line, shown under the name in the dashboard hero
# about: docs/<folder>/README.md  # optional: a page under docs/ shown at /about (hero mark + link)
# about_label: ""                  # optional: link text and page title; empty → "About <system_name>"
# default_stereotypes: {functional-requirement: agile}  # optional: the stereotype new pages get, per type (FR-004)
language: "$language"  # the project language (ISO 639-1): pages are captured in it; templates come from _system/templates/<language>/, else en
# brand: brand/                    # optional: a folder with this wiki's marks, favicon and intro; empty → systems42
dashboard_version: "$version"  # the dashboard release this wiki runs; \`./dashboard.sh update\` names the newest
EOF
}

write_changelog() {  # write_changelog <target> <name> <ref>
  cat > "$1/CHANGELOG.md" <<EOF
# Changelog

What changed in the $2 requirements wiki: its conventions, its setup and each
sync of the method. Changes to requirements are in the git history.
Changes to the method itself are in the changelog of the Systems42 repository
this wiki was created from ($3).

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]
EOF
}

write_dashboard_yaml() {  # write_dashboard_yaml <target>
  cat > "$1/_system/dashboard.yaml" <<'EOF'
# Dashboard settings — written by the dashboard's Configure dialog (facilitator
# only); hand-editable too. Everything is visible unless listed here.
# `hidden` takes area keys (requirements | architecture | commons) and/or
# section IDs (R1-R6, A1-A5, C1-C7) from the Systems42 sections diagram.
hidden: []
EOF
}

cmd_new() {
  local target="" name="" tagline="" language="en" do_git=1
  while [ $# -gt 0 ]; do
    case "$1" in
      --name)    name="${2:-}"; shift 2 ;;
      --tagline) tagline="${2:-}"; shift 2 ;;
      --language) language="${2:-}"; shift 2 ;;
      --no-git)  do_git=0; shift ;;
      -h|--help) usage ;;
      -*)        die "unknown option: $1" ;;
      *)         [ -z "$target" ] || die "unexpected argument: $1"; target="$1"; shift ;;
    esac
  done
  [ -n "$target" ] || die "new: missing <target-dir>"
  [ -n "$name" ]   || die "new: --name is required (the system whose requirements the new wiki holds)"
  local problem
  problem="$(language_problem "$language")" || die "new: could not check --language"
  [ -z "$problem" ] || die "new: --language: $problem; use a two-letter ISO 639-1 code, e.g. en or de"
  if [ -e "$target" ] && [ -n "$(ls -A "$target" 2>/dev/null)" ]; then
    die "new: $target exists and is not empty — use 'sync' to refresh an existing project"
  fi
  mkdir -p "$target"
  target="$(cd "$target" && pwd)"

  echo "Creating $name in $target"
  copy_product "$target" mirror

  local d
  for d in "$SRC_ROOT"/wiki/*/; do
    mkdir -p "$target/wiki/$(basename "$d")"; touch "$target/wiki/$(basename "$d")/.gitkeep"
  done
  for d in raw raw/ingested raw/sources raw/assets; do
    mkdir -p "$target/$d"; touch "$target/$d/.gitkeep"
  done

  local ref="$SRC_ROOT"
  if git -C "$SRC_ROOT" rev-parse --short HEAD >/dev/null 2>&1; then
    ref="$(basename "$SRC_ROOT") @ $(git -C "$SRC_ROOT" rev-parse --short HEAD)"
  fi
  rsync -a "$SRC_ROOT/README.md" "$target/README.md"
  write_changelog "$target" "$name" "$ref"
  write_wiki_yaml "$target" "$name" "$tagline" "$language"
  write_dashboard_yaml "$target"
  write_index "$target"
  ensure_about "$target"
  ensure_starter_files "$target"
  local version
  version="$(pinned_version "$target/_system/wiki.yaml")"
  if ! fetch_launcher "$version" "$target/dashboard.sh"; then
    rsync -a "$SRC_ROOT/dashboard.sh" "$target/dashboard.sh"
    echo "  WARNING: could not download the launcher of dashboard $version; copied this repository's dashboard.sh instead." >&2
    echo "           Replace it later: $0 sync from a machine that reaches GitHub." >&2
  fi

  if [ "$do_git" -eq 1 ]; then
    if [ ! -d "$target/.git" ]; then git -C "$target" init -q; fi
    git -C "$target" add -A
    git -C "$target" -c user.name="${GIT_AUTHOR_NAME:-new-project.sh}" \
                     -c user.email="${GIT_AUTHOR_EMAIL:-new-project@localhost}" \
                     commit -q -m "New project: $name requirements wiki from Systems42 ($ref)" \
                       -m "No decision records are inherited: wiki/decisions/ starts empty and this project's own decisions start at DR-001."
  fi

  cat <<EOF

Done. Next:
  1. cd "$target"
  2. open it in Obsidian and start Claude Code there
  3. tell the agent: "Run the bootstrap workflow"
EOF
}

# Paths of <target> with uncommitted changes (modified, staged, deleted or
# untracked), one per line, relative to <target>; empty when clean. Exit 2
# when <target> is not inside a git work tree, so "clean" and "unknown" differ.
dirty_paths() {  # dirty_paths <target>
  local target="$1" prefix rec skip=0
  git -C "$target" rev-parse --is-inside-work-tree >/dev/null 2>&1 || return 2
  prefix="$(git -C "$target" rev-parse --show-prefix)"   # target may sit below the repo root
  # --ignore-submodules=none overrides `submodule.<name>.ignore` and
  # `diff.ignoreSubmodules`, which would otherwise hide edits inside a submodule
  git -C "$target" status --porcelain -z --untracked-files=all --ignore-submodules=none -- . \
    | while IFS= read -r -d '' rec; do
    if [ "$skip" = 1 ]; then skip=0; continue; fi          # a rename's old path: gone anyway
    case "$rec" in R*|C*) skip=1 ;; esac
    rec="${rec:3}"
    printf '%s\n' "${rec#"$prefix"}"
  done
}

cmd_sync() {  # sync <target-dir> [--force]
  local target="${1:-}" force=0
  [ -n "$target" ] || die "sync: missing <target-dir>"
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --force) force=1; shift ;;
      *) die "sync: unknown option $1" ;;
    esac
  done
  [ -f "$target/_system/wiki.yaml" ] || die "sync: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "sync: target is this project"
  local problem
  problem="$(language_problem --file "$target/_system/wiki.yaml")" || die "sync: could not check the project language in $target/_system/wiki.yaml"
  if [ -n "$problem" ]; then
    die "sync: $target/_system/wiki.yaml $problem (meta#65). Set the language the
wiki's pages are written in, as a two-letter code (ISO 639-1), e.g.
  language: en
If the project records a language elsewhere (a Constraint, custom/conventions.md, or a Language
rule in AGENTS.md, which sync replaces), use that one, and move a rule from AGENTS.md to
custom/conventions.md. Then commit and sync again."
  fi
  if [ -d "$target/_system/adr" ]; then
    die "sync: $target still keeps decisions in _system/adr/, which the synced dashboard no longer reads.
Migrate them first:  $0 migrate-decisions \"$target\"   (then review, commit, and sync again)"
  fi
  local legacy
  if ! legacy="$(python3 "$HERE/migrate-requirements.py" --check "$target")"; then
    die "sync: $target still has functional requirements or use cases in the pre-notation format,
which the synced dashboard and lint no longer read:
$legacy
Migrate them first:  $0 migrate-requirements \"$target\"   (then review, commit, and sync again)"
  fi

  if ! legacy="$(python3 "$HERE/migrate-domain-terms.py" --check "$target")"; then
    die "sync: $target still has legacy glossary or data-model content:
$legacy
Migrate it first:  $0 migrate-domain-terms \"$target\"   (then review, commit, and sync again)"
  fi
  if [ -n "$(find "$target/wiki/activity-models" -name '*.md' 2>/dev/null)" ]; then
    die "sync: $target still has activity models in wiki/activity-models/. The synced metamodel replaces
that type with diagram (meta#102). Move each page to wiki/diagrams/ under the same file name, with
type: diagram, diagram-type, syntax, shows instead of actors and trigger, and its flow as one
diagram block (see the pages there in this repository). Then commit and sync again."
  fi
  if [ -n "$(grep -l '^attribute:' "$target"/wiki/quality-requirements/*.md 2>/dev/null)" ]; then
    die "sync: $target still classifies quality requirements by ISO 25010 attribute:. The synced
metamodel uses Q42 dimensions instead (meta#35). In each page under wiki/quality-requirements/
replace attribute: with dimensions: [...], one or more of reliable, flexible, maintainable,
efficient, usable, safe, secure, suitable, operable (see _system/anchors/q42.md and
https://quality.arc42.org for which dimensions an ISO characteristic belongs to). Then commit
and sync again."
  fi
  if ! legacy="$(python3 "$HERE/migrate-stereotypes.py" --check "$target")"; then
    die "sync: $target still uses notations and the metamodel layout from before metamodel 0.5 (DR-044):
$legacy
Migrate it first:  $0 migrate-stereotypes \"$target\"   (then review, commit, and sync again)"
  fi
  if ! legacy="$(python3 "$HERE/migrate-keys.py" --check "$target")"; then
    die "sync: $target still uses page keys from before metamodel 0.6 (meta#140):
$legacy
Migrate it first:  $0 migrate-keys \"$target\"   (then review, commit, and sync again)"
  fi
  if legacy="$(python3 "$HERE/migrate-roadmap.py" --check "$target")"; then
    :
  elif [ "$?" -eq 1 ]; then
    die "sync: $target still needs the roadmap release migration for metamodel 0.7:
$legacy
Preview it:  $0 migrate-roadmap \"$target\" --preview
Migrate it before syncing the new schema:  $0 migrate-roadmap \"$target\"   (then review, commit, and sync again)"
  else
    die "sync: could not check legacy roadmap release assignments in $target:
$legacy"
  fi

  # sync overwrites the project's copies of the product files and deletes
  # stale ones in the mirrored folders. Method edits made there and not yet
  # committed would be gone for good, so stop unless told otherwise — but only
  # for files this sync would really change: a project's own docs, skills or
  # excluded folders (docs/superpowers/) are never touched and never block.
  # Files git ignores count as uncommitted: git status hides them, and git
  # could not restore them either.
  local launcher version
  launcher="$(mktemp)"
  trap 'rm -f "${launcher:-}"' EXIT   # a refusal below exits through die
  version="$(pinned_version "$target/_system/wiki.yaml")"
  if ! fetch_launcher "$version" "$launcher"; then
    rm -f "$launcher"; launcher=""
  fi
  if [ "$force" -eq 0 ]; then
    local touched dirty at_risk rc=0
    touched="$({ changed_paths "$target" || exit 1
                 if [ -n "$launcher" ] && ! cmp -s "$launcher" "$target/dashboard.sh"; then echo dashboard.sh; fi
               } | LC_ALL=C sort -u)" \
      || die "sync: could not work out which files sync would change in $target"
    dirty="$(dirty_paths "$target")" || rc=$?
    if [ "$rc" -eq 2 ]; then
      if [ -n "$touched" ]; then
        die "sync: $target is not a git repository, and sync would overwrite or delete $(printf '%s\n' "$touched" | wc -l | tr -d ' ') file(s) there
that could not be restored afterwards:
$(printf '%s\n' "$touched" | head -20 | sed 's/^/  /')
Put the project under git and commit first, or run again with --force to overwrite anyway."
      fi
    elif [ "$rc" -ne 0 ]; then
      die "sync: git status failed in $target (exit $rc)"
    else
      local ignored
      ignored="$(printf '%s\n' "$touched" | ignored_existing "$target")" \
        || die "sync: could not check which files in $target git ignores, so sync cannot tell what it would destroy.
Run again with --force to sync anyway."
      at_risk="$({ printf '%s\n' "$touched" | under_dirty "$dirty"; printf '%s\n' "$ignored"; } \
                 | sed '/^$/d' | LC_ALL=C sort -u)"
      if [ -n "$at_risk" ]; then
        die "sync: $target has uncommitted (or git-ignored) files sync would overwrite or delete:
$(printf '%s\n' "$at_risk" | sed 's/^/  /')
Commit them there first (method changes worth keeping: run \`$0 harvest \"$target\"\` before syncing),
or run again with --force to overwrite them."
      fi
    fi
  fi

  echo "Syncing product files from $SRC_ROOT into $target"
  copy_product "$target" mirror
  ensure_type_folders "$target"
  retire_type_folders "$target"
  ensure_about "$target"
  ensure_starter_files "$target"
  if [ -n "$launcher" ]; then
    if ! cmp -s "$launcher" "$target/dashboard.sh"; then
      cp "$launcher" "$target/dashboard.sh" && chmod +x "$target/dashboard.sh"
      echo "  dashboard.sh is now the launcher of dashboard $version"
    fi
    rm -f "$launcher"
  else
    echo "  dashboard.sh unchanged: no launcher for dashboard_version \"${version:-}\" could be downloaded" >&2
  fi
  # sync never deletes under docs/, so a copy the product no longer ships
  # stays; name it, so a project that wants no German knows (meta#65).
  if [ -e "$target/docs/req42" ]; then
    echo "  docs/req42/ is no longer shipped (meta#65): the req42 anchor links the upstream text."
    echo "    Delete it if nobody reads it (git rm -r docs/req42, or rm -r outside git)."
  fi
  echo
  echo "Done. Review with: git -C \"$target\" status"
}

# The attribution of the method (CC BY-SA 4.0, as arc42's "About arc42"): a
# project gets ABOUT-SYSTEMS42.md once. It is no product file, so sync adds it
# when it is missing and never overwrites what the project made of it.
ensure_about() {  # ensure_about <target>
  local about=ABOUT-SYSTEMS42.md
  if [ -f "$SRC_ROOT/$about" ] && [ ! -e "$1/$about" ]; then
    cp "$SRC_ROOT/$about" "$1/$about"
    echo "  added $about (the method's licence and attribution)"
  fi
}

ensure_type_folders() {  # <target>: every content type's wiki folder exists (a new type added since)
  local f folder
  for f in "$1"/_system/metamodel/types/type.*.md; do
    folder="$(sed -n 's/^folder: *//p' "$f" | head -1)"
    [ -n "$folder" ] && [ ! -d "$1/$folder" ] || continue
    mkdir -p "$1/$folder" && touch "$1/$folder/.gitkeep"
    echo "  created $folder/ (new content type)"
  done
}

retire_type_folders() {  # <target>: drop the empty folder of a content type that is gone (meta#102)
  local folder
  for folder in wiki/activity-models; do
    [ -d "$1/$folder" ] || continue
    [ -z "$(find "$1/$folder" -mindepth 1 ! -name .gitkeep -print -quit)" ] || continue
    rm -rf "${1:?}/$folder"
    echo "  removed the empty $folder/ (type replaced by diagram, meta#102)"
  done
}

cmd_harvest() {  # harvest <target-dir> [--out <patch-file>]
  local target="${1:-}" out=""
  [ -n "$target" ] || die "harvest: missing <target-dir>"
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --out) out="${2:-}"; [ -n "$out" ] || die "harvest: --out needs a path"; shift 2 ;;
      *) die "harvest: unknown option $1" ;;
    esac
  done
  [ -f "$target/_system/wiki.yaml" ] || die "harvest: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "harvest: target is this project"

  local slug
  slug="$(sed -n 's/^system_name: *//p' "$target/_system/wiki.yaml" | head -1 | sed 's/#.*//' | tr -d '"' \
          | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9]\{1,\}/-/g; s/^-//; s/-$//')"
  [ -n "$slug" ] || slug="$(basename "$target")"
  [ -n "$out" ] || out="$SRC_ROOT/harvest-$slug-$(date +%Y%m%d).patch"
  case "$out" in /*) ;; *) out="$PWD/$out" ;; esac
  [ -d "$(dirname "$out")" ] || die "harvest: directory for --out does not exist: $(dirname "$out")"

  # Stage the product paths of both sides in a scratch dir — `a` this repository,
  # `b` the project — with the same excludes `new` and `sync` use, then let git
  # diff them, so the patch carries a/ and b/ prefixes and `git apply` (-p1)
  # applies it here. rsync and git both keep a symlink a symlink: the
  # .claude/skills links (DR-037) show up as links, never as a second copy of
  # the skill they point to, which `git apply` would refuse.
  local work; work="$(mktemp -d)"
  # set -e can stop the script anywhere below (a failing rsync); the scratch
  # copy of both sides must not be left behind in $TMPDIR when it does.
  trap "rm -rf '$work'" EXIT
  local side src p rc
  for side in a b; do
    if [ "$side" = a ]; then src="$SRC_ROOT"; else src="$target"; fi
    for p in "${PRODUCT_FILES[@]}"; do
      [ -e "$src/$p" ] || continue
      mkdir -p "$work/$side/$(dirname "$p")"
      rsync -a "$src/$p" "$work/$side/$p"
    done
    for p in "${PRODUCT_DIRS_MIRROR[@]}" "${PRODUCT_DIRS_MERGE[@]}"; do
      [ -d "$src/$p" ] || continue
      mkdir -p "$work/$side/$p"
      rsync -a "${RSYNC_EXCLUDES[@]}" "$src/$p/" "$work/$side/$p/"
    done
    # retired (meta#65): a project synced before keeps its copy; harvesting
    # it must not bring the copy back here
    rm -rf "$work/$side/docs/req42"
  done
  # Diff into the scratch dir first: `git diff` exits 1 for "there are
  # differences", which a failed redirect into an unwritable $out would also
  # return, and a half-written patch must never look like a finished one.
  rc=0
  (cd "$work" && git diff --no-index --no-prefix --binary --no-renames --no-color \
                  --no-ext-diff --no-textconv a b > "$work/harvest.patch") || rc=$?
  [ "$rc" -le 1 ] || die "harvest: git diff failed (exit $rc)"
  cp "$work/harvest.patch" "$out" || die "harvest: cannot write $out"
  rm -rf "$work"
  trap - EXIT
  local n_files; n_files="$(grep -c '^diff --git ' "$out" || true)"

  # New content types need their wiki/ folder here, or the next `new` lacks it.
  local d n folders=()
  for d in "$target"/wiki/*/; do
    [ -d "$d" ] || continue
    n="$(basename "$d")"
    [ -d "$SRC_ROOT/wiki/$n" ] || folders+=("$n")
  done

  # The project's own decision records: a method decision among them gets
  # re-recorded here as a DR; decisions about the project's system stay there.
  local f id drs=() next=0
  for f in "$SRC_ROOT/$DR_DIR"/DR-*.md; do
    [ -e "$f" ] || continue
    id="$(basename "$f" | cut -c4-6)"
    [ "$((10#$id))" -gt "$next" ] && next="$((10#$id))"
  done
  next="$((next + 1))"
  for f in "$target/$DR_DIR"/DR-*.md; do
    [ -e "$f" ] || continue
    drs+=("$(basename "$f" .md) — $(dr_title "$f")")
  done

  echo "Harvesting method changes from $target into $SRC_ROOT"
  echo
  if [ "$n_files" -gt 0 ]; then
    echo "Patch: $out ($n_files file(s) differ on the product paths)"
    echo "  review it, then apply here:  git apply --3way \"$out\""
    echo "  (dry run first:              git apply --check \"$out\")"
  else
    rm -f "$out"
    echo "No differences on the product paths — nothing to patch."
  fi
  if [ "${#folders[@]}" -gt 0 ]; then
    echo
    echo "wiki/ folders the project has and this repository lacks (new content types?):"
    for n in "${folders[@]}"; do
      echo "  wiki/$n/   →  mkdir -p wiki/$n && touch wiki/$n/.gitkeep   (plus its type page and template, AGENTS.md row, catalog entry)"
    done
  fi
  if [ "${#drs[@]}" -gt 0 ]; then
    echo
    echo "The project's decision records — re-record any method decision here as DR-$(printf '%03d' "$next") onward, citing its origin:"
    printf '  %s\n' "${drs[@]}"
  fi
  echo
  echo "After applying: record the decision behind a schema change, open a PR (AGENTS.md commit policy), then"
  echo "  $0 sync \"$target\"   # so the project matches again"
}

cmd_migrate_decisions() {  # migrate-decisions <target-dir>
  local target="${1:-}"
  [ -n "$target" ] || die "migrate-decisions: missing <target-dir>"
  [ -f "$target/_system/wiki.yaml" ] || die "migrate-decisions: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "migrate-decisions: target is this project"
  command -v python3 >/dev/null || die "migrate-decisions: python3 is required"
  python3 "$HERE/migrate-decisions.py" "$target"
  echo
  echo "Review with: git -C \"$target\" status   — then commit there and run sync."
}

cmd_migrate_requirements() {  # migrate-requirements <target-dir>
  local target="${1:-}"
  [ -n "$target" ] || die "migrate-requirements: missing <target-dir>"
  [ -f "$target/_system/wiki.yaml" ] || die "migrate-requirements: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "migrate-requirements: target is this project"
  command -v python3 >/dev/null || die "migrate-requirements: python3 is required"
  python3 "$HERE/migrate-requirements.py" "$target"
  echo
  echo "Review with: git -C \"$target\" status   — then commit there and run sync."
}

cmd_migrate_domain_terms() {
  local target="${1:-}"
  [ -n "$target" ] || die "migrate-domain-terms: missing <target-dir>"
  [ -f "$target/_system/wiki.yaml" ] || die "migrate-domain-terms: target is not a Systems42 project"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "migrate-domain-terms: target is this project"
  python3 "$HERE/migrate-domain-terms.py" "$target"
}

cmd_migrate_stereotypes() {  # migrate-stereotypes <target-dir>
  local target="${1:-}"
  [ -n "$target" ] || die "migrate-stereotypes: missing <target-dir>"
  [ -f "$target/_system/wiki.yaml" ] || die "migrate-stereotypes: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "migrate-stereotypes: target is this project"
  command -v python3 >/dev/null || die "migrate-stereotypes: python3 is required"
  python3 "$HERE/migrate-stereotypes.py" "$target"
}

cmd_migrate_keys() {  # migrate-keys <target-dir>
  local target="${1:-}"
  [ -n "$target" ] || die "migrate-keys: missing <target-dir>"
  [ -f "$target/_system/wiki.yaml" ] || die "migrate-keys: $target is not a Systems42 project (no _system/wiki.yaml)"
  target="$(cd "$target" && pwd)"
  [ "$target" != "$SRC_ROOT" ] || die "migrate-keys: target is this project"
  command -v python3 >/dev/null || die "migrate-keys: python3 is required"
  python3 "$HERE/migrate-keys.py" "$target"
}

cmd_migrate_roadmap() {  # migrate-roadmap <target-dir> [--preview]
  [ "$#" -gt 0 ] || die "migrate-roadmap: missing <target-dir>"
  python3 "$HERE/migrate-roadmap.py" "$@"
}

case "${1:-}" in
  new)     shift; cmd_new "$@" ;;
  sync)    shift; cmd_sync "$@" ;;
  harvest) shift; cmd_harvest "$@" ;;
  migrate-decisions) shift; cmd_migrate_decisions "$@" ;;
  migrate-requirements) shift; cmd_migrate_requirements "$@" ;;
  migrate-domain-terms) shift; cmd_migrate_domain_terms "$@" ;;
  migrate-stereotypes) shift; cmd_migrate_stereotypes "$@" ;;
  migrate-keys) shift; cmd_migrate_keys "$@" ;;
  migrate-roadmap) shift; cmd_migrate_roadmap "$@" ;;
  -h|--help|"") usage ;;
  *) die "unknown command: $1 (expected new|sync|harvest|migrate-decisions|migrate-requirements|migrate-domain-terms|migrate-stereotypes|migrate-keys|migrate-roadmap)" ;;
esac
