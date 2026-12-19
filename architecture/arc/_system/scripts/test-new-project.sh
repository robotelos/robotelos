#!/usr/bin/env bash
#
# Smoke test for new-project.sh (DR-031). Plain bash asserts, no runner.
#
#   _system/scripts/test-new-project.sh
#
# Creates a fresh project in a temp dir, checks that only the product shipped
# (no wiki pages, no raw sources, no project identity), then plants project
# content, syncs, and checks the project content survived while method files
# were refreshed.
#
set -uo pipefail   # no -e: a failing [ ] must reach check(), not abort the run

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_ROOT="$(cd "$HERE/../.." && pwd)"
SCRIPT="$HERE/new-project.sh"

TMP="$(mktemp -d "${TMPDIR:-/tmp}/new-project-test.XXXXXX")"
trap '[ -n "${KEEP_TMP:-}" ] || rm -rf "$TMP"' EXIT
TARGET="$TMP/foo-shop"

failures=0
check() {  # check <condition-exit-code> <message>
  if [ "$1" -eq 0 ]; then echo "  ok   $2"; else echo "  FAIL $2"; failures=$((failures + 1)); fi
}
# Portable "directory holds nothing but .gitkeep".
only_gitkeep() { [ -z "$(find "$1" -mindepth 1 ! -name .gitkeep -print -quit)" ]; }

# The launcher comes from the dashboard release a project pins (meta#132):
# serve a stand-in for the pinned release from files, so no test needs GitHub.
PIN="$(sed -n 's/^dashboard_version:[[:space:]]*"\{0,1\}\([^"#[:space:]]*\).*/\1/p' "$SRC_ROOT/_system/wiki.yaml" | head -n 1)"
mkdir -p "$TMP/launchers/v$PIN"
printf '#!/usr/bin/env bash\n# launcher of dashboard %s\n' "$PIN" > "$TMP/launchers/v$PIN/dashboard.sh"
export DASH_LAUNCHER_URL="file://$TMP/launchers/v%s/dashboard.sh"

echo "== new"
cp "$SRC_ROOT/_system/wiki.yaml" "$TMP/src-wiki.yaml"
"$SCRIPT" new "$TARGET" --name "Foo Shop" --tagline "Buy foo, fast." >"$TMP/new.out" 2>&1 \
  || { cat "$TMP/new.out"; echo "new-project.sh new failed"; exit 1; }

# product shipped
for p in AGENTS.md CLAUDE.md README.md CHANGELOG.md Makefile dashboard.sh .gitignore _system/README.md _system/writing-style.md \
         _system/templates/en/template.goal.md _system/metamodel/types/type.goal.md _system/anchors/req42.md _system/workflows/bootstrap.md \
         _system/workflows/capture.md \
         _system/scripts/new-project.sh .agents/skills/capture/SKILL.md \
         .agents/skills/grill-requirements/SKILL.md .agents/skills/new-project/SKILL.md \
         .claude/skills/capture/SKILL.md .claude/skills/grill-requirements/SKILL.md docs/GETTING-STARTED.md docs/patterns/README.md \
         .obsidian/app.json; do
  [ -e "$TARGET/$p" ]; check $? "ships $p"
done
cmp -s "$SRC_ROOT/AGENTS.md" "$TARGET/AGENTS.md"; check $? "AGENTS.md is byte-identical to the source"
cmp -s "$SRC_ROOT/CLAUDE.md" "$TARGET/CLAUDE.md"; check $? "CLAUDE.md is byte-identical to the source"
cmp -s "$SRC_ROOT/_system/writing-style.md" "$TARGET/_system/writing-style.md"; check $? "writing style is byte-identical to the source"
cmp -s "$SRC_ROOT/README.md" "$TARGET/README.md"; check $? "new starts the project's README from the source's"
grep -q '^## \[Unreleased\]$' "$TARGET/CHANGELOG.md" && grep -q 'Foo Shop' "$TARGET/CHANGELOG.md" \
  && [ "$(grep -c '^## ' "$TARGET/CHANGELOG.md")" -eq 1 ]
check $? "new writes a fresh CHANGELOG.md, not the source's history (meta#141)"
# the method's attribution, as arc42's "About arc42"; the licence files stay in the source
cmp -s "$SRC_ROOT/ABOUT-SYSTEMS42.md" "$TARGET/ABOUT-SYSTEMS42.md"; check $? "new writes ABOUT-SYSTEMS42.md"
[ ! -e "$TARGET/LICENSE" ] && [ ! -e "$TARGET/LICENSE-MIT" ] && [ ! -e "$TARGET/LICENSE-CC-BY-SA-4.0" ]
check $? "new ships no LICENSE files"
# Skills live once in .agents/skills; Claude Code reaches each through a link (DR-037).
for s in "$SRC_ROOT"/.agents/skills/*/; do
  s="$(basename "$s")"
  [ -L "$TARGET/.claude/skills/$s" ] && [ "$(readlink "$TARGET/.claude/skills/$s")" = "../../.agents/skills/$s" ]
  check $? ".claude/skills/$s is a link to .agents/skills/$s"
done
[ -x "$TARGET/dashboard.sh" ]; check $? "dashboard.sh stays executable"
cmp -s "$TMP/launchers/v$PIN/dashboard.sh" "$TARGET/dashboard.sh"; check $? "new installs the launcher of the pinned dashboard release (meta#132)"
cmp -s "$SRC_ROOT/Makefile" "$TARGET/Makefile" && cmp -s "$SRC_ROOT/.gitignore" "$TARGET/.gitignore"
check $? "new starts the project's Makefile and .gitignore as copies"
[ ! -e "$TARGET/meta.mk" ]; check $? "no meta.mk (project wikis get no new/sync/harvest targets)"
make -C "$TARGET" help 2>/dev/null | grep -q "make clean" && ! make -C "$TARGET" help 2>/dev/null | grep -q "make sync"
check $? "project 'make help' lists clean, not sync"
[ ! -e "$TARGET/_system/adr" ]; check $? "no _system/adr/ (decisions are wiki content, DR-034)"
[ -d "$TARGET/wiki/decisions" ] && only_gitkeep "$TARGET/wiki/decisions"; check $? "wiki/decisions exists and is empty"
[ -e "$TARGET/_system/templates/en/template.decision-record.md" ]; check $? "ships the decision-record template"
[ -e "$TARGET/_system/templates/en/template.resource.md" ] && grep -q '^## Resources$' "$TARGET/_system/index.md"
check $? "new ships the resource template and an empty index section for resources"
[ ! -e "$TARGET/_templates" ]; check $? "ships no _templates/ (DR-044)"
[ -e "$TARGET/_system/anchors/madr.md" ]; check $? "ships the MADR anchor"
# Shipped Markdown states its rules in place and links no decision of this
# repository (DR-034): a [[DR- link would dangle or hit the project's own DR.
[ -z "$(grep -rlE '\[\[(DR-[0-9]{3}|ADR-[0-9]{4}|00[0-9]{2}-)' --include='*.md' "$TARGET" --exclude-dir=wiki --exclude-dir=.git --exclude=decision-record.md)" ]
check $? "no shipped Markdown links a decision record"

# project content NOT shipped
[ ! -e "$TARGET/docs/superpowers" ]; check $? "docs/superpowers (meta's own dev specs) not shipped"
[ ! -e "$TARGET/.obsidian/workspace.json" ]; check $? "Obsidian workspace state not shipped"
[ ! -e "$TARGET/_system/apps" ]; check $? "no dashboard code shipped (the launcher pulls a release)"
grep -q '^dashboard_version: "[0-9]' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml names the dashboard release"
grep -qF '`./dashboard.sh update` names the newest' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml keeps its comment as written (no command run)"
cmp -s "$TMP/src-wiki.yaml" "$SRC_ROOT/_system/wiki.yaml"; check $? "new leaves the source repository's wiki.yaml alone"
[ -z "$(find "$TARGET" -name __pycache__ -print -quit)" ]; check $? "no __pycache__ shipped"
for d in $(cd "$SRC_ROOT/wiki" && ls -d */); do
  d="${d%/}"
  [ -d "$TARGET/wiki/$d" ] && only_gitkeep "$TARGET/wiki/$d"; check $? "wiki/$d exists and is empty"
done
[ -d "$TARGET/raw/ingested" ] && only_gitkeep "$TARGET/raw/ingested"; check $? "raw/ingested exists and is empty"
[ -d "$TARGET/raw/sources" ]  && only_gitkeep "$TARGET/raw/sources";  check $? "raw/sources exists and is empty"
[ -d "$TARGET/raw/assets" ]   && only_gitkeep "$TARGET/raw/assets";   check $? "raw/assets exists and is empty"
[ -z "$(find "$TARGET/raw" -maxdepth 1 -type f ! -name .gitkeep -print -quit)" ]; check $? "raw/ inbox is empty"
[ "$(ls -A "$TARGET/custom/stereotypes")" = "README.md" ] && [ "$(ls -A "$TARGET/custom/templates")" = "README.md" ]
check $? "custom/stereotypes and custom/templates ship only their READMEs"
[ ! -e "$TARGET/custom/conventions.md" ]; check $? "new ships no custom/conventions.md (meta#142)"
[ ! -e "$TARGET/_system/notations" ]; check $? "no _system/notations in a new project (meta#96)"
[ -z "$(grep -rl -E '\[\[(GOAL|STK|GLO|SRC|ISS|FR|QR|CON|CTX|EIF|DM|AM|UC|DR)-[0-9]{3}' "$TARGET/_system/index.md" 2>/dev/null)" ]
check $? "index carries no page links from the source project"
[ ! -e "$TARGET/_system/log.md" ]; check $? "no log.md in a new project (meta#95)"

# project identity reset
grep -q '^system_name: "Foo Shop"' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml names the new system"
grep -q '^tagline: "Buy foo, fast."' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml carries the tagline"
! grep -q 'Systems42' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml no longer says Systems42"
grep -q '^language: "en" ' "$TARGET/_system/wiki.yaml"; check $? "wiki.yaml names the project language, en by default (meta#65)"
"$SCRIPT" new "$TMP/de-shop" --name "De Shop" --language de --no-git >/dev/null 2>&1 \
  && grep -q '^language: "de" ' "$TMP/de-shop/_system/wiki.yaml"
check $? "new --language de writes language: de"
"$SCRIPT" new "$TMP/no-shop" --name "No Shop" --language no --no-git >/dev/null 2>&1 \
  && python3 "$TMP/no-shop/_system/scripts/metamodel-lint.py" >"$TMP/no-lint.out" 2>&1 && ! grep -q 'wiki.yaml' "$TMP/no-lint.out"
check $? "new --language no writes Norwegian as a string the lint accepts"
for bad in german zz; do
  ! "$SCRIPT" new "$TMP/bad-lang" --name "Bad" --language "$bad" --no-git >/dev/null 2>&1 && [ ! -e "$TMP/bad-lang" ]
  check $? "new refuses --language $bad, which is no ISO 639-1 code, before creating anything"
done
[ -f "$TARGET/_system/dashboard.yaml" ]; check $? "dashboard.yaml created on new"
grep -q '^hidden: \[\]' "$TARGET/_system/dashboard.yaml"; check $? "dashboard.yaml starts with nothing hidden"
for h in "Domain terms" Goals Stakeholders Context "External interfaces" Diagrams \
         "Functional requirements" "Quality requirements" Constraints "Building blocks" Decisions Issues Sources; do
  grep -q "^## $h\$" "$TARGET/_system/index.md"; check $? "index.md has heading '$h'"
done
! grep -q '^- \[' "$TARGET/_system/index.md"; check $? "index.md lists no entries"
! grep -q 'Architecture Decisions\|_system/adr' "$TARGET/_system/index.md"; check $? "index no longer mentions ADRs"

# git
[ -d "$TARGET/.git" ]; check $? "git repository initialised"
[ "$(git -C "$TARGET" rev-list --count HEAD)" -eq 1 ]; check $? "exactly one initial commit"
[ -z "$(git -C "$TARGET" status --porcelain)" ]; check $? "working tree clean after initial commit"

echo "== new refuses a non-empty target"
! "$SCRIPT" new "$TARGET" --name "Again" >/dev/null 2>&1; check $? "refuses to overwrite an existing project"

echo "== sync"
mkdir -p "$TARGET/wiki/goals"
echo "planted" > "$TARGET/wiki/goals/GOAL-001-foo.md"
echo "project-specific edit" >> "$TARGET/CLAUDE.md"
echo "project-specific edit" >> "$TARGET/AGENTS.md"
echo "project-specific edit" >> "$TARGET/_system/writing-style.md"
echo "project's own README" > "$TARGET/README.md"
echo "project's own changelog" > "$TARGET/CHANGELOG.md"
echo "own-target: ; @true" >> "$TARGET/Makefile"
echo ".env" >> "$TARGET/.gitignore"
echo "# edited by hand" >> "$TARGET/dashboard.sh"
# a project from before DR-037: a real skill folder where a link now belongs
rm "$TARGET/.claude/skills/capture" && mkdir -p "$TARGET/.claude/skills/capture" \
  && echo "old copy" > "$TARGET/.claude/skills/capture/SKILL.md"
mkdir -p "$TARGET/wiki/decisions"
printf -- '---\nid: DR-001\ntitle: "Own decision"\n---\n' > "$TARGET/wiki/decisions/DR-001-own-decision.md"
mkdir -p "$TARGET/.claude/skills/own-skill" && echo "mine" > "$TARGET/.claude/skills/own-skill/SKILL.md"
mkdir -p "$TARGET/.agents/skills/own-agent-skill" && echo "mine" > "$TARGET/.agents/skills/own-agent-skill/SKILL.md"
cp "$TARGET/_system/wiki.yaml" "$TMP/wiki.yaml.before"
# the project adds a line of its own to the attribution note
printf '\nOwn line of the project.\n' >> "$TARGET/ABOUT-SYSTEMS42.md"
# an older project still has its log.md (meta#95): sync must leave it alone
printf '# Log\n\n## [2026-01-01] capture | Old\n' > "$TARGET/_system/log.md"
cp "$TARGET/_system/log.md" "$TMP/log.md.before"
printf 'hidden: [C6]\n' > "$TARGET/_system/dashboard.yaml"
# a project-specific stereotype (FR-023, DR-044) with its template, and the project's conventions
echo "own rule" > "$TARGET/custom/conventions.md"
echo "mine" > "$TARGET/custom/stereotypes/stereotype.functional-requirement.theme-story.md"
mkdir -p "$TARGET/custom/templates/en" && echo "mine" > "$TARGET/custom/templates/en/template.functional-requirement.theme-story.md"
# a project from before the arc42 types (DR-040): their folders do not exist yet
rm -rf "$TARGET/wiki/deployment-nodes" "$TARGET/wiki/runtime-scenarios"
# a project from before R4 (Resources & Teams)
rm "$TARGET/wiki/resources/.gitkeep" "$TARGET/_system/metamodel/types/type.resource.md" \
  "$TARGET/_system/metamodel/relations/relation.members.md" "$TARGET/_system/templates/en/template.resource.md"
rmdir "$TARGET/wiki/resources"
# a project from before meta#102: an empty activity-models folder, no diagrams folder
rm -rf "$TARGET/wiki/diagrams"
mkdir -p "$TARGET/wiki/activity-models" && touch "$TARGET/wiki/activity-models/.gitkeep"
# uncommitted edits to product files: sync would destroy them, so it refuses
! "$SCRIPT" sync "$TARGET" >"$TMP/dirty-sync.out" 2>&1; check $? "sync refuses uncommitted changes to product files"
grep -q 'CLAUDE.md' "$TMP/dirty-sync.out" && grep -q -- '--force' "$TMP/dirty-sync.out" && grep -q 'harvest' "$TMP/dirty-sync.out"
check $? "the refusal names the dirty file, --force and harvest"
grep -q '^  dashboard.sh$' "$TMP/dirty-sync.out" && ! grep -q '^  Makefile$' "$TMP/dirty-sync.out"
check $? "an edited launcher blocks sync, an edited Makefile does not (meta#132)"
grep -q 'project-specific edit' "$TARGET/CLAUDE.md"; check $? "the refused sync left the edit alone"
git -C "$TARGET" add -A && git -C "$TARGET" -c user.name=test -c user.email=test@example.invalid \
  commit -q -m "project edits"
"$SCRIPT" sync "$TARGET" >"$TMP/sync.out" 2>&1 || { cat "$TMP/sync.out"; echo "sync failed"; exit 1; }

[ "$(cat "$TARGET/wiki/goals/GOAL-001-foo.md")" = "planted" ]; check $? "sync keeps wiki pages"
[ -e "$TARGET/wiki/deployment-nodes/.gitkeep" ] && [ -e "$TARGET/wiki/runtime-scenarios/.gitkeep" ]
check $? "sync creates the folders of content types added since"
[ -e "$TARGET/wiki/resources/.gitkeep" ] && [ -e "$TARGET/_system/metamodel/types/type.resource.md" ] \
  && [ -e "$TARGET/_system/metamodel/relations/relation.members.md" ] \
  && [ -e "$TARGET/_system/templates/en/template.resource.md" ]
check $? "sync adds the resource type, relation, template and empty folder"
[ -e "$TARGET/wiki/diagrams/.gitkeep" ] && [ ! -e "$TARGET/wiki/activity-models" ]
check $? "sync replaces the empty activity-models folder with diagrams (meta#102)"
cmp -s "$SRC_ROOT/CLAUDE.md" "$TARGET/CLAUDE.md"; check $? "sync refreshes CLAUDE.md from the source"
cmp -s "$SRC_ROOT/AGENTS.md" "$TARGET/AGENTS.md"; check $? "sync refreshes AGENTS.md from the source"
cmp -s "$SRC_ROOT/_system/writing-style.md" "$TARGET/_system/writing-style.md"; check $? "sync refreshes the writing style from the source"
[ -L "$TARGET/.claude/skills/capture" ]; check $? "sync turns an old real skill folder into the link"
cmp -s "$TMP/wiki.yaml.before" "$TARGET/_system/wiki.yaml"; check $? "sync leaves wiki.yaml alone"
[ "$(cat "$TARGET/custom/conventions.md")" = "own rule" ]; check $? "sync keeps custom/conventions.md (meta#142)"
[ "$(cat "$TARGET/README.md")" = "project's own README" ]; check $? "sync keeps the project's README (meta#141)"
[ "$(cat "$TARGET/CHANGELOG.md")" = "project's own changelog" ]; check $? "sync keeps the project's CHANGELOG.md (meta#141)"
grep -q '^own-target:' "$TARGET/Makefile" && grep -qx '.env' "$TARGET/.gitignore"
check $? "sync keeps the project's Makefile and .gitignore (meta#132)"
cmp -s "$TMP/launchers/v$PIN/dashboard.sh" "$TARGET/dashboard.sh" && [ -x "$TARGET/dashboard.sh" ]
check $? "sync replaces dashboard.sh with the launcher of the pinned release (meta#132)"
cmp -s "$TMP/log.md.before" "$TARGET/_system/log.md"; check $? "sync leaves an older project's log.md alone"
grep -q 'Own line of the project.' "$TARGET/ABOUT-SYSTEMS42.md"; check $? "sync never overwrites ABOUT-SYSTEMS42.md"
grep -q '^hidden: \[C6\]' "$TARGET/_system/dashboard.yaml"; check $? "sync leaves dashboard.yaml alone"
[ -e "$TARGET/wiki/decisions/DR-001-own-decision.md" ]; check $? "sync keeps the project's own decision records"
[ ! -e "$TARGET/wiki/decisions/DR-034-decisions-as-madr-records-in-the-wiki.md" ]; check $? "sync ships no decision record of this repository"
[ -e "$TARGET/.claude/skills/own-skill/SKILL.md" ]; check $? "sync keeps the project's own skills"
[ -e "$TARGET/.agents/skills/own-agent-skill/SKILL.md" ]; check $? "sync keeps the project's own .agents skills"
[ ! -e "$TARGET/docs/superpowers" ]; check $? "sync still excludes docs/superpowers"
[ "$(cat "$TARGET/custom/stereotypes/stereotype.functional-requirement.theme-story.md")" = "mine" ] \
  && [ "$(cat "$TARGET/custom/templates/en/template.functional-requirement.theme-story.md")" = "mine" ]
check $? "sync never touches a project stereotype or its template"
cmp -s "$SRC_ROOT/custom/stereotypes/README.md" "$TARGET/custom/stereotypes/README.md" \
  && cmp -s "$SRC_ROOT/custom/templates/README.md" "$TARGET/custom/templates/README.md"
check $? "sync ships the READMEs to custom/stereotypes and custom/templates"

# a second sync right after the first changes nothing, so the first one's
# uncommitted result must not block it (openrsync lists unchanged files as transfers)
"$SCRIPT" sync "$TARGET" >"$TMP/sync-again.out" 2>&1; check $? "a second sync with nothing to change is not blocked"
# a project from before the note: sync adds it
rm -f "$TARGET/ABOUT-SYSTEMS42.md"
"$SCRIPT" sync "$TARGET" >"$TMP/sync-about.out" 2>&1 && cmp -s "$SRC_ROOT/ABOUT-SYSTEMS42.md" "$TARGET/ABOUT-SYSTEMS42.md"
check $? "sync adds a missing ABOUT-SYSTEMS42.md"
commit_all() { git -C "$TARGET" add -A && git -C "$TARGET" -c user.name=test -c user.email=test@example.invalid \
  commit -q -m "$1"; }
commit_all "synced"
# activity models with pages: the synced metamodel no longer knows the type
mkdir -p "$TARGET/wiki/activity-models" && echo "page" > "$TARGET/wiki/activity-models/ACT-001-x.md"
commit_all "old activity model"
! "$SCRIPT" sync "$TARGET" >"$TMP/act-sync.out" 2>&1 && grep -q 'wiki/diagrams' "$TMP/act-sync.out" \
  && [ -e "$TARGET/wiki/activity-models/ACT-001-x.md" ]
check $? "sync refuses a project that still has activity models, and keeps them"
rm -rf "$TARGET/wiki/activity-models" && commit_all "activity models migrated"
# quality requirements with the ISO 25010 attribute: the synced metamodel uses Q42 dimensions
mkdir -p "$TARGET/wiki/quality-requirements"
printf -- '---\nid: QR-001\ntype: quality-requirement\nattribute: usability\n---\n' > "$TARGET/wiki/quality-requirements/QR-001-x.md"
commit_all "old quality requirement"
! "$SCRIPT" sync "$TARGET" >"$TMP/qr-sync.out" 2>&1 && grep -q 'dimensions:' "$TMP/qr-sync.out" \
  && grep -q '^attribute: usability' "$TARGET/wiki/quality-requirements/QR-001-x.md"
check $? "sync refuses a project whose quality requirements still use attribute:, and keeps them"
sed -i.bak 's/^attribute: usability$/dimensions: [usable]/' "$TARGET/wiki/quality-requirements/QR-001-x.md" \
  && rm -f "$TARGET/wiki/quality-requirements/QR-001-x.md.bak" && commit_all "quality requirements migrated"
# an uncommitted file only the project has, in a mirrored folder: sync would delete it
echo "mine" > "$TARGET/_system/templates/en/local-only.md"
! "$SCRIPT" sync "$TARGET" >"$TMP/sync-delete.out" 2>&1; check $? "sync refuses to delete an uncommitted file in a mirrored folder"
grep -q '_system/templates/en/local-only.md' "$TMP/sync-delete.out"; check $? "the refusal names the file it would delete"
[ -f "$TARGET/_system/templates/en/local-only.md" ]; check $? "the refused sync left it in place"
rm "$TARGET/_system/templates/en/local-only.md"
# Type conflicts, each committed in the project and then edited locally, so
# only the edited path itself shows in `git status`.
commit_t() { git -C "$TARGET" add -A && git -C "$TARGET" -c user.name=test -c user.email=test@example.invalid commit -q -m "$1"; }
# a file where the source has a folder: rsync replaces the file by the folder
rm -rf "$TARGET/docs/patterns" && echo "mine" > "$TARGET/docs/patterns" && commit_t "patterns as a file"
echo "edited" >> "$TARGET/docs/patterns"
! "$SCRIPT" sync "$TARGET" >"$TMP/sync-type1.out" 2>&1; check $? "sync refuses to replace an edited file by a folder"
grep -q '^  docs/patterns$' "$TMP/sync-type1.out" && grep -q 'edited' "$TARGET/docs/patterns"
check $? "the refusal names that file, which stays in place"
git -C "$TARGET" reset -q --hard HEAD~1
# a folder where the source has a file (merge folder, so no deletion pass covers it)
rm "$TARGET/docs/GETTING-STARTED.md" && mkdir "$TARGET/docs/GETTING-STARTED.md" \
  && echo "mine" > "$TARGET/docs/GETTING-STARTED.md/notes.md" && commit_t "a folder instead"
echo "edited" >> "$TARGET/docs/GETTING-STARTED.md/notes.md"
! "$SCRIPT" sync "$TARGET" >"$TMP/sync-type2.out" 2>&1; check $? "sync refuses to replace a folder holding an edited file by a file"
grep -q '^  docs/GETTING-STARTED.md/notes.md$' "$TMP/sync-type2.out" && grep -q 'edited' "$TARGET/docs/GETTING-STARTED.md/notes.md"
check $? "the refusal names the file inside, which stays in place"
git -C "$TARGET" reset -q --hard HEAD~1
# rsync -a copies the mode as well: an uncommitted chmod would be reset
chmod -x "$TARGET/_system/scripts/metamodel-lint.py"
! "$SCRIPT" sync "$TARGET" >"$TMP/sync-mode.out" 2>&1; check $? "sync refuses to reset an uncommitted executable-bit change"
grep -q '_system/scripts/metamodel-lint.py' "$TMP/sync-mode.out" && [ ! -x "$TARGET/_system/scripts/metamodel-lint.py" ]
check $? "the refusal names the file, whose mode stays as it was"
chmod +x "$TARGET/_system/scripts/metamodel-lint.py"
"$SCRIPT" sync "$TARGET" >/dev/null 2>&1; check $? "sync runs again once the project is back to its committed state"
# an excluded path the source has too: rsync never touches it, so an edit there must not block
plan="$(cd "$SRC_ROOT/docs/superpowers/plans" && ls | head -1)"
mkdir -p "$TARGET/docs/superpowers/plans" && echo "my version" > "$TARGET/docs/superpowers/plans/$plan"
"$SCRIPT" sync "$TARGET" >"$TMP/sync-excl.out" 2>&1; check $? "an edit in an excluded folder does not block sync"
[ "$(cat "$TARGET/docs/superpowers/plans/$plan")" = "my version" ]; check $? "and sync leaves it alone"
rm -rf "$TARGET/docs/superpowers"
# a file git ignores, in a mirrored folder: git status hides it and git could not
# restore it, so sync must not delete it unasked (pattern in .git/info/exclude,
# so the project's .gitignore stays as committed)
echo '*.local.md' >> "$TARGET/.git/info/exclude"
echo "mine" > "$TARGET/_system/templates/en/notes.local.md"
echo "mine" > "$TARGET/docs/notes.local.md"
! "$SCRIPT" sync "$TARGET" >"$TMP/sync-ignored.out" 2>&1; check $? "sync refuses to delete a git-ignored file in a mirrored folder"
grep -q '^  _system/templates/en/notes.local.md$' "$TMP/sync-ignored.out" && ! grep -q 'docs/notes.local.md' "$TMP/sync-ignored.out" \
  && [ -f "$TARGET/_system/templates/en/notes.local.md" ]
check $? "the refusal names it (not the ignored file sync would keep), and it stays"
rm "$TARGET/_system/templates/en/notes.local.md" "$TARGET/docs/notes.local.md"
# a local virtualenv (excluded and ignored) neither blocks sync nor is touched by it
mkdir -p "$TARGET/_system/scripts/.venv/bin" && echo "venv" > "$TARGET/_system/scripts/.venv/bin/python"
"$SCRIPT" sync "$TARGET" >"$TMP/sync-venv.out" 2>&1; check $? "a local .venv does not block sync"
[ "$(cat "$TARGET/_system/scripts/.venv/bin/python")" = "venv" ]; check $? "and sync leaves it alone"
rm -rf "$TARGET/_system/scripts/.venv"
# uncommitted files sync never touches: the project's own doc, an excluded folder
echo "notes" > "$TARGET/docs/project-notes.md"
mkdir -p "$TARGET/docs/superpowers" && echo "plan" > "$TARGET/docs/superpowers/private-plan.md"
"$SCRIPT" sync "$TARGET" >"$TMP/sync-own.out" 2>&1; check $? "uncommitted files sync would keep do not block it"
[ "$(cat "$TARGET/docs/project-notes.md")" = "notes" ] && [ "$(cat "$TARGET/docs/superpowers/private-plan.md")" = "plan" ]
check $? "and sync keeps them"

echo "== launcher without a reachable release (meta#132)"
cp "$TARGET/dashboard.sh" "$TMP/launcher.before"
git -C "$TARGET" rm -q Makefile && git -C "$TARGET" -c user.name=test -c user.email=test@example.invalid commit -q -m "no Makefile"
DASH_LAUNCHER_URL="file://$TMP/nowhere/v%s/dashboard.sh" "$SCRIPT" sync "$TARGET" >"$TMP/sync-offline.out" 2>&1
check $? "sync still runs when the launcher cannot be downloaded"
cmp -s "$TMP/launcher.before" "$TARGET/dashboard.sh" && grep -q 'dashboard.sh unchanged' "$TMP/sync-offline.out"
check $? "and keeps the project's launcher, saying so"
cmp -s "$SRC_ROOT/Makefile" "$TARGET/Makefile"; check $? "sync adds a missing Makefile"
git -C "$TARGET" add -A && git -C "$TARGET" -c user.name=test -c user.email=test@example.invalid commit -q -m "Makefile back"
DASH_LAUNCHER_URL="file://$TMP/nowhere/v%s/dashboard.sh" "$SCRIPT" new "$TMP/offline-new" --name "Offline" --no-git >"$TMP/new-offline.out" 2>&1
check $? "new still runs when the launcher cannot be downloaded"
cmp -s "$SRC_ROOT/dashboard.sh" "$TMP/offline-new/dashboard.sh" && grep -q 'WARNING: could not download the launcher' "$TMP/new-offline.out"
check $? "and copies this repository's launcher, with a warning"

echo "== harvest"
tmpl="$(ls "$TARGET/_system/templates/en"/*.md | head -1)"
echo "# harvested tweak" >> "$tmpl"
mkdir -p "$TARGET/wiki/risk-registers" && touch "$TARGET/wiki/risk-registers/.gitkeep"
printf -- '---\nid: DR-002\ntitle: "Risk registers as a content type"\n---\n' > "$TARGET/wiki/decisions/DR-002-risk-registers.md"
echo "identity: changed" >> "$TARGET/_system/wiki.yaml"
echo "content" > "$TARGET/wiki/goals/GOAL-002-bar.md"
# skills (DR-037): an edit to a shipped skill, and a new skill with its Claude link
echo "# harvested skill tweak" >> "$TARGET/.agents/skills/capture/SKILL.md"
mkdir -p "$TARGET/.agents/skills/new-skill"
printf -- '---\nname: new-skill\ndescription: A skill the project wrote.\n---\n' > "$TARGET/.agents/skills/new-skill/SKILL.md"
ln -s ../../.agents/skills/new-skill "$TARGET/.claude/skills/new-skill"
# junk the excludes must keep out
echo junk > "$TARGET/.agents/skills/.DS_Store"
mkdir -p "$TARGET/docs/superpowers" && echo "dev notes" > "$TARGET/docs/superpowers/notes.md"
"$SCRIPT" harvest "$TARGET" --out "$TMP/h.patch" >"$TMP/harvest.out" 2>&1 || { cat "$TMP/harvest.out"; echo "harvest failed"; exit 1; }
grep -q '^+# harvested tweak' "$TMP/h.patch"; check $? "patch carries the template edit"
grep -q "^+++ b/_system/templates/en/$(basename "$tmpl")" "$TMP/h.patch"; check $? "patch paths carry a/ b/ prefixes"
grep -q '^+++ b/.claude/skills/own-skill/SKILL.md' "$TMP/h.patch"; check $? "patch carries a skill the project added"
grep -q '^+++ b/.agents/skills/own-agent-skill/SKILL.md' "$TMP/h.patch"; check $? "patch carries an .agents skill the project added"
grep -q '^--- /dev/null' "$TMP/h.patch"; check $? "added files use /dev/null so git apply creates them"
! grep -q 'wiki.yaml\|GOAL-002\|identity: changed' "$TMP/h.patch"; check $? "patch excludes identity files and wiki content"
! grep -q '^+++ b/README.md\|^+++ b/CHANGELOG.md' "$TMP/h.patch"; check $? "patch leaves the project's README and changelog out (meta#141)"
! grep -q '1970-01-01' "$TMP/h.patch"; check $? "no epoch timestamps left in the patch"
[ "$(grep -c '^+# harvested skill tweak' "$TMP/h.patch")" -eq 1 ]; check $? "a skill edit appears once in the patch"
grep -q '^+++ b/.agents/skills/capture/SKILL.md' "$TMP/h.patch"; check $? "the skill edit comes through its canonical .agents path"
! grep -q '\.claude/skills/capture' "$TMP/h.patch"; check $? "nothing comes through the skill's .claude link"
grep -q '^+++ b/.agents/skills/new-skill/SKILL.md' "$TMP/h.patch"; check $? "patch adds a new skill under .agents"
grep -A1 '^diff --git .*/\.claude/skills/new-skill$' "$TMP/h.patch" | grep -q '^new file mode 120000'
check $? "patch adds the new skill's .claude link as a symlink"
grep -q '^+\.\./\.\./\.agents/skills/new-skill$' "$TMP/h.patch"; check $? "the new link points at ../../.agents/skills/new-skill"
! grep -q 'DS_Store\|superpowers' "$TMP/h.patch"; check $? "patch honours the shipping excludes (.DS_Store, docs/superpowers)"
git -C "$SRC_ROOT" apply --check "$TMP/h.patch"; check $? "patch applies here (git apply --check)"
APPLIED="$TMP/applied"
rsync -a --exclude .git --exclude .venv --exclude __pycache__ "$SRC_ROOT/" "$APPLIED/"
(cd "$APPLIED" && git apply "$TMP/h.patch"); check $? "patch applies to a copy of this repository"
[ -L "$APPLIED/.claude/skills/new-skill" ] && [ -f "$APPLIED/.claude/skills/new-skill/SKILL.md" ]
check $? "applied, .claude/skills/new-skill is a link that reaches the new skill"
grep -q '^# harvested skill tweak' "$APPLIED/.agents/skills/capture/SKILL.md" && [ -L "$APPLIED/.claude/skills/capture" ]
check $? "applied, the skill edit lands in .agents and the .claude link stays a link"
grep -q 'wiki/risk-registers/' "$TMP/harvest.out"; check $? "reports the project's new wiki folder"
grep -q 'DR-002-risk-registers — Risk registers as a content type' "$TMP/harvest.out"; check $? "lists the project's decision records with their titles"
! grep -q 'DR-001-record-architecture-decisions' "$TMP/harvest.out"; check $? "does not list this repository's decision records"
grep -q 'as DR-[0-9][0-9][0-9] onward' "$TMP/harvest.out"; check $? "names the next free DR number here"
! grep -q 'decisions/DR-' "$TMP/h.patch"; check $? "patch carries no decision record"
! grep -q 'theme-story' "$TMP/h.patch"; check $? "patch carries no project stereotype"
"$SCRIPT" harvest "$TARGET" >"$TMP/harvest2.out" 2>&1; check $? "harvest without --out succeeds"
ls "$SRC_ROOT"/harvest-foo-shop-[0-9]*.patch >/dev/null 2>&1; check $? "default patch lands in the source root, named after the project (no yaml comment in the name)"
rm -f "$SRC_ROOT"/harvest-foo-shop-*.patch
grep -q '^harvest-\*\.patch$' "$SRC_ROOT/.gitignore"; check $? ".gitignore keeps harvest patches out of git"

echo "== legacy project: decisions still in _system/adr/"
LEGACY="$TMP/legacy"
"$SCRIPT" new "$LEGACY" --name "Legacy" --no-git >/dev/null 2>&1 || { echo "new (legacy) failed"; exit 1; }
mkdir -p "$LEGACY/_system/adr"
printf '# ADR-NNNN: <Title>\n' > "$LEGACY/_system/adr/0000-template.md"
printf '# ADR-0001: Record architecture decisions\n\n- **Status:** accepted\n- **Date:** 2026-05-23\n\n## Context\nx\n\n## Decision\ny\n\n## Consequences\nz\n' \
  > "$LEGACY/_system/adr/0001-record-architecture-decisions.md"
printf '# ADR-0004: Use **Postgres** for orders\n\n- **Status:** accepted\n- **Date:** 2026-09-01\n\n## Context\nOrders need storage; supersedes nothing, see ADR-0001.\n\n## Decision\nWe use Postgres.\n\n## Consequences\nOps must run it.\n\n## Alternatives considered\n1. SQLite\n2. Flat files keyed by `\\d+` order numbers\n' \
  > "$LEGACY/_system/adr/0004-use-postgres-for-orders.md"
printf '# ADR-0005: Keep orders in memory\n\n- **Status:** superseded by ADR-0004\n- **Date:** 2026-08-01\n\n## Context\nx\n\n## Decision\ny\n\n## Consequences\nz\n' \
  > "$LEGACY/_system/adr/0005-keep-orders-in-memory.md"
printf -- '---\nid: CON-001\ntitle: x\n---\nSee [[0004-use-postgres-for-orders|ADR-0004]] and [[0001-record-architecture-decisions|ADR-0001]].\n' \
  > "$LEGACY/wiki/constraints/CON-001-x.md"
printf '# Index\n\n## Constraints\n\n## Issues\n\n## Sources\n\n## Architecture Decisions (ADR)\n\n- [0000-template](adr/0000-template.md) — ADR-0000, the Nygard template\n- [0004-use-postgres-for-orders](adr/0004-use-postgres-for-orders.md) — ADR-0004, Use Postgres\n' \
  > "$LEGACY/_system/index.md"
! "$SCRIPT" sync "$LEGACY" >"$TMP/legacy-sync.out" 2>&1; check $? "sync refuses a project that still has _system/adr/"
grep -q 'migrate-decisions' "$TMP/legacy-sync.out"; check $? "the refusal names the migrate-decisions command"
[ -d "$LEGACY/_system/adr" ]; check $? "the refused sync left _system/adr/ alone"
"$SCRIPT" migrate-decisions "$LEGACY" >"$TMP/migrate.out" 2>&1; check $? "migrate-decisions succeeds"
dr="$LEGACY/wiki/decisions/DR-004-use-postgres-for-orders.md"
[ -f "$dr" ]; check $? "the project's own ADR-0004 became DR-004"
grep -q '^aliases: \[ADR-0004\]' "$dr" && grep -q '^kind: undefined' "$dr"; check $? "DR-004 keeps its former ID as an alias, kind left for the project"
grep -q '^## Considered Options' "$dr" && grep -q 'SQLite' "$dr" && grep -q '^### Consequences' "$dr"; check $? "DR-004 has the MADR sections, options from 'Alternatives considered'"
grep -q '^title: "Use Postgres for orders"' "$dr"; check $? "DR-004 title is plain text"
grep -qF 'keyed by `\d+` order numbers' "$dr"; check $? "backslashes in options survive verbatim"
dr5="$LEGACY/wiki/decisions/DR-005-keep-orders-in-memory.md"
grep -q '^status: deprecated' "$dr5" && grep -q '^superseded-by: \["\[\[DR-004-use-postgres-for-orders\]\]"\]' "$dr5"; check $? "a superseded ADR keeps its successor (superseded-by)"
[ -z "$(ls "$LEGACY/wiki/decisions" | grep -v -e '^DR-004-' -e '^DR-005-' -e '^\.gitkeep$')" ]; check $? "inherited ADR-0000..0003 were not migrated"
[ ! -e "$LEGACY/_system/adr" ]; check $? "_system/adr/ removed"
grep -q '\[\[DR-004-use-postgres-for-orders|DR-004\]\]' "$LEGACY/wiki/constraints/CON-001-x.md"; check $? "wiki links to the ADR now point at DR-004"
! grep -q '\[\[0001-' "$LEGACY/wiki/constraints/CON-001-x.md"; check $? "links to inherited ADRs became plain text"
grep -q '^## Decisions' "$LEGACY/_system/index.md" && grep -q 'DR-004-use-postgres-for-orders.md' "$LEGACY/_system/index.md"; check $? "index lists DR-004 under Decisions"
! grep -q 'Architecture Decisions' "$LEGACY/_system/index.md"; check $? "index lost its ADR section"
"$SCRIPT" sync "$LEGACY" >/dev/null 2>&1; check $? "sync without git succeeds while it would change nothing"
echo "local edit" >> "$LEGACY/CLAUDE.md"
! "$SCRIPT" sync "$LEGACY" >"$TMP/nogit-sync.out" 2>&1; check $? "sync refuses to overwrite files in a project that is not a git repository"
grep -q 'not a git repository' "$TMP/nogit-sync.out" && grep -q 'CLAUDE.md' "$TMP/nogit-sync.out" && grep -q -- '--force' "$TMP/nogit-sync.out"
check $? "the refusal says why, names the file and --force"
grep -q 'local edit' "$LEGACY/CLAUDE.md"; check $? "the refused sync left the file alone"
"$SCRIPT" sync "$LEGACY" --force >/dev/null 2>&1; check $? "sync --force succeeds after the migration"

echo "== legacy project: functional requirements before notation + level"
OLDFR="$TMP/oldfr"
"$SCRIPT" new "$OLDFR" --name "Old FR" --no-git >/dev/null 2>&1 || { echo "new (oldfr) failed"; exit 1; }
printf -- '---\nid: FR-001\ntype: functional-requirement\ntitle: Lending\nstereotype: epic    # epic | feature | story\nparent: []\n---\n\n# Lending\n' \
  > "$OLDFR/wiki/functional-requirements/FR-001-lending.md"
mkdir -p "$OLDFR/wiki/use-cases"
printf -- '---\nid: UC-001\ntype: use-case\ntitle: Find course\ntags: [use-case]\nprimary-actor: "[[STK-001-learner]]"\nlevel: user-goal\npriority: should\n---\n\n# Find course\n' \
  > "$OLDFR/wiki/use-cases/UC-001-find-course.md"
printf -- '---\nid: STK-001\ntitle: Learner\n---\nSee [[wiki/use-cases/UC-001-find-course|Find course]], [[UC-001-find-course]] and [it](../use-cases/UC-001-find-course.md).\n' \
  > "$OLDFR/wiki/stakeholders/STK-001-learner.md"
printf '# Index\n\n## Use cases\n\n- [UC-001](../wiki/use-cases/UC-001-find-course.md) — Find course.\n\n## Functional requirements\n\n- [FR-001](../wiki/functional-requirements/FR-001-lending.md) — Lending.\n\n## Issues\n' \
  > "$OLDFR/_system/index.md"
! "$SCRIPT" sync "$OLDFR" >"$TMP/oldfr-sync.out" 2>&1; check $? "sync refuses a project with pre-notation requirements"
grep -q 'migrate-requirements' "$TMP/oldfr-sync.out" && grep -q 'FR-001-lending.md' "$TMP/oldfr-sync.out"
check $? "the refusal names the migrate-requirements command and the pages"
grep -q '^stereotype: epic' "$OLDFR/wiki/functional-requirements/FR-001-lending.md"; check $? "the refused sync left the pages alone"
"$SCRIPT" migrate-requirements "$OLDFR" >"$TMP/migrate-fr.out" 2>&1; check $? "migrate-requirements succeeds"
fr="$OLDFR/wiki/functional-requirements/FR-001-lending.md"
grep -q '^notation: agile$' "$fr" && grep -q '^level: epic$' "$fr" && ! grep -q '^stereotype:' "$fr"; check $? "stereotype became notation agile + level"
uc="$OLDFR/wiki/functional-requirements/UC-001-find-course.md"
[ -f "$uc" ] && [ ! -e "$OLDFR/wiki/use-cases" ]; check $? "the use case moved into functional-requirements, keeping its ID; use-cases/ gone"
grep -q '^type: functional-requirement$' "$uc" && grep -q '^notation: use-case$' "$uc" && grep -q '^level: sea$' "$uc"
check $? "the use case is an FR in use-case notation, user-goal mapped to sea"
grep -q '^priority: Should$' "$uc" && grep -q '^scope-building-block:' "$uc"; check $? "priority in MoSCoW spelling, scope building block left to fill"
grep -q 'scope-building-block' "$TMP/migrate-fr.out"; check $? "the migration lists the scope building block as a to-do"
! grep -q '^## Use cases' "$OLDFR/_system/index.md" && grep -q 'functional-requirements/UC-001-find-course.md' "$OLDFR/_system/index.md"
check $? "the index lists the use case under Functional requirements"
stk="$OLDFR/wiki/stakeholders/STK-001-learner.md"
grep -qF '[[wiki/functional-requirements/UC-001-find-course|Find course]]' "$stk" \
  && grep -qF '](../functional-requirements/UC-001-find-course.md)' "$stk" && grep -qF '[[UC-001-find-course]]' "$stk"
check $? "path-qualified links follow the moved use case; bare links stay"
! grep -q 'use-cases/' "$stk"; check $? "no link into wiki/use-cases/ is left"
! "$SCRIPT" sync "$OLDFR" --force >"$TMP/oldfr-sync2.out" 2>&1 && grep -q 'migrate-stereotypes' "$TMP/oldfr-sync2.out"
check $? "after migrate-requirements, sync still asks for migrate-stereotypes"
"$SCRIPT" migrate-stereotypes "$OLDFR" >"$TMP/migrate-st-fr.out" 2>&1 \
  && grep -q '^stereotype: agile$' "$fr" && grep -q '^stereotype: use-case$' "$uc" && ! grep -q '^notation:' "$fr" "$uc"
check $? "migrate-stereotypes renames notation: to stereotype:"
"$SCRIPT" migrate-keys "$OLDFR" >/dev/null 2>&1 && "$SCRIPT" sync "$OLDFR" --force >/dev/null 2>&1
check $? "sync --force succeeds after the migrations"

echo "== sync: a product folder held in a git submodule"
SUBP="$TMP/subproj"
"$SCRIPT" new "$SUBP" --name "Sub" >/dev/null 2>&1 || { echo "new (subproj) failed"; exit 1; }
gitq() { git -c user.name=test -c user.email=test@example.invalid -c protocol.file.allow=always "$@"; }
mkdir -p "$TMP/patterns-repo" && cp -R "$SRC_ROOT/docs/patterns/." "$TMP/patterns-repo/"
git -C "$TMP/patterns-repo" init -q && gitq -C "$TMP/patterns-repo" add -A && gitq -C "$TMP/patterns-repo" commit -q -m init
git -C "$SUBP" rm -rq docs/patterns && gitq -C "$SUBP" submodule add -q "$TMP/patterns-repo" docs/patterns \
  && gitq -C "$SUBP" commit -q -m "patterns as a submodule"
"$SCRIPT" sync "$SUBP" >"$TMP/sub-clean.out" 2>&1; check $? "sync runs over a clean submodule"
! grep -q 'fatal:' "$TMP/sub-clean.out"; check $? "and no git check fails on its paths"
# git reports a dirty submodule as one path (docs/patterns), not as the edited file
echo "edited" >> "$SUBP/docs/patterns/README.md"
! "$SCRIPT" sync "$SUBP" >"$TMP/sub-dirty.out" 2>&1; check $? "sync refuses to overwrite an edit inside a submodule"
grep -q '^  docs/patterns/README.md$' "$TMP/sub-dirty.out" && tail -1 "$SUBP/docs/patterns/README.md" | grep -q edited
check $? "the refusal names the edited file, which stays as it was"
git -C "$SUBP/docs/patterns" checkout -q -- README.md
# git settings that hide a submodule's edits from `git status` must not
# hide them from sync: an edited file and an untracked one, under each setting
echo "edited" >> "$SUBP/docs/patterns/README.md"
for setting in "submodule.docs/patterns.ignore=dirty" "submodule.docs/patterns.ignore=untracked" \
               "submodule.docs/patterns.ignore=all" "diff.ignoreSubmodules=all"; do
  git -C "$SUBP" config "${setting%%=*}" "${setting#*=}"
  ! "$SCRIPT" sync "$SUBP" >"$TMP/sub-hidden.out" 2>&1 && grep -q '^  docs/patterns/README.md$' "$TMP/sub-hidden.out" \
    && tail -1 "$SUBP/docs/patterns/README.md" | grep -q edited
  check $? "with $setting, sync still refuses to overwrite the edit"
  git -C "$SUBP" config --unset "${setting%%=*}"
done
git -C "$SUBP/docs/patterns" checkout -q -- README.md
# a file the submodule's own repository ignores: only that repository can say so
sm_file="$(cd "$SUBP/docs/patterns" && ls | grep -v '^README.md$' | head -1)"
gitq -C "$SUBP/docs/patterns" rm -q --cached -- "$sm_file" && gitq -C "$SUBP/docs/patterns" commit -q -m untrack \
  && gitq -C "$SUBP" commit -q -am "submodule moved"
printf '%s\n' "$sm_file" >> "$(git -C "$SUBP/docs/patterns" rev-parse --absolute-git-dir)/info/exclude"
echo "mine" >> "$SUBP/docs/patterns/$sm_file"
! "$SCRIPT" sync "$SUBP" >"$TMP/sub-ignored.out" 2>&1; check $? "sync refuses to overwrite a file the submodule ignores"
grep -q "^  docs/patterns/$sm_file\$" "$TMP/sub-ignored.out"; check $? "the refusal names it"
# when a safety check cannot be completed, sync stops instead of guessing
mkdir -p "$TMP/badgit" && cat > "$TMP/badgit/git" <<EOF
#!/bin/sh
case " \$* " in *" check-ignore "*) echo "fatal: simulated failure" >&2; exit 128 ;; esac
exec "$(command -v git)" "\$@"
EOF
chmod +x "$TMP/badgit/git"
! PATH="$TMP/badgit:$PATH" "$SCRIPT" sync "$SUBP" >"$TMP/sub-fail.out" 2>&1; check $? "sync stops when the git-ignore check fails"
grep -q 'could not check' "$TMP/sub-fail.out" && grep -q 'mine' "$SUBP/docs/patterns/$sm_file"
check $? "it says so and changes nothing"

echo "== harvest: --out into a missing directory"
! "$SCRIPT" harvest "$TARGET" --out "$TMP/no/such/dir/h.patch" >"$TMP/harvest-badout.out" 2>&1
check $? "harvest refuses an --out whose directory does not exist"
grep -q 'does not exist' "$TMP/harvest-badout.out"; check $? "the refusal names the missing directory"

echo "== harvest refuses a non-project directory"
mkdir -p "$TMP/not-a-project"
! "$SCRIPT" harvest "$TMP/not-a-project" >/dev/null 2>&1; check $? "harvest refuses a directory without _system/wiki.yaml"

echo "== legacy project: glossary and data-model pages"
OLDTERMS="$TMP/oldterms"
"$SCRIPT" new "$OLDTERMS" --name "Legacy terms" --no-git >/dev/null 2>&1 || exit 1
mkdir -p "$OLDTERMS/wiki/glossary" "$OLDTERMS/wiki/data-models"
cat > "$OLDTERMS/wiki/glossary/GLO-001-training.md" <<'EOF'
---
id: GLO-001
type: glossary-term
title: Training
status: accepted
created: 2026-10-01
related: ["[[DM-001-training]]"]
---
**Definition.** A Training.
EOF
cat > "$OLDTERMS/wiki/glossary/GLO-003-provider.md" <<'EOF'
---
id: GLO-003
type: glossary-term
title: Provider
status: draft
---
**Definition.** A Provider.
EOF
cat > "$OLDTERMS/wiki/data-models/DM-001-training.md" <<'EOF'
---
id: DM-001
type: data-model
status: draft
stereotype: entity
related: ["[[GLO-001-training]]", "[[GLO-003-provider]]"]
relationships:
- {target: "[[DM-002-session]]", verb: holds, kind: composition, cardinality: "1..*"}
---
**Attributes.**
- `name` : string mandatory — training name.
EOF
cat > "$OLDTERMS/wiki/data-models/DM-002-session.md" <<'EOF'
---
id: DM-002
type: data-model
title: Session
status: draft
stereotype: value-object
---
**Definition.** A Session.
EOF
cat > "$OLDTERMS/raw/sources/SRC-001-training.md" <<'EOF'
---
ingested-pages:
- "[[DM-001-training]]"
---
Historical mention: [[DM-001-training]].
EOF
printf '%s\n' '[[wiki/data-models/DM-001-training|training]] and [session](../data-models/DM-002-session.md).' \
    > "$OLDTERMS/wiki/stakeholders/STK-001-teacher.md"
! "$SCRIPT" sync "$OLDTERMS" > "$TMP/oldterms-sync.out" 2>&1 &&
    grep -q 'migrate-domain-terms' "$TMP/oldterms-sync.out"
check $? "sync refuses legacy domain terms and names the migration"
cp -R "$OLDTERMS" "$TMP/oldterms-before"
python3 "$HERE/migrate-domain-terms.py" --dry-run "$OLDTERMS" > "$TMP/dt-preview.out" &&
    diff -r "$OLDTERMS/wiki" "$TMP/oldterms-before/wiki" >/dev/null &&
    diff -r "$OLDTERMS/raw" "$TMP/oldterms-before/raw" >/dev/null &&
    cmp -s "$OLDTERMS/_system/index.md" "$TMP/oldterms-before/_system/index.md"
check $? "domain-term dry run writes nothing"
"$SCRIPT" migrate-domain-terms "$OLDTERMS" > "$TMP/dt-migration.out" 2>&1
check $? "migrate-domain-terms succeeds"
training="$OLDTERMS/wiki/domain-terms/DT-001-training.md"
grep -q '^status: review$' "$training" && grep -q '^attributes:$' "$training" &&
    grep -q 'to:.*DT-002-session' "$training" && grep -q 'multiplicity: 1\.\.\*' "$training"
check $? "a merged term holds its definition, attributes and UML relationship"
grep -qF '[[wiki/domain-terms/DT-001-training|training]]' "$OLDTERMS/wiki/stakeholders/STK-001-teacher.md" &&
    grep -qF '../domain-terms/DT-002-session.md' "$OLDTERMS/wiki/stakeholders/STK-001-teacher.md" &&
    grep -qF '[[DT-001-training]]' "$OLDTERMS/raw/sources/SRC-001-training.md" &&
    grep -qF 'Historical mention: [[DM-001-training]]' "$OLDTERMS/raw/sources/SRC-001-training.md"
check $? "migration rewrites wiki links and provenance frontmatter"
"$SCRIPT" sync "$OLDTERMS" > "$TMP/dt-sync.out" 2>&1 &&
    python3 "$OLDTERMS/_system/scripts/metamodel-lint.py" > "$TMP/dt-lint.out" 2>&1
check $? "migrated terms sync and pass metamodel lint"

echo "== legacy project: notations and metamodel names before metamodel 0.5 (DR-044)"
OLDST="$TMP/oldst"
"$SCRIPT" new "$OLDST" --name "Old Stereotypes" >/dev/null 2>&1 || { echo "new (oldst) failed"; exit 1; }
commit_st() { git -C "$OLDST" add -A && git -C "$OLDST" -c user.name=test -c user.email=test@example.invalid commit -q -m "$1"; }
# the layout of metamodel 0.4: _templates/, old metamodel names, notation READMEs, notation: on pages
rm -rf "$OLDST/custom/stereotypes" "$OLDST/custom/templates"
mkdir -p "$OLDST/_templates" "$OLDST/_system/metamodel/notations" "$OLDST/custom/notations" "$OLDST/_system/notations"
echo "old" > "$OLDST/_templates/goal.md"
echo "old" > "$OLDST/_system/metamodel/notations/notation-agile.md"
echo "old" > "$OLDST/_system/metamodel/types/type-goal.md"
echo "readme" > "$OLDST/custom/notations/README.md"
echo "readme" > "$OLDST/_system/notations/README.md"
printf -- '---\nid: FR-001\ntype: functional-requirement\ntitle: Ship\nstatus: draft\nnotation: ears\nlevel: requirement\n---\n\n# Ship\n\nWritten as [[notation-use-case|use cases]] elsewhere; see [[type-goal]] and [guide](docs/type-guide.md).\n' \
  > "$OLDST/wiki/functional-requirements/FR-001-ship.md"
chmod 640 "$OLDST/wiki/functional-requirements/FR-001-ship.md"
printf -- '---\nid: GOAL-001\ntype: goal\ntitle: Vision\nstatus: draft\nstereotype: vision\nparent: []\nbeneficiary: []\nmetric:\ntarget: "a filled key stays"\n---\n\n# Vision\n' \
  > "$OLDST/wiki/goals/GOAL-001-vision.md"
sed -i.bak 's/^# default_stereotypes:.*$/default_notation: ears/' "$OLDST/_system/wiki.yaml" && rm -f "$OLDST/_system/wiki.yaml.bak"
commit_st "metamodel 0.4 layout"
! "$SCRIPT" sync "$OLDST" >"$TMP/oldst-sync.out" 2>&1 && grep -q 'migrate-stereotypes' "$TMP/oldst-sync.out"
check $? "sync refuses a project from before metamodel 0.5 and names migrate-stereotypes"
# a project notation: no project has one, so it stops and changes nothing
printf -- '---\ntype: metamodel\nconstruct: notation\nname: shall\n---\n\n# {{title}}\n' > "$OLDST/_system/notations/shall.md" && commit_st "own notation"
! "$SCRIPT" migrate-stereotypes "$OLDST" >"$TMP/oldst-own.out" 2>&1 && grep -q '_system/notations/shall.md' "$TMP/oldst-own.out" \
  && grep -q 'custom/stereotypes/README.md' "$TMP/oldst-own.out" \
  && grep -q '^notation: ears$' "$OLDST/wiki/functional-requirements/FR-001-ship.md" && [ -f "$OLDST/_templates/goal.md" ]
check $? "migrate-stereotypes stops at a project notation and changes nothing"
git -C "$OLDST" rm -q _system/notations/shall.md && commit_st "own notation moved by hand"
# a file the migration would delete has an uncommitted edit: it stops before any change
echo "local edit" >> "$OLDST/_templates/goal.md"
! "$SCRIPT" migrate-stereotypes "$OLDST" >"$TMP/oldst-unsafe.out" 2>&1 && grep -q '_templates/goal.md' "$TMP/oldst-unsafe.out" \
  && grep -q '^notation: ears$' "$OLDST/wiki/functional-requirements/FR-001-ship.md" && grep -q 'local edit' "$OLDST/_templates/goal.md"
check $? "migrate-stereotypes stops before deleting an uncommitted file, and changes nothing"
git -C "$OLDST" checkout -q -- _templates/goal.md
# a page whose frontmatter does not parse: it stops before the first write
printf -- '---\nid: GOAL-009\ntitle: [unclosed\n---\n' > "$OLDST/wiki/goals/GOAL-009-broken.md" && commit_st "broken page"
! "$SCRIPT" migrate-stereotypes "$OLDST" >"$TMP/oldst-broken.out" 2>&1 && grep -q 'GOAL-009-broken.md' "$TMP/oldst-broken.out" \
  && grep -q '^notation: ears$' "$OLDST/wiki/functional-requirements/FR-001-ship.md" && [ -f "$OLDST/_templates/goal.md" ]
check $? "migrate-stereotypes refuses a page with broken frontmatter and writes nothing"
git -C "$OLDST" rm -q wiki/goals/GOAL-009-broken.md && commit_st "broken page fixed"
# a document linked from outside the project is left alone
printf 'See [[type-goal]].\n' > "$TMP/outside.md" && mkdir -p "$OLDST/docs" && ln -s "$TMP/outside.md" "$OLDST/docs/linked.md" && commit_st "linked doc"
"$SCRIPT" migrate-stereotypes "$OLDST" >"$TMP/oldst-migrate.out" 2>&1; check $? "migrate-stereotypes succeeds"
fr="$OLDST/wiki/functional-requirements/FR-001-ship.md"
grep -q '^stereotype: ears$' "$fr" && ! grep -q '^notation:' "$fr"; check $? "notation: became stereotype:"
grep -qF '[[stereotype.functional-requirement.use-case|use cases]]' "$fr" && grep -qF '[[type.goal]]' "$fr" \
  && grep -qF '[guide](docs/type-guide.md)' "$fr"
check $? "links to old metamodel names are rewritten, other links stay"
[ "$(python3 -c 'import os,stat,sys; print(oct(stat.S_IMODE(os.stat(sys.argv[1]).st_mode)))' "$fr")" = "0o640" ]
check $? "a rewritten page keeps its permissions"
grep -qF '[[type-goal]]' "$TMP/outside.md" && grep -q 'docs/linked.md' "$TMP/oldst-migrate.out"
check $? "a symbolic link out of the project is not followed, and the migration names it"
goal="$OLDST/wiki/goals/GOAL-001-vision.md"
! grep -q '^metric:' "$goal" && ! grep -q '^parent:' "$goal" && grep -q '^target: "a filled key stays"' "$goal"
check $? "empty keys outside the vision go, a filled one stays for Inspect"
grep -q '^default_stereotypes:' "$OLDST/_system/wiki.yaml" && grep -q '  functional-requirement: ears' "$OLDST/_system/wiki.yaml" \
  && ! grep -q '^default_notation' "$OLDST/_system/wiki.yaml"
check $? "default_notation became default_stereotypes"
[ ! -e "$OLDST/_templates" ] && [ ! -e "$OLDST/_system/metamodel/notations" ] && [ ! -e "$OLDST/_system/metamodel/types/type-goal.md" ] \
  && [ ! -e "$OLDST/custom/notations" ] && [ ! -e "$OLDST/_system/notations" ]
check $? "the old files and folders are gone"
[ -n "$(git -C "$OLDST" status --porcelain)" ]; check $? "the migration commits nothing"
commit_st "migrated"
# metamodel 0.6 (meta#140): page keys, and the dashboard that reads them
printf 'short_title: The roof\ntile_claim: A claim\n' > "$TMP/keys.txt"
sed -i.bak "/^stereotype: vision/r $TMP/keys.txt" "$goal" && rm -f "$goal.bak"
commit_st "old page keys"
! "$SCRIPT" sync "$OLDST" >"$TMP/oldst-sync-keys.out" 2>&1 && grep -q 'migrate-keys' "$TMP/oldst-sync-keys.out"
check $? "after migrate-stereotypes, sync asks for migrate-keys"
"$SCRIPT" migrate-keys "$OLDST" >"$TMP/migrate-keys.out" 2>&1 \
  && grep -q '^short-title: The roof$' "$goal" && ! grep -q 'tile_claim' "$goal" \
  && grep -q 'removed tile_claim: A claim' "$TMP/migrate-keys.out" \
  && grep -q '^dashboard_version: "0.23.0"' "$OLDST/_system/wiki.yaml"
check $? "migrate-keys renames short_title, removes tile_claim with a note, pins the dashboard"
commit_st "keys migrated"
"$SCRIPT" sync "$OLDST" >"$TMP/oldst-sync2.out" 2>&1; check $? "the migrated project syncs"
python3 "$OLDST/_system/scripts/metamodel-lint.py" >"$TMP/oldst-lint.out" 2>&1
grep -q '2 finding' "$TMP/oldst-lint.out" && grep -q 'GOAL-001-vision.md: field target is not declared by goal for stereotype vision' "$TMP/oldst-lint.out" \
  && grep -q 'docs/linked.md: links type-goal' "$TMP/oldst-lint.out"
check $? "its metamodel lint reports only what the migration left for review: the filled key and the linked document"

echo "== sync stops when wiki.yaml names no language (meta#65)"
"$SCRIPT" new "$TMP/nolang" --name "No Lang" --no-git >/dev/null 2>&1
sed -i.bak '/^language:/d' "$TMP/nolang/_system/wiki.yaml" && rm -f "$TMP/nolang/_system/wiki.yaml.bak"
echo "edited" >> "$TMP/nolang/_system/workflows/capture.md"
! "$SCRIPT" sync "$TMP/nolang" >"$TMP/nolang.out" 2>&1 && grep -q 'names no project language' "$TMP/nolang.out" \
  && grep -q 'custom/conventions.md' "$TMP/nolang.out" && tail -1 "$TMP/nolang/_system/workflows/capture.md" | grep -q edited
check $? "sync stops, names the setting and custom/conventions.md, and changes nothing"
for value in "language: null" "language: zz" "language:"; do
  echo "$value" >> "$TMP/nolang/_system/wiki.yaml"
  ! "$SCRIPT" sync "$TMP/nolang" >"$TMP/nolang.out" 2>&1 && grep -q 'Set the language' "$TMP/nolang.out" \
    && tail -1 "$TMP/nolang/_system/workflows/capture.md" | grep -q edited
  check $? "sync stops at '$value' and changes nothing"
  sed -i.bak '/^language:/d' "$TMP/nolang/_system/wiki.yaml" && rm -f "$TMP/nolang/_system/wiki.yaml.bak"
done

echo "== sync names a docs/req42/ the product no longer ships (meta#65)"
mkdir -p "$TMP/nolang/docs/req42" && echo "old copy" > "$TMP/nolang/docs/req42/README.md"
echo "language: en" >> "$TMP/nolang/_system/wiki.yaml"
cp "$SRC_ROOT/_system/workflows/capture.md" "$TMP/nolang/_system/workflows/capture.md"
# --force: the project has no git, so sync would refuse to overwrite anything
"$SCRIPT" sync "$TMP/nolang" --force >"$TMP/req42-note.out" 2>&1 && grep -q 'docs/req42/ is no longer shipped' "$TMP/req42-note.out" \
  && grep -q 'rm -r docs/req42' "$TMP/req42-note.out" && grep -q 'old copy' "$TMP/nolang/docs/req42/README.md"
check $? "sync names the leftover docs/req42/ and keeps it"
# the project was just synced, so its only difference from the product is the leftover copy
"$SCRIPT" harvest "$TMP/nolang" --out "$TMP/req42-harvest.patch" >"$TMP/req42-harvest.out" 2>&1 \
  && grep -q 'No differences on the product paths' "$TMP/req42-harvest.out" && [ ! -e "$TMP/req42-harvest.patch" ]
check $? "harvest does not bring a leftover docs/req42/ back"
! grep -q 'docs/req42' "$TMP/sync.out" 2>/dev/null; check $? "a project without docs/req42/ gets no such note"

echo "== sync refuses a non-project directory"
mkdir -p "$TMP/not-a-project"
! "$SCRIPT" sync "$TMP/not-a-project" >/dev/null 2>&1; check $? "refuses a directory without _system/wiki.yaml"

echo "== roadmap release migration (metamodel 0.7)"
roadmap_project="$TMP/roadmap"
"$SCRIPT" new "$roadmap_project" --name "Roadmap migration" --no-git >"$TMP/roadmap-new.out" 2>&1 \
  || { cat "$TMP/roadmap-new.out"; exit 1; }
grep -q '^## Roadmap$' "$roadmap_project/_system/index.md" && [ -f "$roadmap_project/wiki/roadmap/.gitkeep" ]
check $? "new supplies the roadmap folder and index section"
# A project from before 0.7 has neither the folder nor the Roadmap heading.
rm "$roadmap_project/wiki/roadmap/.gitkeep" && rmdir "$roadmap_project/wiki/roadmap"
sed -i.bak '/^## Roadmap$/d' "$roadmap_project/_system/index.md" && rm "$roadmap_project/_system/index.md.bak"
legacy_fr="$roadmap_project/wiki/functional-requirements/FR-001-legacy.md"
cat > "$legacy_fr" <<'EOF'
---
id: FR-001
type: functional-requirement
title: Deliver an order
stereotype: agile
level: story
release: v1.0
---

# Deliver an order
EOF
! "$SCRIPT" sync "$roadmap_project" --force >"$TMP/roadmap-sync.out" 2>&1 \
  && grep -q 'migrate-roadmap' "$TMP/roadmap-sync.out" && grep -q '^release: v1.0$' "$legacy_fr"
check $? "sync requires migration even with --force and keeps the original release field"
"$SCRIPT" migrate-roadmap "$roadmap_project" --preview >"$TMP/roadmap-preview.out" 2>&1 \
  && grep -q '^add wiki/roadmap/RDM-001-v1-0.md$' "$TMP/roadmap-preview.out" \
  && [ ! -e "$roadmap_project/wiki/roadmap/RDM-001-v1-0.md" ]
check $? "roadmap migration previews a new release without writing it"
"$SCRIPT" migrate-roadmap "$roadmap_project" >"$TMP/roadmap-migration.out" 2>&1 \
  && ! grep -q '^release:' "$legacy_fr" \
  && grep -q 'FR-001-legacy' "$roadmap_project/wiki/roadmap/RDM-001-v1-0.md" \
  && awk '/^## Roadmap$/ { roadmap = 1 }
    /^- \[RDM-001\].*Release "v1[.]0"[.]$/ { release = roadmap }
    /^## Building blocks$/ { before_blocks = release }
    END { exit !before_blocks }' "$roadmap_project/_system/index.md"
check $? "roadmap migration creates the release and indexes its key before Building blocks"
"$SCRIPT" sync "$roadmap_project" --force >"$TMP/roadmap-sync.out" 2>&1 \
  && python3 "$roadmap_project/_system/scripts/metamodel-lint.py" >/dev/null
check $? "the migrated project syncs and passes metamodel lint"
broken_fr="$roadmap_project/wiki/functional-requirements/FR-002-broken.md"
printf '%s\n' '---' 'id: FR-002' 'type: functional-requirement' 'stereotype: agile' 'level: story' 'title: [broken' '---' > "$broken_fr"
! "$SCRIPT" sync "$roadmap_project" --force >"$TMP/roadmap-sync.out" 2>&1 \
  && grep -q 'could not check legacy roadmap release assignments' "$TMP/roadmap-sync.out" \
  && grep -q 'FR-002-broken.md' "$TMP/roadmap-sync.out" \
  && ! grep -q 'needs the roadmap release migration' "$TMP/roadmap-sync.out"
check $? "sync distinguishes unreadable frontmatter from legacy release assignments"

echo
if [ "$failures" -eq 0 ]; then echo "all checks passed"; else echo "$failures check(s) failed"; exit 1; fi
