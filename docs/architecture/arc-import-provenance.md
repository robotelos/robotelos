<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Robotelos-arc import provenance

> Status: IMPLEMENTED | 2026-12-28 | Source snapshot, per-path import manifest, 437-entry historical ID index, and legacy custom-domain artifact inventory were checked against pinned revisions.

## Source snapshot

The architecture source tree was imported verbatim in commit
[`0d892199`](https://github.com/robotelos/robotelos/commit/0d892199) from
[`robotelos/robotelos-arc` revision `e764f6decd15fd374111867e5f877e4dae504421`](https://github.com/robotelos/robotelos-arc/tree/e764f6decd15fd374111867e5f877e4dae504421).
Its source Git tree is `cfde883b2ae664b95565804c280fa0cd1d80cb70`. The imported
tree in that commit matched that object exactly: 714 tracked entries, including
600 Markdown files and seven symbolic links. On 2026-12-28 the import moved to
revision
[`0d9159168ab6c84f2269890299fe3a4c4f15d446`](https://github.com/robotelos/robotelos-arc/tree/0d9159168ab6c84f2269890299fe3a4c4f15d446),
which adds ten files (DR-045 to DR-051, ISS-003, SRC-018 and its captured
source) and changes 13. The manifest and the ID index refer to that revision and
cover 724 entries. In ISS-003 the import corrects a `category` and a `raised-by`
value that the metamodel does not allow. The public inventory below is older.
[`legacy-public-additions.tsv`](../../architecture/legacy-public-additions.tsv)
adds the nine pages that the former site published since then, with the
deployment that published them. A last comparison
on 2026-12-29 found no commit on the source `main` after that revision, so this
tree is complete and changes are made here. Reviewed follow-up
adaptations are recorded in the manifest. The AGENTS.md adaptation corrects a
stale example link to the current FR-001 filename. Three frontmatter fixes
restore the missing `sources` key in GOAL-012, GOAL-013 and CTX-001 so their
preserved references form valid YAML metadata. Each adapted page has a comment
identifying the change. The AGENTS.md note also records the CC BY-SA 4.0
attribution. The `drivers` metamodel and solution-strategy type now explicitly
allow functional requirements, matching the preserved FR links already used by
SOL-013 through SOL-018; this clarifies existing corpus semantics without
changing those links or IDs. The workflows and method pages name the
`robotelos-arc` commands in place of the Python scripts. The parallel
[`arc-import-manifest.tsv`](../../architecture/arc-import-manifest.tsv) records
each original and destination path, source and imported Git modes/blob IDs/byte
sizes, file kind, source-stated license/ownership scope where present, and an
explicit review-needed marker where the source does not define the scope. Any
difference between source and imported content requires an adaptation note.
Empty manifest cells use the visible `<empty>` token so the final TSV column
does not rely on trailing whitespace; a literal token value is escaped as
`\\<empty>`.

The consolidation is not a 1:1 copy of Systems42 (owner decision of
2026-12-28): it needs the specification, its sources and its rules, not the
tools around them. The omitted files are the Obsidian folder (`.obsidian/`, 21
files: editor settings, six themes and a terminal plugin under AGPL-3.0, which
the dependency policy does not allow), the one-time migrations of older
Systems42 projects, the scripts and the skill that create or sync further
Systems42 projects, and the dashboard launcher with its `Makefile`, `CNAME`,
`.gitignore` and the two workflows, which GitHub does not run from a subfolder. The originals stay
in robotelos-arc, whose publishing keeps running until the cutover. The method
guide `docs/GETTING-STARTED.md` still describes some of these tools.

The Python scripts are left out as well, because `robotelos-arc` covers their
rules:

| Python script | Replacement |
|---|---|
| `metamodel-lint.py`, `roadmap.py`, `fr_hierarchy.py` | `robotelos-arc lint` |
| `new-page.py` | `robotelos-arc spec draft` |
| `delivery.py` | `robotelos-arc delivery drift` |
| `concept-cluster-audit.py` | `robotelos-arc concepts` |
| `tests/test_skill_contract.py` | `internal/arcspec/skills_test.go` |

Not carried over are checks that only helped older Systems42 projects to
upgrade: the former metamodel file names, the `notations/` folder, the
`default_notation` key, and `stereotype_migration.py`. The generator of the
static sections graphic in `docs/sections/` is left out too; the graphic stays.
`custom/mirror_drift.py` and its test are the only Python left. They compare the
decision pages with the ADRs and go away with the mirror at the cutover.

A source file that is left out keeps its
manifest row with its source blob ID, Git's deletion mode `000000`, a zero blob
ID and a note with the reason. `verify-import` fails if such a file comes back,
and `inventory` accepts a missing file only with such a note.

For every other file the snapshot keeps source paths, file bytes, executable bits, symlinks, and
embedded copyright and attribution notices. It does not import the source Git
commit graph into this repository. Three non-merge commits in the origin have a
sign-off email that differs from the original author (`3a7dd4b9`, `5cda30ca`,
`364475af`), while this repository requires every commit in a pull request to
carry the author's matching DCO sign-off. The upstream repository remains
available and its publishing workflow remains active. History-derived delivery
and ID checks must resolve against the pinned origin graph until a compliant
history import is reviewed.

## Historical ID index

[`arc-history-index.tsv`](../../architecture/arc-history-index.tsv) records all
437 IDs with a YAML `id` field found across the source wiki and `raw/sources`
in the 37-commit first-parent history, ending at the pinned source revision
above. This comprises 419 wiki IDs and 18 raw source IDs. All 437 are active at
the pinned head; the inspected history has no duplicate IDs or reuse after
retirement. Each row records the first source path and commit containing the ID
and its path at the pinned head. The scanner reads `id:` directly from
frontmatter so the three historically malformed wiki `sources` entries do not
hide otherwise valid ID records.

The index is factual migration evidence rather than a second source of page
content. Run `go run ./cmd/robotelos-arc --root . verify-history` to require
every source-active ID to remain present at its reviewed imported path, require
every imported wiki/raw source ID to be registered, reject duplicates across
both trees, and prevent reuse of any entry later recorded as retired. New
locally authored pages may be outside the origin index only while they carry
`local-authoring: true` and the first status of their type (`draft`, or `open` for an issue); promotion requires a reviewed
history entry. `verify-import` accepts files outside the import manifest under the
same mark, and only below `wiki/` and `raw/sources/`. Reviewed renames and retirements must update the index
explicitly. The source Git graph remains available as the authority for
creation and retirement commits.
Regenerate the index from the pinned source checkout with
`go run ./cmd/robotelos-arc --root . history-index --source <origin-checkout> --ref 0d9159168ab6c84f2269890299fe3a4c4f15d446`;
the generated TSV is byte-identical to the checked-in 437-row index. Site builds
run `verify-history` before publishing generated pages. The current workflow
tracks changes to both the corpus and this registry.

The Go architecture model indexes all 419 wiki entities and all 18 raw source
records before resolving relationships. Raw source frontmatter participates in
ID and provenance validation, but raw source bodies are not loaded into the
public projection model. The current Hugo projection publishes goals, functional
requirements, 53 quality requirements, 14 constraints, 18 solution
strategies, 22 building blocks, seven crosscutting concepts, 12 deployment
nodes, six runtime scenarios, all architecture decisions and 33
domain terms, one scope record, 12 external interfaces, six stakeholders, six roadmap entries and two historical architecture questions. The quality projection preserves legacy routes, scenario text,
specification status and testability. Constraint categories and strategy
states are preserved. Strategy drivers and decisions are shown as
references to the generated decision pages. The building-block and crosscutting-concept views preserve
implementation locations, architecture states, applicability, dependencies
and backlinks to other published specifications. The deployment view exposes
containment, hosting, channels and protocols. Runtime scenarios show direction,
ordering, messages and notes from the structured source steps. These views keep
the architecture landing page's five legacy section anchors. The decision
index and the page of each decision are generated from the ADRs in `docs/adr/`:
title, status and full text, with the section "In short" first. An entry in
`wiki/decisions/` holds only the stable ID, the ADR and the links to other pages.
Every ADR has one, and `robotelos-arc lint` fails without it. The glossary shows
definitions, aliases, bounded contexts and agreement state. Its relationship
view links between reviewed domain terms. Scope and stakeholder views
preserve the system boundary, roles, stakeholder classifications, and
the named direction, format and initiator of interface flows. The roadmap
shows planning targets and responsible stakeholders. The story map by release
uses explicit release assignments and their slices. The ranking view includes
the implementable requirement levels declared in the imported metamodel,
preserving specification priority separately from GitHub work state. The historical questions retain
their source record IDs, original scope and tracked issue links. GitHub Issues
owns their current work state. The legacy public inventory enables
the reviewed detail routes and their links. The shared Commons index restores
its seven section anchors and links to current projections; its historical
questions link is explicitly not presented as a complete risk register. Local
drafts and unlisted specifications in these sections stay outside the
published view. The legacy R4 Resources & Team(s) route remains present even
when no resource detail routes are included in the reviewed public inventory;
its empty state is explicit, and future resource details use the same inventory
gate. The 150 functional
requirements preserve the explicit YAML `null` values of both `delivery` and
`delivery-checked` in generated page metadata. Non-null delivery values must be
strings; check timestamps must be ISO 8601 with time and timezone, and their
YAML scalar tags are preserved in generated metadata. The renderer does not
infer a delivery state from issue or code status. For a populated delivery
record, the Go validator loads the delivery enum and stereotype-specific states
from the pinned metamodel and requires an implementable level and a paired
timestamp. When functional-requirement stereotype policy is present, every FR's
stereotype and level are checked even when it has no delivery record. Delivery
fields on non-functional-requirement pages, unknown or stereotype-disallowed
states, and partial state/timestamp pairs fail lint and generation. The
validator fails closed when the metamodel policy is missing,
uses the type enum when a custom stereotype leaves `delivery-states` empty,
and rejects implementable levels missing from the stereotype's declared
levels. Absent and explicit `null` values remain no delivery record. Table
tests cover valid agile stories and use cases plus these invalid cases; draft
generation retains and applies the same loaded policy. An `implemented` use
case also requires every active refining story to be `implemented`, whether
the story is a direct child or sits under one feature-level child. Active
features without active stories fail; `status: deprecated` stories are
withdrawn from this check, while `removed` and `outdated` stories remain active
and do not satisfy it. Every resolved parent edge participates, independent of
the first-parent display projection.

`robotelos-arc delivery check FR-ID --ref <git-ref>` is a read-only local
history inspection. For an active Agile story, drift or an existing `outdated`
delivery record also returns sorted `recheckUseCaseIds` for active use cases
with `implemented` or `partial` delivery that the story refines. These are
advisories; the command does not change use-case or story status. Add
`--include-refinements` to a use-case ID to report the use case and each active
direct or feature-linked Agile story independently against one resolved commit.
It reports `skipped`, `clean`, `drift`, or `baseline-unavailable`, including the
resolved head commit and (when found) the baseline commit and path. It compares
current page bytes with the latest committed `implemented` or `partial` delivery
record after removing the two top-level delivery fields. During baseline
comparison only, it also ignores a retired top-level `release` field when the
current page has none, and normalizes a historical top-level `notation` key to
`stereotype` only for an unambiguous functional-requirement scalar whose value
matches the current explicit stereotype. Ambiguous forms remain visible as
content drift. Body text with the same spelling remains content. Git commands
have per-command and total time limits, and history, stderr, and blob sizes are
bounded. The check never writes delivery fields or Git state. A first-added
path is ambiguous with an import or low-similarity rename, so it is not accepted
as a delivery baseline; the check reports `baseline-unavailable` until a later
committed delivery check is present.
The upstream source commit graph remains the authority for records that were
already delivered before import.

`robotelos-arc delivery drift [FR-ID...]` runs the same comparison for every
requirement with a delivery record, or for the given ones. It fails when a
requirement has drifted, has no usable baseline, or is a use case that needs a
recheck because of an outdated story. By default it only reports. `--write` sets
`delivery: outdated` on drifted pages, changes no other line, and refuses a page
that changed since the comparison. It never marks a use case because of its
stories.

For one requirement, `delivery check FR-ID --source <local-origin-checkout>
--ref <full-commit-id>` reads current validated page bytes from the monorepo
but reads history only from the explicitly named local source checkout. The
reviewed historical ID index maps the requirement to its source-relative path;
the command requires the pinned commit to descend from the ID's recorded
creation commit on the source's first-parent lineage, and verifies that the
reviewed path is a regular file containing that same ID before comparing
history. A shallow checkout, unrelated source history, retired or unknown ID,
missing object, symlink, or ID/path mismatch reports `baseline-unavailable`.
The source mode requires a full lowercase commit ID and performs no fetch,
checkout, or Git mutation. It does not combine with `--include-refinements`.

The Hugo site draws the architecture diagrams from the typed fields of the
pages, as the dashboard did: the context diagram, the white box of each building
block, the sequence diagram of each runtime scenario, the deployment diagram and
the terminology graph. `internal/arcspec/render_diagrams.go` writes them as
Mermaid text. They show only published pages, and the text on the same page
names the same relationships. Dashed boxes are planned, faded boxes are
outdated. The Mermaid script comes from the npm package, is served by the site
itself and loads only on pages with a diagram.
`site/scripts/mermaid-check.mjs` parses every diagram in the built site and
fails the Hugo workflows on a diagram that Mermaid cannot read.

The legacy req42 Supporting Models route is also inventory-gated. It lists
reviewed public diagram pages and links to the entity diagram projection only
when that route is present in the inventory. The current imported corpus has no
public diagram pages and no domain terms with an entity or sum-type stereotype;
both routes state those empty conditions explicitly. Rendering structured
entity attributes and relationship edges remains deferred until the imported
source data supports those fields.

The req42 landing route preserves its five legacy section anchors and links
only to generated child views enabled by the reviewed route inventory. Section
counts and specification status are derived from public records; unpublished
records and unverified historical issue badges are excluded. The baseline
counts are 25 goals, 150 functional requirements, 0 supporting model pages,
0 resource pages, and 6 roadmap entries.

The reviewed `/metamodel/` route now renders a read-only reference from selected
typed metadata in `_system/metamodel/` and `_system/anchors/`. It preserves all
87 public construct anchors for the v0.7 inventory and shows the version, 19
types, 26 validated relation definitions, 13 projections, 9 stereotypes, 6
declared rules, 3 frameworks, and 11 method anchors. The page uses relation
edges already validated by the Go model and checks their fields and cardinality
definitions against that model. It does not publish source prose, raw records,
templates, scripts or internal `derived-from` paths. Systems42, req42 and arc42
attribution and CC BY-SA 4.0 licensing are visible on the page. The old
interactive graph and controls remain an explicit parity gap; the tables are
the keyboard-accessible textual view. Hugo CI watches both `_system/metamodel/`
and `_system/anchors/` so changes to either source rebuild the site.

The Go linter reads all 26 relation definitions from the imported metamodel and
resolves 1,493 additional typed edges, including each raw source's reverse
`ingested-pages` references. The existing relation specs produced 21 findings
because solution-strategy pages already linked FRs in `drivers` while the
metamodel omitted that edge. The imported relation and type definitions now
allow the existing SOL-013..018 links; the adaptation is recorded per file in
the import manifest. The upstream Python metamodel linter passed with
that clarification before it was replaced, and the Go checks pass now.

## Ownership and license scope

The source README assigns `wiki/`, `raw/`, `brand/`, `custom/`, and its own
content to Robotelos contributors under Apache-2.0. `ABOUT-SYSTEMS42.md` assigns
the Systems42 method and agent files to Systems42 contributors under CC BY-SA
4.0 with req42 and arc42 attribution. The original source notices and
`.claude/skills/` symlinks are preserved.

The 25 source files in `_system/scripts/`, plus `dashboard.sh` and
`Makefile`, have identical Git blobs at the pinned Robotelos-arc import and
[Systems42 Dashboard v0.24.0](https://github.com/systems42-org/systems42-dashboard/tree/24e737644cd3c01eda7e784e6157015c9a6946a1).
The dashboard's root license specifically assigns MIT to those paths. The
import manifest records the MIT grant against the original blobs, including
those of files that are no longer kept. The Go packages that carry the rules on
name this origin. The complete upstream copyright
and license notice is retained in
[`architecture/LICENSE-Systems42-MIT.txt`](../../architecture/LICENSE-Systems42-MIT.txt).
The generator uses the reviewed source path and blob together. A future
source change requires fresh evidence before it receives the same annotation.

The source notices do not name `CHANGELOG.md` and `CLAUDE.md`. Both were
written in this project, and the owner put them under Apache-2.0 on 2026-12-28.
Every imported file now has a reviewed license, and a test keeps it that way. A
new source file that no rule covers gets the scope `review required; retain
source bytes and notices` and fails that test until its license is reviewed.

The Hugo Pages workflow runs `robotelos-arc verify-import` and the Go
manifest/license-notice tests, and `robotelos-arc lint` for the metamodel and all
pages, before any Hugo build or artifact upload. Changes
under the imported tree, its manifest, or the retained Systems42 MIT notice
trigger this gate on pull requests and pushes. The gate verifies the pinned
724-entry snapshot; local Hugo previews remain available for unlisted drafts.

`site/scripts/assert-architecture-publication.sh`
scans every emitted artifact path, rejects a symlinked output root and all
emitted symlinks, and rejects `raw`,
`_system`, `.agents`, `.claude`, `.obsidian`, `architecture/arc`, or `AGENTS.md` anywhere
in the output. It also rejects paths containing source-record IDs matching
`SRC-NNN` and requires the exact reviewed GOAL and FR detail routes and
artifact files from `legacy-public-inventory.tsv` (25 and 150 in the pinned
baseline). The generated FR section index is allowed separately. Standalone,
nested, alternate-suffix and otherwise unlisted files in those namespaces fail
the check. The offline search index must contain exactly the same reviewed
detail routes per index. Root and `/robotelos/` mounts are tested; path
separators and traversal are decoded and rejected before mount validation. Go
projection tests restrict generated architecture files to goal, functional
requirement, quality requirement, constraint, solution strategy, building
block, crosscutting concept, deployment node, runtime scenario and decision
reference, domain term, scope, external interface, stakeholder, roadmap and
historical question routes.
A separate opt-in backlog view consumes a
reviewed public GitHub snapshot.

## Legacy public output baseline

The v0.24.0 exporter built 411 Robotelos wiki pages and 458 page views. The
arc `pages.yml` workflow then moved the `demo/` output to the Pages root, applied
the CNAME path rewrite, and appended the Robotelos theme. That public-artifact
shape is inventoried in
[`legacy-public-inventory.tsv`](../../architecture/legacy-public-inventory.tsv):
491 files, including 458 HTML pages, each with a SHA-256 digest; HTML entries
also include titles and fragment IDs. Its custom-domain URL mapping was checked
against all 20,614 internal `href` links in the published HTML: zero routes or
fragments were missing. The inventory is the pre-migration URL and fragment
baseline. Empty inventory cells use `<empty>` explicitly.

`site/scripts/legacy-architecture-check.mjs` compares all 458 legacy pages,
their fragments and the nine added pages with the built site; the Hugo Pages
workflow runs it for the root and the `/robotelos/` build. 445 pages exist at
their legacy path. The other 22, and every fragment that has no element in the new page, are listed
with a reason in
[`legacy-route-mapping.tsv`](../../architecture/legacy-route-mapping.tsv):

- Four dashboard pages (`/changes/`, `/help/`, `/method/`, `/search/`) name a
  redirect target. The targets are a proposal for the reviewed cutover; no
  redirect is deployed.
- The 18 raw source pages (`/source/SRC-NNN-…/`) are excluded, because raw
  source records stay outside the public site. The owner reviews this before
  cutover.
- Retired fragments belong to the dashboard page frame, its filter controls and
  its script-drawn graphs. The goal index keeps the fragment of each goal.

A missing page or fragment without an entry fails the check, and so does an
entry that no longer describes a difference. The check compares routes and
element IDs, not the text of the pages.

The historical question index keeps `/issues/#issues-table`. Legacy
`?section=…` filters open the complete historical list. Live work is
available on the linked GitHub issue tracker.

## Metamodel reference migration

The Hugo `/metamodel/` page now projects the pinned v0.7 version, seven
construct kinds, universal fields and lifecycle states, alongside typed
construct metadata and all 87 reviewed public construct anchors. Relation
direction, semantics, inverse and edge rules are rendered from the same Go
definitions used by validation, and the imported relation metadata must match
those definitions before publication. The projection preserves Systems42,
req42 and arc42 attribution under CC BY-SA 4.0. It excludes raw source records,
derivation paths, templates and scripts. The former graph controls and
`mm-*` container fragments remain a documented parity gap; the current page is
a keyboard-accessible textual reference.

## Verification

At the first source revision, compare `git rev-parse HEAD^{tree}` with the
tree object at `0d892199:architecture/arc`. The equality proves the initial
snapshot commit preserved the source paths, bytes, modes, and symlink targets.
Run `go run ./cmd/robotelos-arc verify-import` from the monorepo root to verify
the current files against the imported blob IDs, modes, and symlink targets.
The source blob IDs retain the origin's per-file evidence. Re-run both checks
after any source update. To rebuild the manifest from an origin checkout, run
`go run ./cmd/robotelos-arc --root . inventory --source <origin-checkout> --ref 0d9159168ab6c84f2269890299fe3a4c4f15d446`.
Inventory fails if a source file is missing, an adaptation has no note, a
symlink escapes the imported tree, or the destination differs from the
manifest. For an intentional new adaptation, add a reviewed
`--adaptation-note source/path=explanation`; an old note is reused only while
both source and imported content remain the same. Manifest updates use a
temporary file and atomic rename. Do not edit the imported snapshot without a
recorded adaptation, origin revision, and updated manifest.
