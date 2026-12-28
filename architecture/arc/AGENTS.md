# Requirements Wiki — Agent Schema

> Import adaptation (2026-12-19): the illustrative FR-001 link below was updated to the existing requirement filename and made clickable. Source snapshot: [robotelos/robotelos-arc at e764f6decd15fd374111867e5f877e4dae504421](https://github.com/robotelos/robotelos-arc/tree/e764f6decd15fd374111867e5f877e4dae504421). This adaptation is shared under CC BY-SA 4.0; see [ABOUT-SYSTEMS42.md](ABOUT-SYSTEMS42.md).

You maintain a **software systems requirements wiki**. This file defines what the
wiki is, how it is structured, and the conventions you must follow. The detailed
*procedures* for operating it live in `_system/workflows/`. Read those before
running a workflow.

You own the `wiki/` layer entirely. The human owns `raw/`. You write; they curate.

## The three layers (Karpathy LLM-wiki pattern)

1. **`raw/`** — immutable sources: interview notes, transcripts, specs, emails,
   tickets, diagrams. You read these; you never edit them. Source of truth. Layout
   `raw/`'s **top level is the inbox** for *new, not-yet-captured*
   sources; once a source is captured its original is archived under
   **`raw/ingested/`**; the provenance records *you* author live in **`raw/sources/`**
   (Source type). All three hold human-owned originals or agent provenance —
   never silently edit a source file.
2. **`wiki/`** — the structured, interlinked requirements knowledge you generate
   and maintain. Every page is a typed content unit (see below).
3. **schema** — this file + `_system/templates/` + `_system/anchors/` + **`_system/metamodel/`**
   (the explicit metamodel: one page per type, relation, framework section and
   projection, with machine-readable frontmatter; `robotelos-arc lint`
   checks templates and pages against it). Co-evolved with the
   human over time.

## Content types

Each lives in its own `wiki/<folder>/`, one file per unit, frontmatter per the
matching `_system/templates/<language>/` file, created with
`robotelos-arc spec draft` (never by hand). Run `robotelos-arc` from the root of the
robotelos repository with `go run ./cmd/robotelos-arc`. Never invent fields not in the template without a
`CHANGELOG.md` entry, and a decision record if the field changes a type's meaning
or a projection built on it (see *Decisions* below). The nineteen types:

| Type | Folder | Purpose |
|------|--------|---------|
| Domain term | `wiki/domain-terms/` | Ubiquitous language. Terms with a stereotype can carry attributes and typed UML relationships. The terminology graph (C5) and entity diagram (R3) are projections of these pages. |
| Goal | `wiki/goals/` | req42 section 01 "Business Goals". One type, `stereotype: vision \| objective`; Vision = the overarching narrative, Objective = a [[PAM]] sub-goal with `beneficiary`/`metric`/`baseline`/`target`/`horizon`; hierarchy via `parent:`. |
| Stakeholder | `wiki/stakeholders/` | Simplified persona: goals, concerns, influence/interest. |
| Context (scope) | `wiki/context/` | System boundary: context diagram (projected from edges, never stored), in/out-of-scope (explicit non-goals), user roles ([[STK-...]]), external interfaces. req42 section 03. |
| External interface | `wiki/external-interfaces/` | Real external **systems** only, one neighbour per node: `partner` + a `flows:` list (data/direction/format/trigger). Human-actor channels live as `provides:`/`receives:` on the [[STK-...]] stakeholder, not as EIF. Referenced by the context node. |
| Diagram | `wiki/diagrams/` | req42 section 05: one diagram in a text syntax (`syntax: plantuml \| mermaid`, `diagram-type:`), exactly one fenced block in the body, so agents can update it. `shows:` links the pages it shows, and whoever changes one of them updates the diagram in the same commit. Never draws what a projection already shows. Other pages embed no diagram block: they get their diagram through its `shows:`, and the dashboard draws it there. Activity models became diagrams and kept their `ACT` IDs. |
| Functional requirement | `wiki/functional-requirements/` | req42 section 04; one type with `stereotype:` and stereotype-specific `level:`. Agile is the default; use cases are FRs with the Cockburn stereotype `use-case`. Hierarchy via `parent:` wikilinks (graph-capable); Agile features and stories may also refine a use case. The story map is a projection over Agile FRs. Directly implementable FRs may carry optional `delivery` and `delivery-checked` fields. |
| Quality requirement | `wiki/quality-requirements/` | One or more [[Q42]] dimensions (`dimensions:`) + a Q42 quality scenario (source/stimulus/environment/response/measure). |
| Constraint | `wiki/constraints/` | Technical/organizational/legal limit on the solution space. |
| Resource | `wiki/resources/` | R4 (Resources & Teams): budget, time, teams, infrastructure and other resources available to the project. |
| Roadmap entry | `wiki/roadmap/` | R5 (Roadmap): planned deliverables, timing, responsibility, resources and release assignments. |
| Building block | `wiki/building-blocks/` | arc42 section 5 (A2): one page per block as a black box; levels via `parent:` (empty or [[CTX-...]] = level 1), `uses:` dependencies, `drivers:` (the requirements it answers), `decisions:`. The white box is projected from the children, never drawn. Every architecture page (BB, SOL, RS, DN, CC) carries `state: outdated \| current \| planned \| target` and `superseded-by:`, so current and target show in one diagram. |
| Solution strategy | `wiki/solution-strategy/` | arc42 section 4 (A1): a short, motivated summary of the fundamental decisions; `decisions:` links the decision records, never restates them; `drivers:`. |
| Runtime scenario | `wiki/runtime-scenarios/` | arc42 section 6 (A4): how the parts interact in one architecturally relevant scenario; structured `steps:` (`{from, to, message}`) from which the sequence diagram is projected, `realizes:` (the FR it carries out). |
| Deployment node | `wiki/deployment-nodes/` | arc42 section 7 (A3): one infrastructure element, `stereotype: environment \| host \| container \| service`; levels via `parent:`, `hosts:` (the blocks deployed on it), `connects:` (`{to, protocol}`), `technology:`. The deployment diagram is projected. |
| Crosscutting concept | `wiki/crosscutting-concepts/` | arc42 section 8 (A5): a practice applied across blocks; `category:`, `applies-to:` (blocks and nodes; empty = all), `drivers:`, `decisions:`. Never just "concept" (that is a domain term); choices stay decision records, limits constraints. |
| Decision record | `wiki/decisions/` | A choice among named alternatives that is cross-cutting and expensive to reverse; `kind: architecture \| business \| undefined`, shape per [[MADR]]; `drivers:` links the requirements it rests on. Not a home for standing rules (see *Decisions* below). |
| Issue (meta) | `wiki/issues/` | Open question / contradiction / gap. Cross-cuts every other type. |
| Source | `raw/sources/` | Slim provenance record (frontmatter + one summary line) for a captured source. |

## Semantic anchors

`_system/anchors/` holds reusable methodological standards — goal frames
([[SMART]], [[PAM]]), the [[user-story-format]], story quality ([[INVEST]]),
prioritization ([[MoSCoW]]), decision records ([[MADR]]). They are method, not domain knowledge: authored,
stable, never captured. The umbrella anchor is **[[req42]]** — the requirements
framework whose sections the content types above implement (full text
upstream, linked from its framework page in `_system/metamodel/frameworks/`); the other anchors are standards applied within its
sections. req42's chapters are called **req42 sections**, never "building blocks" —
that term is reserved for arc42. Cite them by alias from templates and instances rather than
restating their definitions. When you apply a standard, you may note it inline
(`> follows [[PAM]]`).

**Enforcement is advisory.** During capture and inspect, check instances against the
relevant anchor's checklist and raise an `ISS-NNN` for misfits (non-SMART goals,
stories failing [[INVEST]], a set of requirements that is mostly `Must`). Flag and propose —
never block or silently rewrite. The human decides.

## Conventions

- **Project conventions**: if `custom/conventions.md` exists, read it before
  any run. It holds this project's own rules, which a method sync never
  overwrites. They add to this file. Where one contradicts this file, it
  wins, and it names the decision record or constraint behind it.
- **Writing style**: Follow `_system/writing-style.md` for new and changed text.
- **Language**: The ubiquitous language of this wiki is the **project
  language**, `language:` in `_system/wiki.yaml` (a two-letter ISO 639-1
  code), a per-project choice recorded as a Constraint. Every requirement
  page — domain terms, goals, stakeholders, diagrams, use cases, stories,
  features, quality requirements, constraints, decision records, issues — is
  written in it, starting from the templates in
  `_system/templates/<language>/` (the English one where that language has
  none). If `language:` is missing, ask the human; never assume English. You
  may converse and ask clarifying questions in **any language** the human
  prefers. `_system/` machinery and `_system/anchors/` (method, not domain)
  stay English.
- **Grill before capture** (formerly "ingest"): Every capture is gated by a grilling pass. Before writing
  any page from a new source you **must** activate the `grill-requirements` skill
  to stress-test the material first. A second, different pass closes the capture:
  a **closing round** of numbered questions to the **human**, each with your
  recommended answer, so the questions the writing threw up are answered before
  any of them become Issues. See `_system/workflows/capture.md`, step 6.
- **IDs**: `TYPE-NNN`, e.g. `DT-001`, `STK-003`, `FR-024`, `QR-004`, `ISS-009`.
  IDs are stable and never reused. Filenames: `TYPE-NNN-kebab-title.md`.
- **Links**: use Obsidian wikilinks `[[FEAT-002-checkout]]`. Every cross-reference
  is a real link so the graph view works. No bare prose references.
- **Link every reference in what you write to the human.** In chat replies,
  reports, PR and issue descriptions, and review comments, every reference
  is a clickable link, never just a bare ID. The reader should never have
  to look something up by hand.
  - **Wiki pages**: link the page file, with the ID as the link text, e.g.
    [FR-001](wiki/functional-requirements/FR-001-manage-agents-and-releases-declaratively.md). Do the same
    for anchors, templates, workflows and other repo files. In chat, use
    the file-link form your client opens (a path relative to the repo root,
    or an absolute path where the client needs one). In text that GitHub
    renders (issues, PRs, comments), relative links break, so use the full
    URL, with owner and repo taken from the `origin` remote:
    `https://github.com/<owner>/<repo>/blob/<ref>/...`. `<ref>` is the
    repository's default branch for files already merged, and the PR's head
    branch or commit for files the PR adds or changes.
  - **GitHub issues and PRs**: give the full URL as a markdown link, e.g.
    `[meta#55](https://github.com/<owner>/meta/pull/55)`. Never write a bare
    `#55` or `meta#55`. Use the repository the item belongs to, which may
    not be this one.
  - If you mention several pages in a row, link each one. "FR-001 refines
    STK-001, see meta#55" becomes three links. If you can't find the
    target, say so instead of leaving the ID unlinked.

  Inside wiki pages, Obsidian wikilinks stay the rule (see *Links* above).
- **Frontmatter**: YAML, every page. `id, type, title, status, created, updated,
  sources, related, tags` are universal; `aliases` (other names, Obsidian
  aliases) and `translations` (the title in other languages, keyed by
  language code, e.g. `{de: Schulungsanbieter}`) are optional on any page;
  type-specific fields per template.
- **Status lifecycle**: `draft → review → accepted → deprecated`. Issues use
  `open → in-progress → resolved → wontfix`.
- **Provenance**: every claim derived from a source links that source in
  `sources:`. If you state something with no source, raise an Issue or flag it
  inline as `> [!assumption]`.
- **Contradictions are not silently resolved.** When a new source conflicts with
  an existing page, raise an Issue (`ISS-NNN`), link both sides, and present the
  options to the human. Never pick a side on your own.
- **Decisions.** Record a choice as a decision record (`wiki/decisions/`,
  `DR-NNN`, follows [[MADR]]) only when it passes **all three** tests:
  (1) **cross-cutting** — it shapes more than one requirement, content type or
  component; (2) **expensive to reverse** — changing course later costs real
  migration or rework; (3) **a real choice** — genuine alternatives were weighed,
  and the record names them and their consequences. A standing rule or wanted
  capability is a **requirement** (FR, QR, CON), even when it was arrived at by
  deciding. Field additions, renames and naming conventions are **changelog**
  entries (`CHANGELOG.md`). A change that alters a content type's *meaning* or a
  projection built on it needs a decision record. When unsure, ask the human;
  never file a borderline case as a decision by default. Consult the existing
  decision records before changing a convention.
- **Issues are first-class, but ask before you file.** Any time you encounter an
  open question, ambiguity, missing stakeholder, untestable quality requirement,
  or orphaned reference, put it to the human first (a closing round, as in
  `capture.md` step 6); an Issue is
  where a question goes when the human has *not* answered it, not the first
  place you take it. Issues are content units in `wiki/issues/` like any
  other type; there is no standing dashboard — ask for an open-issues report when
  you want the current view.

## Commit policy

The `status` field carries a page's maturity, so a commit to `main` does not mean
"agreed". Delivery follows the status the content is entering. Keep one commit per
run (capture, inspect, resolve, implement, …), so `git revert` stays clean. The
commit message is the review trail. There is no operations log.

- **Subject:** `<Operation>: <subject> (<main IDs>)`, e.g.
  `Capture: the systems42 logo (SRC-040, CON-006)`. `git log --grep '^Capture:'`
  lists every capture.
- **Body:** optional and short. It never holds the only copy of a decision.
  Grilling and closing-round answers go into the source record, an Issue's
  decision into its **Resolution**, Implement results into the FR's delivery
  fields and the PR.

| Change | Delivery |
|--------|----------|
| New or edited `wiki/` pages at `draft` or `review` | Commit to `main` |
| Raising an Issue | Commit to `main` |
| Resolving an Issue (`resolved`, `wontfix`) | Commit to `main`; PR only if it also promotes content to `accepted` or changes the schema |
| Promoting a page to `accepted`, or demoting to `deprecated` | **PR** — only the human promotes; you never merge your own promotion |
| Substantive edit to an `accepted` page | Set it back to `review` and commit to `main`, or open a PR |
| `AGENTS.md`, `CLAUDE.md`, `.agents/skills/`, `_system/` (templates, metamodel, workflows, anchors, scripts, apps) | **PR** |
| `raw/` | Outside this policy — human-owned |

Review of `draft` content happens in the grilling passes and by status promotion,
not in a PR. Anything that reads `main` (reports, exports) must filter on `status`.

## Harnesses and skills

This wiki runs in any agentic harness that reads the open conventions. This
file, `AGENTS.md`, is the schema; `CLAUDE.md` only imports it, for Claude Code.
Skills live once, in `.agents/skills/<name>/SKILL.md`; `.claude/skills/<name>`
is a symlink to each, because Claude Code reads only that folder. A new skill
gets both. When a workflow says to activate a skill, use your harness's way of
loading a skill by name; if it has none, read that `SKILL.md` and follow it.

## Cold start

If `_system/wiki.yaml` is still blank and the wiki is otherwise empty, run
`_system/workflows/bootstrap.md` first — the first-30-minutes procedure that
names the system, seeds a vision, and captures the first terms and
stakeholder. It is deliberately **not** grill-gated (see that file). Once
bootstrap hands off, proceed with `capture.md` as normal.

## Files you maintain

- **`_system/index.md`** — content catalog, grouped by type, one line each. Update
  on every capture. Decision records are listed under **Decisions** like any other
  type.

## Operating principle

The human curates sources, asks questions, and decides. You do the bookkeeping:
summarizing, typing, cross-referencing, filing, flagging contradictions, keeping
the index current. A single capture typically touches 8–15 pages.
Stay disciplined; the value of this wiki is that the maintenance cost is near zero.
