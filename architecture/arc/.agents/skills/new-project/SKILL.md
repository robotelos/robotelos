---
name: new-project
description: >
  Use when the user runs `/new-project`, says "start a new project", "create a
  fresh wiki", "set up a validation project", "spawn a new vault from this one",
  wants to "sync the method" / "pull the latest templates" into a project that
  was created from this one, or wants to "bring method changes back" /
  "harvest the project" from one. Creates a fresh Systems42 requirements wiki
  that carries the product (schema, templates, anchors, workflows, skills,
  dashboard, docs) but none of this project's own requirements, or refreshes
  those product files in an existing one. Not for bootstrapping (naming,
  vision, first terms) — that happens inside the new project afterwards.
argument-hint: "[new <target-dir> --name \"<System>\" | sync <target-dir>]"
---

# /new-project — spawn or refresh a Systems42 wiki

The product and the project content live in one repository. This
skill is the boundary between them: it drives
`_system/scripts/new-project.sh`, which copies only the product allow-list and
never a wiki page, a raw source, or this project's identity.

## Which mode

- **`new`** — the user wants a fresh wiki for another system (a validation
  project, a client project, a workshop vault).
- **`sync`** — the user wants method fixes made *here* to reach a wiki that
  was created from here earlier.

If it is unclear, ask. Don't guess from the presence of a directory.

## `new` — create a fresh project

1. **Collect four things**, asking only for what the user has not said:
   - **System name** — the system whose requirements the new wiki will hold
     (not the client, not the team). Goes into `_system/wiki.yaml`.
   - **Tagline** — optional, one line under the name on the dashboard. Empty
     is fine; bootstrap can fill it later.
   - **Language** — the project language pages are captured in, as a
     two-letter code (ISO 639-1). Default `en`; bootstrap confirms it.
   - **Target directory** — must not exist or must be empty. If the user has no
     preference, propose a sibling of this repository named after the system in
     kebab-case, e.g. `../foo-shop`, and confirm before creating anything.
2. **Run the script** from this repository's root:
   ```
   _system/scripts/new-project.sh new <target-dir> --name "<System>" [--tagline "<line>"] [--language <code>]
   ```
   It makes an initial git commit in the target. Pass `--no-git` only if the
   user says the target will live inside another repository.
3. **Read the script's output back** to the user: where the project is, that
   no decision records were taken over — decisions are content, the project
   numbers its own from DR-001 — and that `wiki/` and `raw/` are empty.
4. **Hand off.** Do **not** run the bootstrap workflow from here: the new
   folder's own `AGENTS.md` must drive it. Tell the user to open the new
   directory in Obsidian and in their agentic harness (Claude Code, OpenCode,
   Codex, …) and say "Run the bootstrap workflow".
5. **Nothing to record here.** The new project's first commit names the
   commit it was created from. No index change — nothing in `wiki/` changed.

## `sync` — refresh method files in an existing project

1. **Confirm the target** was created from this repository (it has
   `_system/wiki.yaml`). The script refuses anything else. It also refuses a
   project that still has `_system/adr/` (spawned before decisions became
   wiki pages): run `_system/scripts/new-project.sh migrate-decisions
   <target-dir>` (or `make migrate-decisions TARGET=<dir>`) first, have the
   user set each new record's `kind`, review and commit in the target, then
   sync. Likewise it refuses a project whose functional requirements still
   carry a level in `stereotype:` (`epic`, `feature`, `story`, and no `level:`)
   or that still has `wiki/use-cases/` pages: run
   `_system/scripts/new-project.sh migrate-requirements <target-dir>` (or
   `make migrate-requirements TARGET=<dir>`) first, have the user fill in each
   migrated use case's `scope-building-block:`, review and commit, then sync.
   For legacy glossary or data-model pages, preview with
   `_system/scripts/migrate-domain-terms.py --dry-run <target-dir>`, then run
   `make migrate-domain-terms TARGET=<dir>` with PyYAML installed. Review
   merged pages, rewritten links and ID changes before committing and syncing.
   Last, it refuses a project from before metamodel 0.5 (DR-044): FR pages
   with `notation:`, `_templates/`, project notations or `default_notation`.
   Run `_system/scripts/new-project.sh migrate-stereotypes <target-dir>`
   (after `migrate-requirements` where that is due). It stops without a
   change if a file it would delete is uncommitted or ignored by git, or if
   the project has its own notations (create those as stereotypes by hand,
   see `custom/stereotypes/README.md`). Review the rewritten pages and links,
   commit, then sync.
   A project that keeps its own rules in `AGENTS.md` (language rules, for
   example) moves them to `custom/conventions.md` first, since sync replaces
   `AGENTS.md`. Sync also stops until `_system/wiki.yaml` names the project
   language (`language: <code>`); take it from the project's language
   Constraint or rule, and ask the user if there is none.
   If a write fails, correct the reported problem and rerun the same command.
   It resumes the saved plan and checks for intervening edits before applying
   each remaining change.
2. **Warn once** that `sync` overwrites `AGENTS.md`, `CLAUDE.md`,
   the product's skills (turning old real `.claude/skills/` folders into links),
   `_system/anchors/`, `_system/workflows/`, `_system/scripts/`,
   `_system/templates/`, `_system/metamodel/`, `_system/README.md` and
   `_system/writing-style.md` in the target. It replaces `dashboard.sh` with the
   launcher of the dashboard release the target pins (meta#132). Of `custom/stereotypes/` and `custom/templates/`
   only the READMEs are refreshed; the project's own stereotypes and templates there are never touched. Skills and docs the project added are
   kept; its `wiki/` (decision records included), `raw/`, `wiki.yaml`,
   `index.md`, `README.md`, `CHANGELOG.md`, `Makefile`, `.gitignore` and `custom/conventions.md` are never touched. If the user edited any of the overwritten
   files in the target, those edits are lost — the fix belongs here, then sync.
   The script therefore refuses when a file it would overwrite or delete has
   uncommitted changes in the target, or when it would change any file in a
   target that is not a git repository (files it keeps, such as the project's
   own docs, never block it): have the user commit there (and `harvest` first if the edits are method changes
   worth keeping). Pass `--force` (`make sync TARGET=<dir> FORCE=1`) only when
   the user says to overwrite them.
3. **Run** `_system/scripts/new-project.sh sync <target-dir>`.
4. **Tell the user to review and commit in the target**:
   `git -C <target-dir> status`. Do not commit there on their behalf.
5. **Suggest the commit message** for the target:
   `Sync: method from Systems42 <commit>`.

## Bringing method changes back (`harvest`)

Method work often has to happen *in* a project, where real content shows what
a new template or content type should look like. `harvest` is the way back.

1. **In the project, keep method work in its own commits**, message prefixed
   `method:` (a template, an anchor, a workflow, a skill, a
   new `wiki/<type>/` folder). Project pages never travel; only the product
   paths of the allow-list do.
2. **Run here** `_system/scripts/new-project.sh harvest <target-dir>` (or
   `make harvest TARGET=<dir>`). It writes `harvest-<project>-<date>.patch`
   into this repository (git-ignored) with every difference on the product
   paths, and prints two lists: `wiki/` folders the project has and this
   repository lacks, and the project's decision records with this
   repository's next free `DR-` number. It changes nothing else.
3. **Review the patch with the user** — a project README or changelog line
   that is project-specific does not belong here; drop those hunks. Then
   `git apply --3way <patch>`.
4. **Complete what a patch cannot carry**: `mkdir -p wiki/<type> && touch
   wiki/<type>/.gitkeep` for each new content type, its row in the
   `AGENTS.md` type table, its type page and template
   if the patch did not bring them (the dashboard is changed in systems42-dashboard); re-record each *method* decision among the
   project's decision records here as a `DR-` under the next free number,
   citing the project record it came from (decisions about the project's own
   system stay there).
5. **Record the decision, open a PR** (`AGENTS.md` commit policy: schema changes go
   via PR), and after the merge **`sync` the project** so both sides match.
6. **The PR records it**: its description names the target, the patch and
   what was taken.

## Rules

- **Method files are read-only in a spawned project — except as method work.**
  A quick fix to a template or workflow goes into the source project and
  `sync`s forward. Deliberate method development in a project (new content
  types, dashboard changes) is kept in `method:` commits and comes back with
  `harvest`; anything else drifts, and the Starter Kit never learns.
- **Findings about the method travel back as sources.** Friction met in a
  spawned project is raw material for *this* wiki: a notes file dropped into
  this repository's `raw/` inbox and captured like any other source.
  `harvest` carries files; sources carry the reasoning.
- **A project's own rules for agents stay local.** They go in
  `custom/conventions.md`, which `AGENTS.md` tells agents to read and which
  neither `sync` nor `harvest` touches. Never edit a project's `AGENTS.md`
  for them: the next sync overwrites it.
- **Project-specific FR stereotypes stay local.** Put them in
  `custom/stereotypes/` and their templates in `custom/templates/<language>/`;
  `sync` preserves them, while `harvest` carries only the product READMEs,
  never project-specific stereotype files.
- **Never widen the allow-list ad hoc.** It lives at the top of
  `new-project.sh` and is tested by `_system/scripts/test-new-project.sh`.
  Shipping a new path amends the export decision; record it, don't just edit.
