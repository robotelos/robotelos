<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Architecture repository consolidation

> Status: PLAN | 2026-12-19 | Issue #794 and both repository heads inspected. Import, the Go tool and publishing compatibility remain to be verified.

[Issue #794](https://github.com/robotelos/robotelos/issues/794) brings source documents, requirements, decisions, code and acceptance tests into one checkout. Contributors should be able to review a change to any of them in the same PR. The imported Systems42 vault retains its metamodel and identifiers. The existing Hugo site renders the public views from that source.

## Baseline

| Input | Revision or evidence |
|---|---|
| Robotelos | [`cb7e3ce85cc3e5cfe197ce7d381ee9511af151c5`](https://github.com/robotelos/robotelos/tree/cb7e3ce85cc3e5cfe197ce7d381ee9511af151c5). `mise.toml` pins Go 1.27.5 and Hugo 0.170.0. The module already uses Cobra and YAML v3. The Developers menu links to the old site. `site/build.sh`, the main site workflow and the Docsy theme handle the existing build, navigation, search and language fallback. |
| Robotelos-arc | [`e764f6decd15fd374111867e5f877e4dae504421`](https://github.com/robotelos/robotelos-arc/tree/e764f6decd15fd374111867e5f877e4dae504421). `git ls-tree -rz --full-tree HEAD` reports 714 tracked entries, including seven skill symlinks and 600 Markdown files. The vault has 25 goal, 150 functional requirement, 53 quality requirement, 44 decision and two issue Markdown files in their respective source folders, excluding folder `README.md` indexes. Metamodel 0.7 and dashboard 0.24.0 are configured. No open GitHub issues or PRs were returned for Robotelos-arc during inventory. |
| Systems42 Dashboard | [`v0.24.0` at `24e737644cd3c01eda7e784e6157015c9a6946a1`](https://github.com/systems42-org/systems42-dashboard/tree/24e737644cd3c01eda7e784e6157015c9a6946a1). The old workflow uses the Python static exporter at this version. The same tag includes a Go desktop implementation with parsers, link resolution, projections and tests. Read both as references. Use the Python export and the source vault to determine the published behavior. |

The vault publishes through `.github/workflows/pages.yml` in Robotelos-arc. It runs `site/build.py` from the dashboard, promotes the export's `demo/` subtree and rewrites paths for GitHub Pages or the custom domain. Use the resulting pages to inventory routes, assets, search data and fragment targets. Keep the pre-rewrite tree when a difference needs diagnosis.

### Baseline commands

Use separate, clean checkouts at the revisions above. Record the command, tool versions, exit status, artifact path and any baseline differences in the progress table. In the example, `arc`, `dashboard`, `robotelos` and `evidence` are absolute paths to those checkouts and a scratch evidence directory. Use Python 3.12 as the legacy workflow does for reference runs.

```sh
git -C "$robotelos" rev-parse HEAD
git -C "$arc" rev-parse HEAD
git -C "$dashboard" rev-parse HEAD
git -C "$arc" ls-tree -rz --full-tree HEAD > "$evidence/arc-tree.z"
gh pr list --repo robotelos/robotelos-arc --state open
gh issue list --repo robotelos/robotelos-arc --state open
gh pr list --repo robotelos/robotelos --state open --search '794'

python3.12 -m venv "$evidence/oracle"
"$evidence/oracle/bin/python" -m pip install -r "$dashboard/_system/apps/dashboard/requirements.txt"
for test_file in "$arc"/_system/scripts/tests/test_*.py; do
  "$evidence/oracle/bin/python" "$test_file" || exit 1
done
"$evidence/oracle/bin/python" -m unittest discover -s "$arc/custom" -p test_mirror_drift.py
"$evidence/oracle/bin/python" "$arc/_system/scripts/metamodel-lint.py" --no-targets
"$evidence/oracle/bin/python" "$arc/custom/mirror_drift.py" --offline
"$evidence/oracle/bin/python" "$arc/custom/mirror_drift.py" "$robotelos" --ref HEAD
"$evidence/oracle/bin/python" "$dashboard/site/build.py" --repo "$dashboard" --demo-wiki "$arc" --out "$evidence/dashboard"
for test_file in test_goal_projection.py test_goal_matrix.py test_fr_hierarchy.py \
  test_fr_under_use_case.py test_link_resolver.py test_publish.py; do
  "$evidence/oracle/bin/python" "$dashboard/_system/apps/dashboard/tests/$test_file" || exit 1
done
```

Run further focused fixtures for provenance and publishing when porting those views. Record existing failures as baseline differences. The offline mirror check verifies the registry's shape and coverage. The Git history comparison may report known gaps or drift.

## Repository and data ownership

- Keep the source vault under a single repository prefix, proposed `architecture/arc/`. Preserve `wiki/`, `raw/`, `_system/`, `custom/`, the source-local instruction files, catalogs, templates and workflow assets. The prefix lets Git and the authors preserve path identities and keeps the existing site and top-level tool configuration separate.
- `raw/` contains human-owned inputs and captured source snapshots. `raw/sources/` holds provenance records. Record source classifications, commit/date evidence and unresolved provenance from `custom/mirror-sources.json`. Expose public provenance summaries only where the publication policy permits them.
- Existing accepted ADR files have decision authority. Use the complete filename in a mirror page's “Mirrors robotelos” line and registry entry when mapping its `DR-*` ID. Several ADR numbers occur twice. The original decision Markdown stays as historical evidence of what the wiki recorded. Generate the current decision view and link to the authoritative ADR with its actual lifecycle and implementation status.
- Use [the PRD](../PRD.md), [the authority index](../README.md) and accepted ADRs to reconcile sources. Record contradictions with both versions, origin paths, revisions and disposition. Require a reviewed content change for any correction or status promotion. The original `draft`, `review`, `accepted` and `deprecated` values travel with the source.
- Put the development command in `cmd/robotelos-arc` and the compiler in `internal/arcspec`. Use a read/validate/project pipeline over one typed model. The same resolved graph feeds `lint`, `trace` and `generate`. The authoring path uses the same model and template definitions. Keep orchestration at the command entry point, reuse Cobra and YAML v3, and keep Markdown-aware parsing confined to tooling. Use upstream implementations and fixtures where the behavior and licensing fit.
- Feed deterministic content and data into a generated directory mounted by Hugo. The build consumes a fresh staging directory and cleans it after use. Public pages, search data and downloadable artifacts come from an allowlist, including path and file-kind checks. Review rendering and source links separately from import completeness.

## Vertical slices

Run the relevant checks for each slice before its signed-off commit. Keep the plan and evidence current as each checkbox changes. Open a PR referencing `robotelos/robotelos#794`, with the exact verification results and differences for the slice. Ask the repository reviewer to inspect code changes and address actionable findings before closing the slice.

### 0. Inventory and reference baseline

- [x] Read Issue #794 and identify the current main refs, dashboard release, tool pins, the two legacy workflows and the existing Docsy integration.
- [ ] Record all tracked inputs by path, Git blob and mode, type, content owner, original license and proposed destination. Include hidden paths, symlink targets, retired IDs, source snapshots, skill locations, and generated artifacts that the old workflow actually publishes.
- [ ] Inventory related open architecture PRs and issues in both repositories. Include unresolved in-vault issues, mirror drift and coverage gaps. Recheck both main refs and relevant work before publishing the PR and again before planning cutover.
- [ ] Run the baseline commands above. Extract a reference inventory of public routes, fragments, linked IDs, status, parents, backlinks, provenance and representative examples for each projection. Keep compact semantic fixtures or hashes with a reproducible extraction command. Record known legacy omissions explicitly.

### 1. Import the source corpus and preserve history

- [ ] Try a two-parent import in a scratch integration branch. Use the existing main tip as first parent and the verified arc tip as second parent, then place the exact arc tree under the agreed prefix. Verify with `git merge-base --is-ancestor <arc-commit> HEAD` and compare the tree object at `HEAD:<vault-prefix>` to `<arc-commit>^{tree}`. Preserve historical commit IDs and attribution. This shape requires a final merge method that preserves ancestry.
- [ ] Resolve DCO feasibility before submitting an ancestry import. In the inspected history, three non-merge commits carry a sign-off email that differs from the original author: `3a7dd4b9`, `5cda30ca`, and `364475af`. Use a signed snapshot import for the initial PR if the repository cannot accept that ancestry. Preserve a revision and tree manifest and original permalink history, and retain the origin history needed for reproducible checks. A snapshot preserves content and attribution evidence but does not make the arc commits ancestors of the monorepo; historical delivery checks must use the pinned origin graph or a verified history import. Any ancestry exception or later retention change needs the repository owner's decision.
- [ ] Verify a bijection of source paths to destination paths, with identical Git mode and content by default. Keep the import mechanical. Record and review any adaptations in a following commit. Preserve all original license and copyright notices. Do not copy nested GitHub workflows to the active workflow root.
- [ ] Preserve the historical ID set and delivery baselines across the prefix change. Compute the original path and creating or retiring commit from the imported history. With a snapshot import, record the equivalent history-derived index from the pinned origin, then check new changes against both that index and current monorepo history. Test original-path lookup, deleted IDs and renamed files.
- [ ] Verify relative links, seven skill symlinks, instructions for activating skills, and references to workflow commands after the prefix change. When run in the imported vault, legacy scripts that assumed the Git root equals the vault root need a compatibility fixture or an explicit source checkout as their oracle.
- [ ] Preserve licensing by category. Maintain MIT notices for upstream executable code and retained fixtures, CC BY-SA 4.0 attribution and license for method content and adaptations, Apache-2.0 for Robotelos-owned work and each applicable third-party asset notice. Resolve ambiguous source or publication rights before publishing the affected artifact. Run the existing source header, REUSE and dependency license checks.

### 2. First Go and Hugo slice for goals, FR detail and traceability

- [ ] Write fixtures from the old commands and dashboard first. Cover goal hierarchy, a functional requirement with multiple parents, a cross-stereotype refinement, an explicit `goal: []` enabler versus a missing field, a backlink, a source link and one unresolved link. Use fixture IDs as assertions throughout the Go and Hugo tests.
- [ ] Read the pinned YAML metamodel and typed frontmatter. Preserve field presence as well as value. Resolve wiki links in text outside Markdown code and escaped literals, handling IDs, filenames, aliases, optional labels and fragments. Build stable indexes for pages, links and backlinks. Report ambiguity with paths and line numbers.
- [ ] Implement the first `lint`, `trace` and `generate` paths. Add deterministic tests for input ordering, malformed YAML, duplicate IDs, wrong typed targets and hierarchy cycles. FR parent links form a DAG with multiple parents and may skip levels. Validate those rules against the metamodel and stereotype declarations.
- [ ] Generate the first Docsy pages for goal hierarchy, FR detail and traceability. On an FR page, preserve its maturity and delivery fields, hierarchy, source evidence and backlinks. Test both direct and inherited trace edges wherever the reference distinguishes them.
- [ ] Verify with `mise exec -- go test -race ./cmd/robotelos-arc ./internal/arcspec/...`, `mise exec -- go vet ./cmd/robotelos-arc ./internal/arcspec/...` and `mise exec -- make docs`. Generate from the same fixture twice into fresh destinations and compare their output recursively. Assert fixture routes, rendered links and expected data in the built site. Compare the three views against the pinned Python exports.

### 3. Validation, authoring and history parity

- [ ] Extend validation to the complete 0.7 corpus and full typed relation rules, including structured keys, prefix aliases, historical IDs, status, templates, translated names, project-defined stereotypes, diagrams and provenance. Port the applicable Python tests and publish a parity table with each matched case, intentional difference or known source defect.
- [ ] Implement `new` using the existing template lookup and the current command's type, stereotype, level, language, explicit ID and stdout behavior. Test template/default precedence, invalid options and language fallback. Reserve IDs from active and retired records. Verify duplicate or concurrent allocation has a single winner and preserves existing files.
- [ ] Port delivery evidence. Preserve the active baseline commit of the last `implemented` or `partial` record according to the Python oracle. Outdated or missing evidence must remain distinguishable. Use a history fixture with rename, deletion, record changes and the import prefix transition.
- [ ] Verify agent workflows for capture, inspect, resolve, report and implement with preserved skills, status rules and `_system/index.md` updates. Use the new command in a disposable copy so a smoke run leaves the reviewed corpus unchanged. Use tracked issues for unresolved drift.
- [ ] Extend `mise`, the existing CI gates and publication build path with the supported Go commands. Verify fresh checkouts and site builds, including required Git history or its checked-in evidence index. Check with `go list -deps` and the repository architecture tests that release binaries do not import the tool or its tooling-only libraries. Keep the command outside production release and container manifests.

### 4. Full Hugo projections and source reconciliation

- [ ] Port quality scenarios, constraints, decision views, domain glossary, diagrams, building block views, deployment and runtime views, roadmap, story map and delivery evidence in small batches. Track which legacy projections are essential, which have different presentation, and which belong solely to the generic Systems42 dashboard. Preserve meaningful facts, hierarchy, state and cross-links.
- [ ] Compare complete generated projections against the reference by stable route, original ID and typed link. Include relation direction, hierarchy, source references, explicit absence, maturity, implementation evidence and statuses. Check complete rendered links and anchors as well as model data. Use the repository's existing diagram and Docsy components where they meet the requirements.
- [ ] Reconcile the PRD and requirements against current accepted decisions and implementation evidence. Preserve the verified source mapping and unresolved discrepancies. Replace mirror-based checks only after the new checks cover registry completeness, origin evidence, canonical ADR references, unknown records and known gaps with equal or stronger guarantees.
- [ ] Integrate with main branding, navigation and Docsy offline search. Use the existing language URL helper so German, Chinese and Japanese navigation reaches English content where a spec translation is absent. Check search paths, backlinks and links at both the domain root and a Pages subpath. Preserve all preexisting docs paths and multilingual navigation behavior.
- [ ] Verify in a clean checkout with `mise exec -- make docs-deps`, `mise exec -- make docs`, focused Go and architecture tests and `make check` where required by AGENTS.md. Recheck output determinism, source licensing and strict publication allowlisting. Inspect generated HTML, search indexes and copied assets for private or raw content. Record commands and any environmental limits separately from failures.

### 5. Legacy route compatibility and proposed cutover

- [ ] Produce a mapping from every legacy exported public URL to its equivalent new URL or documented disposition. Include section indexes, stable ID detail and aliases, assets, fragments and the legacy search entry point. Test each mapping against exported artifacts and verify links at the custom domain root and under a Pages path prefix. Record known limitations where HTML redirects cannot translate a fragment.
- [ ] Compare an actual preview deployment of the new Hugo artifact with legacy publishing using the same baseline. Capture parity on representative rendered views and machines, and confirm full export links resolve. Review the allowlist and the license/attribution pages in the deployed artifact.
- [ ] Prepare an owner review with the published route map, exact tested artifact revision, remaining differences, parallel publishing instructions and rollback steps. Keep the old source and pipeline operational during validation. An approved cutover would switch the old domain to the tested redirect mapping and track route failures. Rollback restores the prior route and site artifact while the old workflow continues to operate.
- [ ] Record the owner's explicit approval before any PR merge, DNS edit, legacy workflow disablement or Robotelos-arc archive. Compatibility and rollback evidence must be verified before retirement is considered.

## Acceptance checklist

- [ ] **1. Complete source.** One checkout contains the reviewed specification and original IDs and evidence. A reproducible manifest proves every source path and historical ID is accounted for.
- [ ] **2. Compiler and builds.** Pinned local and CI Go/Hugo builds produce deterministic outputs. Malformed YAML, duplicate and reused IDs, broken typed links and prohibited cycles are rejected. Production binary dependencies stay independent.
- [ ] **3. Semantic parity.** Existing architecture pages, backlinks, relationships, provenance, status and meaningful projections match tested references. Existing docs and locale navigation work. English spec fallback and lifecycle/implementation status are explicit.
- [ ] **4. URL and publishing compatibility.** Existing links resolve directly or through a tested mapping. Legacy publishing remains available through the approved cutover. DNS and archival decisions are authorized separately.
- [ ] **5. License and publication.** MIT, CC BY-SA 4.0, applicable third-party and Robotelos Apache-2.0 notices are preserved. Published pages, data and assets pass the public allowlist checks.
- [ ] **6. Review evidence.** The PR contains signed-off work in independently verified slices. Commands, results, material differences, blockers and outstanding work are reproducible from this plan.

## Progress

| Slice | Evidence | Remaining work |
|---|---|---|
| 0 | Main and arc refs matched the inspected revisions. The arc tree has 714 tracked entries, 600 Markdown files and seven skill symlinks. `go test ./...` passes in the v0.24.0 Go dashboard. Six focused Python projection tests pass; 53 arc mirror tests and the offline mirror registry pass. The dashboard exporter completed with 411 wiki pages and 458 page views (506 output files, 466 HTML files). | The arc metamodel linter reports four existing findings in GOAL-012 and GOAL-013 (malformed YAML and missing stereotype); the exporter also logs malformed frontmatter for those goals and CTX-001. Online mirror drift reports recorded PRD/index changes and eight accepted ADR gaps, so it remains a failing legacy baseline. Run route/fragment and source/license inventories, verify the drift report against issue records, and normalize all fixtures before import. |
| 1–2 | Work package agreed in Issue #794. | Verify an import with provenance evidence and deliver the first goal, FR and traceability views through Hugo. |
| 3–5 | Completion criteria above. | Complete and verify Go, site, reconciliation and publishing compatibility. |
