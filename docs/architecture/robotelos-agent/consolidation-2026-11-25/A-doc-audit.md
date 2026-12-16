# Workstream A: documentation audit and structure (Robotelos)

> Status: HISTORICAL (record) | 2026-11-25 | working report of the consolidation; research numbers were transcribed from extracted page text and need spot checks

Date: 2026-11-25. Worktree: `<worktree>`, branch `feat/goal-agent-unified`, HEAD `aef46532`. Read-only; this report is the only file created.

## 0. Method, scope and limits

- Read: `AGENTS.md` (worktree version), `docs/README.md`, `docs/PRD.md` (sections 3 to 5, 9 to 12), all 18 ADR headers and ADR 0002, 0009, 0011 in the parts cited, header and status sections of all 59 files in `docs/architecture/`, all 24 files in `docs/architecture/robotelos-agent/` (full: ARCHITECTURE, ADRS statuses, REACT-STRATEGY-PLAN sections 1 to 4, 6, 12, EXECUTION-INFRASTRUCTURE-STUDY sections 0, 1, 10 to 12), `docs/migration/web-feature-inventory.md`, `db/README.md`, `db/AGENTS.md`, `harness/AGENTS.md`, `features/README.md`, `.claude/skills/architecture-context/SKILL.md`.
- Code checks made: directory listings of `runtime/internal`, `runtime/cmd`, `protocol`, `harness`, `fleet`, `releasestore`, `api/proto`, the three migration chains; targeted reads named in each finding.
- **[V]** = verified: I read the cited doc line or code. **[I]** = inferred: derived from another document's claim or from a listing, not read at the line.
- Total: **104 files under `docs/`** (2 top level, 18 ADR, 59 architecture, 24 robotelos-agent, 1 migration). Three are untracked (`EXECUTION-INFRASTRUCTURE-STUDY.md`, `REACT-STRATEGY-PLAN.md`, `REACT-STRATEGY-TASKS.md`), one has a foreign uncommitted edit (`PROPOSAL-EVAL-PLATFORM.md`, 7 insertions, 1 deletion: it adds "S3a built").
- Inbound references were computed with `git grep -l -F <basename>` over tracked files plus the three untracked documents. A basename match can over-count (`PRD.md` also matches `ROBOTELOS-AGENT-PRD.md`).
- Not done: I did not read every body line of the 59 architecture documents; a status claim inside a body that I did not open can be missed. I did not run any test. `site/content/docs/` (64 pages, a public Hugo site) is outside the task scope; I sampled three pages because they restate the architecture (finding M15).

### Facts about `docs/archive/` and `AGENTS.md` (asked explicitly)

- **`docs/archive/` does not exist in this worktree.** [V] `ls docs` shows `PRD.md README.md adr architecture migration`.
- It was removed on purpose. [V] Commit `3f908a7c` (PR #61), message: "The handoff documents, the 2026-11 architecture review archive and the hybrid architecture review are removed from the public tree; references to them now say the review is not published." It deleted `docs/HANDOFF.md`, `docs/architecture/handoff-2026-11-18.md` and `docs/archive/2026-11-architecture-review/*`.
- The worktree `AGENTS.md` no longer mentions an archive. [V] line 8: "Read `docs/README.md` for the canonical documents. Implement from those, not from older material." Line 10 names only `features/durable-substrate-slice.md`.
- The **main checkout** (`<main checkout>`, branch `feat/goal-manager`) still has `docs/archive/` and `docs/HANDOFF.md`, and its `AGENTS.md` says "Do not implement from `docs/archive/`" and names `docs/HANDOFF.md`. Its uncommitted owner edit only appends the sections "Development workflow" and "Code review rules" [V, `git diff -- AGENTS.md` there]. So two `AGENTS.md` texts are in circulation; the one injected into agent sessions started from the main checkout names two paths that do not exist on this branch.
- Consequence for this report: every "archive" action below is conditional on question Q1. The owner already decided once to delete, not archive.

## 1. Inventory

Class abbreviations: **A-IMPL** authoritative, implemented. **A-TGT** authoritative, target. **PROP** proposal. **PLAN** plan or tasks. **HIST** history or learnings. **NOTE** handoff or session notes. **OBS** obsolete. **DUP** duplicate. "Date" is the date stated in the document; "(c)" marks the last commit date where the document states none. "Pinned" = cited by path from an applied migration or from code, see section 5.0.

### 1.1 Top level and ADRs

| File | What it is | Class | Date | Duplicates or contradicts | Action |
|---|---|---|---|---|---|
| `docs/PRD.md` | Product requirements, invariants (section 3) | A-TGT | none; (c) 2026-11-09 | Status line still "comparative Go prototype"; sections 5.4 and 12 contradict ADR 0002, 0012 (M5). Section 3 is hard-wired into tooling | Keep path. Rewrite status line and section 12 only; do not touch section 3 |
| `docs/README.md` | Documentation map | index | (c) 2026-11-24 | Four stale rows, 28 documents missing, one dangling link, a handoff listed as canonical (M1 to M4) | Rewrite as index (section 4) |
| `adr/0001` | Runtime, Harness, host, durability | A-TGT, partly superseded | 2026-11-10 | Status still says "durable engine choice remains open"; ADR 0002 says "No external durable engine is adopted" | Keep; correct status line |
| `adr/0002` | Engine-owned progression, Operation ledger | A-TGT, engine part implemented | 2026-11-11, amended 11-13 | Heading "Decision (proposed)" under status "Accepted"; harness stream not implemented (B6) | Keep; add an "implemented / not implemented" note |
| `adr/0003` | Partitioning, replicas, Citus | PROP | 2026-11-13 | Not in README | Keep; index |
| `adr/0004` | Retention, erasure, GDPR | PROP, partly built | 2026-11-13 | Not in README | Keep; index |
| `adr/0005` | Secrets on AWS | PROP | 2026-11-13 | Amended by 0016; built key code is file and OpenBao, not AWS (concept 12). Not in README | Keep; index |
| `adr/0006` | OTel API in core packages | A-IMPL | 2026-11-13 | Names `runtime/internal/telemetry`, which does not exist (M4). Not in README | Keep; fix path; index |
| `adr/0007` | Web architecture and identity | OBS in part | 2026-11-13 | Web hosting superseded by 0012; README lists it under "Canonical" | Keep; banner "superseded in part" |
| `adr/0008` | License strategy | A-IMPL | 2026-11-23 | none found | Keep |
| `adr/0009` | Genkit for models, tools, MCP, skills | A-IMPL (models), A-TGT (rest) | 2026-11-14, accepted 11-16 | README says "Proposal"; decisions 1 and 6 diverge from the ReAct plan (M14) | Keep; amend after ReAct plan is accepted |
| `adr/0010` | Delivery layer for RoboCoP | PROP, in-house layer is built | 2026-11-14 | Status "Proposed (draft)" while F1 to F4 are built (`realtime-delivery-design.md:223-225`) | Keep; ask owner to accept (Q3) |
| `adr/0011` | Two servers | A-IMPL | 2026-11-16 | Decision 2 "The default is `engine`"; code default is `dispatch` (M6). Fleet agent and operator are an [OPEN] exception in `hybrid-control-plane-prd.md:42` | Keep; amend |
| `adr/0012` | Next.js web and Go Control API | A-IMPL | amended 2026-11-16 | none found | Keep |
| `adr/0013` | Separate control and data databases, compiled release | status PROP, **built** | 2026-11-16, amended 11-18 | "ADR 0011 and 0012 ... are not yet on `main`" is stale; three chains exist (`db/README.md`) | Keep; accept (Q3); fix |
| `adr/0014` | Shared runtime pools | status PROP, built as intent | 2026-11-16 | "PRD section 18" means the hybrid PRD, not `docs/PRD.md` (M9) | Keep; accept (Q3) |
| `adr/0015` | Fleet sync | status PROP, **built** | 2026-11-17, update 11-18 | Evidence paths `fleetsync`, `fleetsync/http.go` are stale; dangling `learnings-kine.md` (M4) | Keep; accept (Q3); fix |
| `adr/0016` | OpenBao as secrets backend | PROP, not reviewed | 2026-11-17 | "No Broker or key-provider code exists yet"; `signingkeys/openbao` exists. Not in README | Keep; update; index |
| `adr/0017` | Control plane work on PostgreSQL rows | A-IMPL | 2026-11-18 | "The PRD (§13, §18)" means the hybrid PRD. Not in README | Keep; index |
| `adr/0018` | AgentRollout and Promotion | status PROP, **built** | 2026-11-18 | `AgentRollouts` service exists (`platform.proto:148`) | Keep; accept (Q3) |

### 1.2 `docs/architecture/` (59 files)

| File | What it is | Class | Date | Duplicates or contradicts | Action |
|---|---|---|---|---|---|
| `account-identity-migration.md` | Login and account migration, as built plus next steps | A-IMPL + PLAN | (c) 2026-11-23 | none found | Keep |
| `admin-ui-migration-plan.md` | Admin UI route inventory and order | PLAN | (c) 2026-11-24 | Local absolute path | Keep |
| `agent-playground-plan.md` | Playground migration plan | PLAN | 2026-11-19 | "Nothing is built" not checked against `ui/` | Keep |
| `agents-slice.md` | Agents authoring slice, as built | A-IMPL | 2026-11-19 | none found | Keep |
| `benchmarks.md` | How to benchmark delivery | A-IMPL | (c) 2026-11-17 | Pinned by `AGENTS.md`, `Makefile`, `scripts/bench.ps1` | Keep path |
| `canary-and-blue-green-plan.md` | Canary plan and record | PLAN, slices 1 to 5b built | 2026-11-18 | README says "Plan, not started" (M1) | Keep; fix README row |
| `channels-slice.md` | Workspace channels slice | A-IMPL | (c) 2026-11-24 | none found | Keep |
| `claude-handoff-personas-mock-users.md` | Session handoff | NOTE | 2026-11-23 | Listed under "Canonical"; names branch `codex/ui-models` and a local worktree path | Delete after moving open items into `personas-mock-users-slice.md` (Q1) |
| `control-plane-poc.md` | What the control plane PoC implements | A-IMPL record | 2026-11-17 | Names branch `claude/robotelos-go-prd-plan-review-c5ae6c`; "the data plane engine is not part of it" was true then | Keep; add "as of" banner |
| `control-plane-test-coverage.md` | Coverage measurement | HIST (snapshot) | 2026-11-19 | Pinned by `.testcoverage.yml` | Keep path |
| `conversation-model.md` | Listener, workers, narrator design | A-TGT, partly built | 2026-11-14 | Header "Nothing here is built" (M0) | Keep; fix banner |
| `conversation-model-plan.md` | Slices and test architecture | PLAN, slice 0 built | 2026-11-14 | Later slices' status is in other documents | Keep; banner HISTORICAL for the slice table |
| `deployment-units.md` | Four deployment units | OBS in part (self-declared) | 2026-11-12 | Superseded by ADR 0011; README says "Proposal (not built)". Pinned by `runtime/internal/gateway/config.go` | Keep in place; HISTORICAL banner |
| `e1-real-composition-plan.md` | First real end-to-end slice | PLAN, executed | 2026-11-16 | Header "nothing here is built"; section 7 lists built work | Archive or HISTORICAL banner (Q1) |
| `engine-and-harness.md` | Line between engine and harness, roles | A-IMPL in section 6, stale sections 1 and 3 | 2026-11-17 | Header "Nothing here is built"; section 1 "Run by tests only"; not in README. Pinned by migration and `engine_role.go` | Keep path; rewrite sections 1 to 3 as built (concept 4) |
| `fault-injection-strategy.md` | Fault tiers and phases | PROP, phase 0 built | 2026-11-17 | Header "nothing is built", "Execution engine ... (not built)". Pinned by 12 code files | Keep path; fix banner |
| `feature-candidates.md` | Features from Centrifuge and others | HIST, candidates 1 to 9 built | none | Not in README | Keep; index |
| `goal-planner-behavior-plan.md` | TS review, Go design, S1 to S50 | PROP + record | 2026-11-13, status to 11-20 | Section 5.3 places the evaluator in `harness/internal/behavior` (concept 5). Pinned by 6 migrations, `catalog.go` | Keep path; banner; sections 5 and 8 HISTORICAL |
| `hybrid-control-plane-prd.md` | Control plane requirements | A-TGT | 2026-11-16, 11-18 | [OPEN] items; names branches as not merged. Pinned by migration | Keep path |
| `hybrid-control-plane-implementation-plan.md` | Milestones M1 to M7 | PLAN | 2026-11-16, 11-18 | Status table stale (M16); three dangling links (M4) | Keep; update table |
| `interaction-reliability.md` | Turn interpretation research | PROP | 2026-11-13 | "Nothing here is built" not checked | Keep |
| `learnings-dbos-postgres.md` | DBOS learnings | HIST | 2026-11-12 | none | Keep; optional move to research (Q8) |
| `learnings-durable-streams.md` | Durable Streams learnings | HIST | 2026-11-12 | none | as above |
| `learnings-gardener.md` | Gardener learnings | HIST | 2026-11-17 | none | as above |
| `learnings-go-libraries.md` | Go library survey | HIST | 2026-11-14 | README lists it under "Canonical" | as above |
| `learnings-mastra-server.md` | Mastra learnings | HIST | 2026-11-13 | README lists it under "Canonical" | as above |
| `learnings-restate-temporal.md` | Restate and Temporal patterns | HIST | 2026-11-13 | Not in README; cited by ADR 0002, 0003 | as above; index |
| `mcp-clients.md` | Robotelos MCP server for Claude or Codex | A-IMPL | (c) 2026-11-24 | none found | Keep |
| `mcp-servers-slice.md` | MCP servers slice, release schema 3 | A-IMPL | 2026-11-19 | Release schema is 4 now (concept 7). Pinned by code | Keep path |
| `measurement-design.md` | Benchmarks and load tests | A-TGT, M1 to M3 built | status 2026-11-16 | Header "Nothing here is built" (M0); not in README. Pinned by `robotelos-load` | Keep path; fix banner; index |
| `models-slice.md` | Models slice | A-IMPL | 2026-11-18 | none found | Keep |
| `multi-surface-operations.md` | One Control API for UI, CLI, MCP | A-IMPL decision | amended 2026-11-16 | none found | Keep |
| `observability.md` | OTel design and metric catalog | A-IMPL | 2026-11-13 | README says "Proposal"; names `runtime/internal/telemetry`. Pinned by 2 migrations and 5 code files | Keep path; fix |
| `open-source-security.md` | Security checks in CI | A-IMPL | (c) 2026-11-23 | Cites `SECURITY.md`, which does not exist (M4) | Keep; fix |
| `personas-mock-users-slice.md` | Personas and mock users slice | A-IMPL | (c) 2026-11-23 | Local absolute path | Keep |
| `planner-design.md` | Planner prompt, contract, repair loop | PROP, items 1 to 5 built | 2026-11-16 | Header "Nothing here is built"; partly overtaken by `DESIGN-HTP-METHODS.md` (concept 5); not in README. Pinned by migration | Keep path; fix banner; index |
| `project-structure.md` | Module and package map | **OBS content** | (c) 2026-11-13 | README: "Module layout" (canonical). Describes the pre-engine scaffold (B3) | **Rewrite** |
| `prompts-slice.md` | Prompts slice | A-IMPL | 2026-11-18 | Pinned by `prompts.proto` | Keep path |
| `protocol-slice-multimodal.md` | Progress and option obligations | A-TGT, P1 and more built | 2026-11-14 | Header "Nothing is built" (M0). Pinned by migration | Keep path; fix banner |
| `protocol-slices.md` | Protocol slices built and backlog | A-IMPL | (c) 2026-11-18 | `AGENTS.md` names it "Current work" (B1) | Keep path |
| `protocol-v1-proposal.md` | RoboCoP v1 specification | A-TGT | 2026-11-12 | "Nothing here was built"; the public `site/` has a second specification (concept 10). Pinned by `protocol/wire.go` | Keep path; banner |
| `queues-and-schedulers.md` | Turn queue; delayed jobs proposal | HIST + PROP | 2026-11-12 | none found | Keep |
| `realtime-delivery-design.md` | Feed, wake-ups, guards | A-IMPL (F1 to F4 built) | 2026-11-14, built 11-17 | Header "Nothing here is built" (M0). Pinned by code | Keep path; fix banner |
| `rls-multitenancy.md` | RLS as built | A-IMPL | 2026-11-12 | "Not yet on the execution tables" is stale (M19). Pinned by `db/README.md` | Keep path; fix |
| `earlier-version-analysis.md` | What to take from the earlier version | HIST | 2026-11-18 | Not in README; local absolute path | Keep; index |
| `sdk-strategy.md` | Four protocol SDKs | PROP, parts built | 2026-11-13 | "SDK" has three other meanings (concept 9) | Keep |
| `skills-slice.md` | Skills slice | A-IMPL | 2026-11-18 | Pinned by `skills.proto` | Keep path |
| `slice-3-plan.md` | Durable conversation service | PLAN, steps 1 to 6 built | 2026-11-12 | README says "Plan (not built)" (M1) | Archive or HISTORICAL banner (Q1) |
| `test-pyramid.md` | Three test layers, one e2e suite | A-TGT, parts built | 2026-11-17 | Header "Nothing here is built"; `runtime/cmd/robotelos-e2e` cites it. Not in README | Keep path; fix banner; index |
| `ui-independence.md` | Record: web UI independent of its starter kit (renamed from the earlier migration plan) | A-IMPL record | 2026-12-02 | Cited by `ui/components/ui/semantics.test.tsx` | Keep path |
| `voice-e2e-plan.md` | Voice plan and PoC record | PLAN + record | 2026-11-14 | Header "Nothing is built"; PoC V1, V2, V4 built. Pinned by 9 voice files | Keep path; fix banner |
| `voice-livekit-integration.md` | LiveKit review, slices L1 to L5 | PROP | 2026-11-19 | Pinned by voice code | Keep path |
| `voice-quality-test-plan.md` | Quality tests over WebRTC | PLAN | 2026-11-19 | Pinned by `ci.yml`, `Makefile`, `evals` code | Keep path |
| `web-migration-execution-plan.md` | Small-step tasks | PLAN | (c) 2026-11-23 | none found | Keep |
| `web-migration-plan.md` | Staged web migration | PLAN | (c) 2026-11-23 | Table lines 370-373 say Prompts, Skills, MCP servers, Agents "not started" (M16) | Keep; update table |
| `web-migration-status.md` | Status for the next session | NOTE-like status | 2026-11-19 | Cited by `ui/README.md` | Keep; refresh or merge into the plan |
| `web-slices-on-control-plane.md` | Port plan and step record | PLAN + record | 2026-11-18, steps to 11-19 | Header "proposal, no code"; steps 2 to 6a done. Pinned by 5 migrations, `compile.go` | Keep path; fix banner |
| `work-and-evidence-development-plan.md` | Effects and evidence plan | PLAN, P01 to P07 done | none; cites a study of 2026-11-20 | **German**; all other documents are English (M18) | Keep; translate (Q9) |
| `work-and-evidence-implementation-tasks.md` | Task list for the above | PLAN | none | German | Keep; translate (Q9) |
| `docs/migration/web-feature-inventory.md` | earlier version route inventory | HIST | (c) 2026-11-23 | Counts are "reconnaissance estimates" (its own words) | Keep |

### 1.3 `docs/architecture/robotelos-agent/` (24 files)

| File | What it is | Class | Date | Duplicates or contradicts | Action |
|---|---|---|---|---|---|
| `CLAUDE-HANDOFF.md` | Session handoff | NOTE | 2026-11-22 | "Wait for the current receipt and greenfield owners to report"; zero inbound references | Delete (Q1) |
| `DESIGN-EARLY-GOAL.md` | Early `PLANNING` Goal | OBS (self-declared superseded) | 2026-11-23 | Replaced by `DESIGN-TASK-CONTRACT.md` | Archive or HISTORICAL banner (Q1) |
| `DESIGN-FACT-CHANGE-ENDPOINT.md` | Trusted fact-change endpoint | PROP, withdrawn and parked | 2026-11-24 | Zero inbound references | Keep; banner PROPOSED (parked) |
| `DESIGN-HTP-METHODS.md` | Derived planning, typed ports | A-IMPL (H1 to H4), A-TGT (H5) | 2026-11-24 | Overtakes `planner-design.md` section 3. Pinned by 5 code files | Keep path |
| `DESIGN-LANGUAGE-FREE-DAYS.md` | Day handling without language words | PROP, not agreed | 2026-11-24 | Pinned by `taskplanner/dates.go` | Keep path |
| `DESIGN-MULTI-GOAL.md` | Several goals per conversation | A-IMPL (layer 1), A-TGT (2, 3) | 2026-11-25 | Pinned by migration `20261125100000` | Keep path |
| `DESIGN-ONE-SCENARIO-SUITE.md` | One capability set, one suite | A-TGT, steps 1 and 2 built | 2026-11-23 | Overlaps `test-pyramid.md`, `PROPOSAL-EVAL-PLATFORM.md` (concept 13) | Keep |
| `DESIGN-TASK-CONTRACT.md` | Task contract, input obligations | A-IMPL (steps A to E), A-TGT (G2 to G6) | 2026-11-23 | Header "proposed, not implemented" (M21). Pinned by 3 migrations, a pgTAP test, 15 code files | Keep path; fix banner |
| `EXECUTION-INFRASTRUCTURE-STUDY.md` | Study of execution and sandbox infrastructure; section 12 accepted by the owner | HIST (sections 0 to 8, 10, 11) + A-TGT (sections 4, 9, 12) | 2026-11-25, untracked | Cites "REACT-STRATEGY-PLAN.md §2b", which revision 3 does not have; 6 local absolute paths | Keep; extract the 14 accepted decisions into ADRs and the target architecture |
| `ROBOTELOS-AGENT-ADRS.md` | Register ADR-MA-001 to 009 | mixed: A-TGT and PROP | (c) 2026-11-23 | MA-004 and MA-005 are overtaken by owner decisions of 2026-11-25 (B7, B9). The ids are cited in 21 files outside this folder, one of them an applied migration | Keep path and ids; update statuses |
| `ROBOTELOS-AGENT-ARCHITECTURE.md` | Agent architecture | A-TGT, "Draft for review" | (c) 2026-11-23 | Predates the ReAct plan and the study | **Rewrite** as the one target architecture (section 4.4) |
| `ROBOTELOS-AGENT-CURRENT-STATE.md` | Inventory at commit `c0c4b11` | DUP of the progress ledger; two false claims | (c) 2026-11-23 | B4 | Replace by a short pointer to the ledger, or rewrite |
| `ROBOTELOS-AGENT-E2E-SCENARIOS.md` | Scenarios A to X | A-TGT | 2026-11-21 | Second scenario id scheme beside S1 to S50 (M10) | Keep; add id mapping |
| `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md` | Sequenced plan | PLAN | 2026-11-21 | "not authorization to begin production work" while work ran to ledger row E24 (M12) | Keep; banner; mark overtaken parts |
| `ROBOTELOS-AGENT-PRD.md` | Agent product requirements | A-TGT, "Draft for architecture review" | (c) 2026-11-23 | Restates PRD section 3 with a different identity list (concept 1) | Keep |
| `ROBOTELOS-AGENT-PROGRESS.md` | Progress ledger with proof table | **A-IMPL (status authority)** | rows to 2026-11-25 | Header says branch `codex/goal-planner-implementation`, commit `8860325` (M11) | Keep path; fix header |
| `ROBOTELOS-AGENT-SDK-DESIGN.md` | AgentSpec, API, CLI shapes | PROP | (c) 2026-11-23 | `Strategy` interface contradicts the ReAct plan (B6) | Keep; update section 5 |
| `ROBOTELOS-AGENT-TASKS.md` | Stories MA-* | PLAN | 2026-11-21, 11-22 | MA-REACT-01 and 02 overtaken by `REACT-STRATEGY-TASKS.md`; MA-REACT-02 (ADK comparison) contradicts Q1 (M13) | Keep; mark overtaken stories |
| `MCP-CAPABILITY-INVENTORY.md` | 223 earlier version MCP tools and mapping | HIST + A-IMPL (header section) | snapshot `60cbe6829` | Pinned by `capabilities/platform/catalog.go` | Keep path |
| `NEXT-SESSION-PROMPT.md` | Prompt for another worktree and branch | NOTE | (c) 2026-11-23 | Zero inbound references; local absolute path | Delete (Q1) |
| `PROPOSAL-EVAL-PLATFORM.md` | Test and eval platform proposal plus slice record | PROP + record | 2026-11-24 | Header "Nothing here is built"; body records B4b, B5a, B5b, S2a, S2b built. **Foreign uncommitted edit.** Pinned by `internal/architecture/release_test.go` | Keep. **Do not edit in this consolidation**; ask the owning session to fix the header |
| `REACT-STRATEGY-PLAN.md` | ReAct strategy plan, revision 3 | PLAN, A-TGT for `react` (owner answered Q0 to Q13) | 2026-11-25, untracked | Contradicts ADR-MA-005, SDK design section 5, ADR 0009 d.1 and d.6 | Keep; incorporate (section 4.4) |
| `REACT-STRATEGY-TASKS.md` | Checklist for the plan | PLAN | 2026-11-25, untracked | Top-level boxes: 59 open, 1 ticked (owner gate D1) | Keep |
| `STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md` | Research note | HIST | 2026-11-23 | none found | Keep; optional move to research (Q8) |

## 2. Concept to single authority

"Authority" is my recommendation. "Also stated in" lists what exists today.

| # | Concept | Recommended authority | Also stated in | Where they disagree (quotes) |
|---|---|---|---|---|
| 1 | Product invariants | `docs/PRD.md` section 3 (tooling already points there: `.claude/skills/robotelos-product`, `issue-writing`, `tooling/agent-stack`) | `AGENTS.md` "Architecture"; `ROBOTELOS-AGENT-PRD.md` section 3; `site/content/docs/concepts/architecture.md` | PRD 3.1: "A **Goal**, **Task**, **AgentExecution**, **AgentOperation**, external **Effect**, **Conversation**, and customer-visible **TaskResult** are distinct identities". ADR 0002 d.3: "**One Operation ledger** replaces the TypeScript Effect, AgentOperation, harness journal and tool-pipeline ledger." ROBOTELOS-AGENT-PRD rule 1 lists "Goals, Tasks, AgentExecutions, Operations, Effects, Conversations". Three lists, no mapping |
| 2 | Identity model (Goal, Task, AgentExecution, Effect, Conversation) | **Missing.** Create one glossary section in the target architecture (section 4.4) that maps each identity to its table and package | PRD 3 and 5.3; ADR 0001 ("AgentRun"); ADR 0002 ("Execution"); `goal-planner-behavior-plan.md` 5.4; `DESIGN-MULTI-GOAL.md`; `DESIGN-TASK-CONTRACT.md`; `project-structure.md` | goal-planner 5.4: "One Execution per Goal run (`goal_id`, `run_id`)". DESIGN-MULTI-GOAL: "A goal is one to one with a run". DESIGN-TASK-CONTRACT: "A task is the use of a capability." PRD 5.3: "Task results and external resources have their own identities and lifecycles." Code [V]: tables `robotelos_goals`, `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits`, `robotelos_facts`; no task table and no effect table; `robotelos_executions` is the legacy scaffold; `runtime/internal/tasks`, `effects`, `execution/runs` contain only `doc.go` |
| 3 | Engine and Operation ledger | ADR 0002 (decision); `engine-and-harness.md` after rewrite (as built) | `goal-planner-behavior-plan.md` 5.4; `learnings-restate-temporal.md`; PRD 5.4; `features/durable-substrate-slice.md`; `site/.../execution-model.md`; study section 1 | PRD 5.4: "Runtime engine adapters (for example DBOS, Restate, or Temporal) are replaceable" and section 12: "Choose the first durable engine after comparing recovery semantics with the existing DBOS path". ADR 0002: "No external durable engine is adopted" and "The project owner also excluded DBOS". `runtime/internal/durability/doc.go`: "Engine selection remains an evidence-gated architecture decision." Effect state names: PRD "`PLANNED`, `DISPATCHED`"; ADR 0002 "`AUTHORIZED`, `DISPATCHING`"; code outcome `APPLIED`, `NOT_APPLIED`, `UNKNOWN` (`engine/types.go:111-113`) |
| 4 | Harness and execution providers | One rewritten `engine-and-harness.md` plus a new ADR from study decisions 2, 12, 14 | ADR 0001; ADR 0002 "Consequences"; `AGENTS.md:32`; `harness/AGENTS.md`; `project-structure.md`; study sections 0, 3.5, 4; ReAct plan Q2, S-a; `ROBOTELOS-AGENT-SDK-DESIGN.md` 5; `execution-sdk/README.md` | See B6. Also `execution-sdk` and `runtime/internal/execution/providers/doc.go` ("selects and coordinates engine-facing ExecutionProviders") against study headline 2: "`engine.Provider` is the Execution Provider. `hosts.ExecutionHost` is the Sandbox Provider" and decision 2 (accepted): "add no third ... remove the two empty packages" |
| 5 | Planner, Goal Manager, behavior tree | Target architecture (section 4.4) for the overview; `DESIGN-HTP-METHODS.md`, `DESIGN-TASK-CONTRACT.md`, `DESIGN-MULTI-GOAL.md` for the parts | `goal-planner-behavior-plan.md` 5; `planner-design.md`; `earlier-version-analysis.md`; `site/.../goals-and-planning.md`; `AGENTS.md:11` | goal-planner 5.3 title: "Behavior Tree (`runtime/internal/planning/behavior`, evaluator in `harness/internal/behavior`)". `engine-and-harness.md` rule 5: "The Goal Manager, the planner and the behavior tree are Runtime, never in a sandbox". `docs/README.md:82-83` lists `harness/internal/behavior/evaluator` as legacy. Catalog in the prompt: `planner-design.md` design against DESIGN-HTP quoting its source: "The Planner MUST NOT be required to see every Skill and Capability in the entire system" |
| 6 | Capability layer and catalog | New ADR promoting ADR-MA-004 with study section 4.2 (owner accepted decision 1 on 2026-11-25) | `ROBOTELOS-AGENT-ADRS.md` MA-004; `ROBOTELOS-AGENT-ARCHITECTURE.md` 3; `ROBOTELOS-AGENT-TASKS.md` MA-CAP-01; `DESIGN-HTP-METHODS.md` H5; `planner-design.md` 3; ReAct plan section 7 T2; PRD 5.3; `MCP-CAPABILITY-INVENTORY.md` | See B4 and B9. Also naming: `runtime/internal/catalog` is "the manifest of the acceptance scenarios" (its package comment), not a capability catalog |
| 7 | Release, deploy, rollout, fleet sync | ADR 0013 (release, databases), 0015 (sync), 0018 (rollout), 0014 (pools), once accepted; `control-plane-poc.md` as the as-built record | `hybrid-control-plane-prd.md` and plan; `canary-and-blue-green-plan.md`; `web-slices-on-control-plane.md`; `mcp-servers-slice.md`; ADR-MA-003; ReAct plan 1a (R-DYN), 3.10, 3.11; `site/content/docs/fleet/*` | Hybrid plan table: "M4 ... over gRPC, WebSocket and HTTP+SSE fallbacks" against ADR 0015 update: "The WebSocket and HTTP+SSE fallbacks ... were replaced by the grpc-gateway mapping". Hybrid plan: "M6 canary routing, M7 hardening \| Not started" against canary plan: "**slices 1 to 5b built** (2026-11-18)". Release schema: `mcp-servers-slice.md` "release schema 3"; `CLAUDE-HANDOFF.md` "current schema (4)". No document lists the schema fields per version |
| 8 | Control plane resources and API | ADR 0012 and `multi-surface-operations.md` (rules); the slice documents (as built); the protos are the contract | PRD 5.1; hybrid PRD; `ROBOTELOS-AGENT-SDK-DESIGN.md` 2 to 4 | PRD 5.1 names "`AgentDefinition`, immutable `AgentVersion`, `EnvironmentRevision`, `Deployment`, `ChannelRouting`". Built tables [V]: `agents`, `agent_versions`, `agent_releases`, `environments`, `deployments`, `active_agent_versions` (renamed to `agent_rollouts` by `20261118210000` according to `web-slices-on-control-plane.md:124` [I]), `workspace_channels`. SDK design shows `apiVersion: robotelos.io/v1alpha1`, `kind: Agent`, `robotelos apply --account ... --command-id` as "Illustrative"; not checked against the CLI |
| 9 | SDK | `sdk-strategy.md` for the protocol SDKs; `ROBOTELOS-AGENT-SDK-DESIGN.md` for AgentSpec. One index line must say which "SDK" is which | `project-structure.md`; `agent-sdk/README.md`; `execution-sdk/README.md`; ADR 0001, 0002 | `project-structure.md`: "`execution-sdk` \| Engine-facing `ExecutionProvider` contract ... Public extension SDK" and "The Go client SDK is deferred". `docs/README.md:82`: `execution-sdk` is "Legacy scaffolding (do not extend)". `sdk-strategy.md`: Client SDK "Today: `protocol/client`". [V] no Go file outside `execution-sdk/` and `agent-sdk/` imports either |
| 10 | Protocol and conversation API | `protocol-v1-proposal.md` (specification) and `protocol-slices.md` (what is built) | `protocol/README.md`; `site/content/docs/specification/*` (13 pages); ADR 0010; `conversation-model.md`; `protocol-slice-multimodal.md`; `ROBOTELOS-AGENT-ARCHITECTURE.md` 6 | `protocol-v1-proposal.md`: "Nothing here was built or validated against a schema; the JSON examples are illustrations" and "this document prevails". `site/.../status.md`: "read the [Specification] for the exact behaviour of every feature". Two specifications, no stated precedence. Name: "RoboCoP" (proposal) and "Robotelos Conversation API" (ReAct plan scope line) |
| 11 | Observability | `observability.md` (built) with ADR 0006 | ReAct plan "Obs" and 3.13; `test-pyramid.md`; `site/.../guides/observability.md` | `docs/README.md:46` "Proposal" against `observability.md:2` "Status: **built**". `observability.md:164` and ADR 0006 line 14 name `runtime/internal/telemetry`; [V] it does not exist; `otelsetup/` and `runtime/internal/obs` do |
| 12 | Security and secrets | **Missing as one document.** Create `docs/architecture/security.md` as an index of decisions, not new content | ADR 0005, 0016, 0007, 0012; `rls-multitenancy.md`; `account-identity-migration.md`; `mcp-clients.md`; `open-source-security.md`; ADR-MA-009; ledger "Security review"; study section 5; ReAct plan Q5, Q7 | ADR 0005 (Proposed) chooses "KMS envelope encryption, Secrets Manager". Ledger [V]: key backends "a PEM file ... OpenBao Transit ... Done", "AWS KMS provider ... **Open**". ADR 0016: "No Broker or key-provider code exists yet" against [V] `runtime/internal/controlplane/signingkeys/openbao/` |
| 13 | Testing and eval strategy | `test-pyramid.md` (layers) plus `PROPOSAL-EVAL-PLATFORM.md` (platform) once the owner agrees; `AGENTS.md` "Coverage" for the gate | `conversation-model-plan.md` 4; `measurement-design.md`; `benchmarks.md`; `fault-injection-strategy.md`; `DESIGN-ONE-SCENARIO-SUITE.md`; `ROBOTELOS-AGENT-E2E-SCENARIOS.md`; `voice-quality-test-plan.md`; `STUDY-TOD-*`; `control-plane-test-coverage.md`; goal-planner section 7 | `test-pyramid.md`: "Nothing here is built" against [V] `runtime/cmd/robotelos-e2e`, `runtime/internal/e2e` existing and citing it. Scenario ids: S1 to S50 (goal-planner 7, `runtime/internal/catalog`) and A to X (`ROBOTELOS-AGENT-E2E-SCENARIOS.md`); no mapping found |
| 14 | MCP | Three documents, one per meaning, named in the index: (a) Robotelos as MCP server: `mcp-clients.md`; (b) MCP servers as resources: `mcp-servers-slice.md`; (c) MCP tools at run time: ReAct plan 3.10 | ADR 0009; `MCP-CAPABILITY-INVENTORY.md`; `multi-surface-operations.md` | ADR 0009 d.1: "**Genkit Go is the model, tool, MCP and skills layer.**" ReAct plan 3.10: "**Client.** `mcpclient.Client`, one session per call" ([V] `go.mod:22` `modelcontextprotocol/go-sdk`) and 3.9: "Genkit's skills middleware is not used" |

## 3. Inconsistencies, outdated assumptions, obsolete concepts

Severity: **B** blocking for a coding agent (it would build the wrong thing or in the wrong place), **M** misleading, **C** cosmetic.

### Blocking

- **B1 [V]. Three different "current work" pointers.** `AGENTS.md:9`: "Current work: `docs/architecture/protocol-slices.md`". That document says (line 5): "Execution (ADR 0002) is not part of these slices; the agent is mocked behind the `server.Agent` port." `docs/README.md:62-77` "Current work" describes only the web migration. The branch's real work is the ledger (`ROBOTELOS-AGENT-PROGRESS.md`, row E24, 2026-11-25) and the ReAct plan; neither is named as current anywhere.
- **B3 [V]. `project-structure.md` is listed as canonical ("Module layout") and describes a scaffold that no longer exists.** "Runtime Goal/Task/planner/behavior/durability/persistence/effect packages currently mark ownership boundaries; they do not yet implement those product capabilities." "it is not served by the current health-only Runtime processes." "The first durable Substrate proof and durable-engine selection remain unimplemented." It omits `runtime/internal/engine`, `controlplane/*`, `fleet`, `fleetlink`, `releasestore`, `operator`, `platform`, `voice`, `faultkit`, `otelsetup`, `ui`. It directs work into `internal/tasks`, `internal/effects`, `internal/execution/runs`, `internal/durability`, which are `doc.go` only and have no importer.
- **B4 [V]. `ROBOTELOS-AGENT-CURRENT-STATE.md` states two things that the code and newer documents deny.** (a) "The runtime also supports a separately configured ReAct agent with pinned skills and tools using Genkit Go" and the row "ReAct runtime \| **Separate configured mode**". Code: `fleet/agent.go:371` `if strategy != "goal_task" { return fail("Blocked", ... "is not wired for execution")`; `configprovider/provider.go:84` the same; `REACT-STRATEGY-PLAN.md:3` "Nothing is built". (b) "Postgres-backed capability records exist (... control-plane capability APIs)". Code: `capabilities/registry.go:27-33` builds the registry from three Go literals; no proto under `api/proto/robotelos/controlplane/v1` defines a capability resource (only `models.proto` has a `capabilities` string list); study F1 says the same.
- **B5 [V]. The architecture skill tells agents to ignore `Proposed` ADRs, and four built subsystems are `Proposed`.** `.claude/skills/architecture-context/SKILL.md`: "`Proposed`: written, not agreed. Do not treat it as a constraint." ADR 0013 (three migration chains exist, `db/README.md`: "Three chains ... (ADR 0013)"), 0015 (`runtime/internal/controlplane/fleetsync`, `fleet.proto`), 0018 (`AgentRollouts` service, `platform.proto:148`) and 0014 (`runtime_pool_intents`, operator `AgentRuntimePool`) all carry "Proposed".
- **B6 [V]. Four descriptions of the harness and strategy contract.** (1) `AGENTS.md:32` and `harness/AGENTS.md`: "The Harness contract is `api/proto/robotelos/harness/v1/harness.proto`"; the proto has only `rpc Start` and `rpc Inspect`. (2) ADR 0002: "The Harness contract is one bidirectional stream ... Harness messages: `Invoke`, `Model`, `Emit`, `Yield`." (3) ReAct plan Q2 and 3.1: "an **in-process step executor speaking the harness message set**", new package `ri/steps`, "No Go interface is added for \"strategy\"". (4) `ROBOTELOS-AGENT-SDK-DESIGN.md` 5: `type Strategy interface { Step(context.Context, StepInput) (StepProposal, error) }`. An implementer of `react` cannot tell which is binding without reading all four.
- **B7 [V]. ADR-MA-005 "Storage (decision of 2026-11-22)" contradicts the owner's answers of 2026-11-25 and the legacy list.** MA-005: "the ReAct runtime uses the data-plane tables that are already deployed (`robotelos_executions`, `robotelos_dispatch_outbox`, `robotelos_engine_operations`, ...) and adds no ReAct-specific table." `docs/README.md:82-83` lists `20261113120000_durable_dispatch.sql` and "the old dispatch outbox" as "Legacy scaffolding (do not extend)". ReAct plan Q2: "The Operation ledger, no new engine table"; Q5: "New data-plane table written by `releasestore`"; 3.10: "New table `serving_connections` in the data chain". `CLAUDE-HANDOFF.md` repeats the older decision.
- **B9 [V]. ADR-MA-004 still says "Recommended; owner confirmation required."** The study header says: "**The owner accepted all recommendations of section 12 on 2026-11-25**", and decision 1 there is "Make capabilities control-plane resources resolved into the release (accept ADR-MA-004) before any Wasm work? Yes." The ledger row "Goal strategy on a release-scoped capability catalog ... **Open** (MA-CAP-01)" is consistent with "accepted, not built"; the register is not.

### Misleading

- **M0 [V]. Systematic: the status line at the top says nothing is built, a status section at the bottom says what was built.** `engine-and-harness.md:3` against its section 6 ("Built, test first, and run through real processes"); `e1-real-composition-plan.md:3` against section 7; `planner-design.md:3` against section 12 ("Work items 3 to 5 are built"); `protocol-slice-multimodal.md:3` against section 9 ("**P1 built**"); `realtime-delivery-design.md:3` against lines 223-225 ("**Built 2026-11-17**"); `measurement-design.md:3` against line 155 ("M1 is built"); `voice-e2e-plan.md:3` against "Status of the PoC"; `fault-injection-strategy.md:3` against "Phase 0 status ... Built"; `web-slices-on-control-plane.md:3` ("proposal, no code") against "Step 2: done" to "Step 6a: done"; `conversation-model.md:3` against `conversation-model-plan.md` section 9; `DESIGN-TASK-CONTRACT.md` ("proposed, not implemented") against ledger section 4b steps A to E "Done"; `PROPOSAL-EVAL-PLATFORM.md:3` against its lines 200, 504, 578; `test-pyramid.md:3` [I for the extent] against the existing `robotelos-e2e`.
- **M1 [V]. Stale rows in `docs/README.md`.** Line 21 "Plan, not started" (canary; the plan says slices 1 to 5b built). Line 43 "Plan (not built)" (`slice-3-plan.md` says "**Steps 1 to 6 are built**"). Line 46 "Proposal" (`observability.md` says built). Line 14 "Proposal" (ADR 0009 says "Accepted for model access, 2026-11-16"). Line 47 "Proposal (not built)" (`deployment-units.md` says superseded in part by ADR 0011, which is built).
- **M2 [V]. 28 documents are not in the index.** ADR 0003, 0004, 0005, 0006, 0016, 0017. Architecture: `engine-and-harness.md`, `feature-candidates.md`, `learnings-restate-temporal.md`, `measurement-design.md`, `planner-design.md`, `earlier-version-analysis.md`, `test-pyramid.md`. robotelos-agent: the seven `DESIGN-*`, `CLAUDE-HANDOFF`, `EXECUTION-INFRASTRUCTURE-STUDY`, `MCP-CAPABILITY-INVENTORY`, `NEXT-SESSION-PROMPT`, `PROPOSAL-EVAL-PLATFORM`, `REACT-STRATEGY-PLAN`, `REACT-STRATEGY-TASKS`, `STUDY-TOD-*`.
- **M3 [V]. "Canonical (implement from these)" contains documents that are not specifications.** A handoff (`claude-handoff-personas-mock-users.md`, line 51), learnings (`learnings-go-libraries.md`, `learnings-mastra-server.md`), a superseded ADR (0007), a coverage measurement. The label has lost its meaning.
- **M4. Dangling references.** [V] `docs/README.md:60` and `README.md:75` to `docs/development/concurrent-worktrees.md` (no `docs/development/`). [V] ADR 0015 line 75 to `docs/architecture/learnings-kine.md` (exists only untracked in the main checkout). [V] `hybrid-control-plane-implementation-plan.md:71-72` to `learnings-argocd.md`, `hybrid-gap-analysis.md`, `docs/review/hybrid-control-plane-prd-review.md`. [V] `open-source-security.md:27` to `SECURITY.md` (none at the root or in `.github/`). [V] `CONTRIBUTING.md:48` to `site/content/docs/guides/testing.md` (not in `git ls-files site/content`). [V] `observability.md:164`, ADR 0006 line 14, `measurement-design.md:235` to `runtime/internal/telemetry`. [V] ADR 0015 evidence `fleetsync`, `fleetsync/http.go` (the package is `runtime/internal/controlplane/fleetsync`; no `http.go`). [V] the study cites "`REACT-STRATEGY-PLAN.md` §2b" twice; revision 3 has no such section. [I] `PROPOSAL-EVAL-PLATFORM.md:62` cites `docs/architecture/adr-unified-agent-testing.md`; probably a path in the earlier version, not marked as such.
- **M5 [V]. `docs/PRD.md` status and open decisions are from the first week.** Status: "Initial product and architecture proposal for a comparative Go prototype". Section 12 lists as open: module path (settled: `project-structure.md` "`github.com/robotelos/robotelos`"), "REST, gRPC, or both" (settled: ADR 0012), "first durable engine" (settled: ADR 0002), "migration tool" (settled: `db/README.md`, own runner).
- **M6 [V]. Stale sentences inside accepted ADRs.** ADR 0001 status: "durable engine choice remains open". ADR 0002: heading "## Decision (proposed)". ADR 0011 d.2: "The default is `engine`, which keeps today's behaviour"; code `dataplane/roles.go:25`: `Default: RoleDispatch`. ADR 0013: "ADR 0011 and ADR 0012 on branch `feat/goal-manager`; those documents are not yet on `main`".
- **M7 [V]. `engine-and-harness.md` section 1 is the opposite of today.** "Engine (new) ... Run by tests only." "Data plane, role `gateway` ... Its only agent is the **mock agent**." "Data plane, role `engine` ... **not the engine above.**" Its own section 6 and `gateway/config.go:259` (`ROBOTELOS_GATEWAY_AGENT` default `goal`) say otherwise.
- **M8 [V/I]. `features/README.md` still names the legacy slice as active.** [V] "## Active feature - Durable execution and Substrate provider slice"; `docs/README.md` calls the same file legacy. [I] Study F7: `features/local-development.md:150` says Substrate `v1.0.0-rc.1`; [V] `go.mod:29` pins `v1.0.1`.
- **M9 [V]. Terms with several meanings and no glossary.** *Execution / AgentExecution / AgentRun / run* (concept 2). *engine role*: until 2026-11-17 the legacy outbox worker, now the ADR 0002 engine (`roles.go:16-18`). *catalog*: capability catalog and the scenario manifest package. *SDK*: four meanings (concept 9). *MCP*: three meanings, plus RoboCoP. *"Agent Harness"*: the owner's picture uses it for the engine; study decision 14 (accepted) renames the box to "Engine". *PRD*: three documents; ADR 0014 "PRD section 18" and ADR 0017 "The PRD (§13, §18)" mean the hybrid PRD, because `docs/PRD.md` ends at section 12.
- **M10 [V]. Two scenario catalogs.** S1 to S50 (`goal-planner-behavior-plan.md` section 7; `runtime/internal/catalog` doc comment) and A to X (`ROBOTELOS-AGENT-E2E-SCENARIOS.md`). No document maps one to the other.
- **M11 [V]. Ledger header is behind its own rows.** `ROBOTELOS-AGENT-PROGRESS.md:3`: "Status as of 2026-11-24, branch `codex/goal-planner-implementation`, committed through `8860325`". The branch is `feat/goal-agent-unified`, `8860325` is 80 commits behind HEAD, and row E24 is dated by commit `aef46532`.
- **M12 [V]. Review gates that were never closed on paper.** `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`: "It is not authorization to begin production work before the architecture, API, scenario and task documents receive staged review." `ROBOTELOS-AGENT-TASKS.md`: "Do not treat the presence of a story as approval to start production work." Ledger: "Eight planning documents \| Done (written), **not review-accepted**". Work proceeded through E24. The documents `ARCHITECTURE`, `PRD`, `SDK-DESIGN` still say "Draft for review".
- **M13 [V]. ADK.** ADR-MA-005 title: "compare ADK before framework adoption"; `ROBOTELOS-AGENT-TASKS.md` MA-REACT-02: "Compare the ReAct reference with ADK"; ledger row lists "ADK comparison" as open. ReAct plan Q1 (owner): "No ADK, no Genkit loop." `ROBOTELOS-AGENT-ARCHITECTURE.md` 4: "Do not add ADK or reopen framework selection".
- **M14 [V quotes, I reading]. ADR 0009 against the ReAct plan.** ADR 0009 d.1 "Genkit Go is the model, tool, MCP and skills layer"; d.6 "The adapter always sets `SkillPaths` or `SkillFS` explicitly". ReAct plan 3.9: "Genkit's skills middleware is not used (ADR 0009 d.6)"; 3.10 uses `mcpclient`. The plan narrows ADR 0009 to model access; the ADR does not say so.
- **M15 [V]. The public site restates the architecture and is stale in at least one place.** `site/content/docs/project/status.md`: "The built-in agent is a deterministic mock." Code: `gateway/config.go:259` default `goal`. `site/content/docs/concepts/*` (architecture, execution model, goals and planning) and `specification/*` are not named in `docs/README.md` as a second place where architecture is stated.
- **M16 [V]. Stale status tables.** `web-migration-plan.md:370-373`: Prompts, Skills, MCP servers, Agents "not started"; each has a slice document saying built. `hybrid-control-plane-implementation-plan.md:19`: "M6 canary routing ... Not started".
- **M17 [V]. Two external works are cited as the basis and neither is in the repository.** `work-and-evidence-development-plan.md`: "*Goal Managers, Task Planners and Behavior Trees in LLM-Based Multi-Agent Systems*, Edition 0.7 vom 20. November 2026". `DESIGN-TASK-CONTRACT.md` and the ledger: "the book \"Reliable Conversational Agents\" v1.4; I only have its PDF". `ROBOTELOS-AGENT-ARCHITECTURE.md` 3.1 traces requirements to "Ch. 5 ... App. A.13" of "the architectural study" without naming which.
- **M18 [V]. Two documents are in German** (`work-and-evidence-*.md`); the other 102 are English.
- **M19 [V]. `rls-multitenancy.md:2`:** "Not yet on the execution tables (`robotelos_executions`, `robotelos_dispatch_outbox`)". Migration `20261113120400_execution_rls.sql` begins: "Row level security for the execution tables".
- **M20 [V]. `PROPOSAL-EVAL-PLATFORM.md` is three things at once and is being edited by another session.** A proposal ("for agreement"), a decision record ("Decisions taken by the owner on 2026-11-24: D1 ... D6 ... D4 is decided differently from the text below") and a build log. The working tree diff adds a paragraph "S3a built". I propose no edit; the owning session should correct the header.
- **M22 [V]. Doc-only packages keep comments that contradict accepted decisions.** `runtime/internal/durability/doc.go`, `execution/providers/doc.go`, `execution/runs/doc.go`, `tasks/doc.go`, `effects/doc.go`, `harness/internal/behavior/evaluator/doc.go`. Study decision 2 (accepted) removes two of them. This is code, reported here because the comments act as documentation.
- **M23 [V]. `AGENTS.md:11`**: "Do not add planner, Goal Manager, Behavior Tree or multi-agent features unless the task asks for them." The clause "unless the task asks" keeps it correct, but together with B1 it tells a new agent that the mainline of this branch is out of bounds.

### Cosmetic

- **C1 [V].** ADR 0016: "Numbered 0016 because the branch ... already uses 0008 to 0015; renumber again if that changes." The numbers are now fixed; the sentence can go.
- **C2 [V].** `README.md:38`: "`docs/adr/` Accepted architecture decisions"; 10 of 18 carry "Proposed" (0003, 0004, 0005, 0007, 0010, 0013, 0014, 0015, 0016, 0018).
- **C3 [V].** `hybrid-control-plane-implementation-plan.md:57`: "River is **rejected** (ADR 0002; license)"; the deciding ADR is 0017.
- **C4 [V].** File naming: `robotelos-agent/` uses UPPER-CASE names, everything else kebab-case.
- **C5 [V].** 9 of 104 documents carry an SPDX comment; `REUSE.toml:30` covers `docs/**`, so the comment is not needed.
- **C6 [V].** 15 local absolute paths (`C:\Users\<user>\...`) in 8 documents of a repository that PR #61 cleaned for publication: `admin-ui-migration-plan.md`, `claude-handoff-personas-mock-users.md`, `personas-mock-users-slice.md`, `earlier-version-analysis.md`, and in robotelos-agent `CLAUDE-HANDOFF.md`, `NEXT-SESSION-PROMPT.md`, `EXECUTION-INFRASTRUCTURE-STUDY.md`, `REACT-STRATEGY-PLAN.md`.

## 4. Proposed structure

### 4.0 Constraint that shapes the proposal

Moving files is expensive here and partly impossible to complete. Nine documents are cited by path from **applied migrations**, and `runtime/internal/migrate/migrate.go:169` refuses a migration whose checksum changed ("add a new migration instead"). `ADR-MA-00x` ids are cited in 21 files outside the robotelos-agent folder (code, tests and the applied migration `db/control/migrations/20261122180000_claimed_role.sql`). So: **fix status and index first, move little, never rename a pinned path or an ADR-MA id.**

### 4.1 Directory tree (target)

```
docs/
  README.md                      entry point for people and agents (4.2)
  PRD.md                         product invariants (path fixed by tooling)
  adr/                           numbered decisions; 0019+ for the new ones (5, step 5)
  architecture/
    README.md                    NEW: map of the platform, concept -> authority (4.3)
    project-structure.md         REWRITTEN: packages as they are
    engine-and-harness.md        REWRITTEN sections 1 to 3: engine, providers, harness
    security.md                  NEW: index of security decisions (concept 12), no new content
    <all other files stay where they are>
    robotelos-agent/
      README.md                  NEW: entry point for the agent runtime (4.4)
      ROBOTELOS-AGENT-ARCHITECTURE.md   REWRITTEN: the one target architecture
      ROBOTELOS-AGENT-PROGRESS.md       the one status ledger
      ROBOTELOS-AGENT-ADRS.md           register, ids stable
      DESIGN-*.md, REACT-STRATEGY-*.md, PROPOSAL-*.md, studies   unchanged paths
  migration/web-feature-inventory.md
  archive/                       ONLY if the owner answers Q1 with "archive"
```

Optional and low value (Q8): a `docs/research/` directory for the six `learnings-*`, `earlier-version-analysis.md`, `feature-candidates.md`, the two studies. The inbound lists are in 5, step 7; I recommend not doing it now.

### 4.2 `docs/README.md` (rewrite)

1. Five lines: what Robotelos is, and "the code is the proof of what shipped" (the skill already says this).
2. **Start here for coding agents**: `AGENTS.md`, then `PRD.md` section 3, then `architecture/README.md`. One line: "Current work is listed in `architecture/README.md`, section Current work."
3. Four tables, one per banner (4.5): IMPLEMENTED, TARGET, PROPOSED, HISTORICAL. Every file under `docs/` appears in exactly one row. Drop the word "Canonical".
4. ADR table with number, title, status copied from the ADR.
5. "Also stated elsewhere": `site/content/docs/` is the public documentation; where it differs from `docs/`, `docs/` wins until the site is updated.
6. "Legacy scaffolding" paragraph, kept, with the doc-only packages added.
7. Remove the row for `development/concurrent-worktrees.md` or restore the file (Q7).

### 4.3 `docs/architecture/README.md` (new)

1. One component picture with the terms of study section 0: Control plane, Engine, Capability layer, Execution providers, Sandbox provider, Harness, Gateway, Fleet agent, Operator.
2. Glossary that settles M9: Execution = run (`robotelos_engine_runs`); Operation; Goal; Task = plan step; Effect = Operation of kind capability with a provider outcome; legacy `robotelos_executions`. This needs the owner's confirmation (Q4).
3. The concept table of section 2 of this report, reduced to concept, authority, status.
4. **Current work**: three lines, each a link: web migration (`web-migration-status.md`), agent runtime (`robotelos-agent/README.md`), protocol backlog (`protocol-slices.md`).
5. Per area (protocol, control plane, data plane and engine, voice, web, testing, operations) a list of documents with their banner.

### 4.4 `docs/architecture/robotelos-agent/README.md` (new) and the target architecture

`README.md`:
1. Reading order: `ROBOTELOS-AGENT-ARCHITECTURE.md` (target), `ROBOTELOS-AGENT-PROGRESS.md` (what is built, with proofs), `ROBOTELOS-AGENT-ADRS.md` (decisions), then the plan that is being executed.
2. Table of the 24 files with banner and one line.
3. "Being executed now": `REACT-STRATEGY-PLAN.md` and `REACT-STRATEGY-TASKS.md`; "Accepted, not yet planned": study section 12 decisions.
4. Scenario id mapping S1 to S50 and A to X (M10).

`ROBOTELOS-AGENT-ARCHITECTURE.md` rewritten as the single TARGET document must take in:
- from the ReAct plan: the decision log Q0 to Q13 and S-a to S-e, requirement R-DYN, the package table 3.1, the message and key table 3.3, approvals 3.7;
- from the study: the terminology table (section 0), the component view 4.1, the capability layer 4.2, the 14 accepted decisions of section 12, the roadmap 8.1;
- from the DESIGN notes: one paragraph each with a link (task contract, multi-goal, derived planning);
- a section "Implemented today" that only links to ledger rows, so status lives in one place.

### 4.5 Status banners

One line, the first line after the title, same form in every document under `docs/`:

```
> **Status: IMPLEMENTED** | as of 2026-11-25 | proof: <test, ledger row or package> | owner decision: <date or ADR>
> **Status: TARGET** | accepted by the owner on <date> | built: <none | parts, see section N>
> **Status: PROPOSED** | written <date> | not agreed | built: none
> **Status: HISTORICAL** | superseded by <file> on <date> | kept for the reasoning
```

Rules:
- Exactly one banner per document. A document that is part built uses TARGET with `built: parts, see section N`; the detail stays in its status section.
- The banner is changed in the same commit that changes what it describes. A banner that says IMPLEMENTED names a proof that can be rerun.
- ADRs keep their own `Status:` vocabulary (Proposed, Accepted, Superseded) and add `Implemented: yes | partly | no` on the next line. This resolves B5 without changing the meaning of "Proposed".
- `docs/README.md` copies the banner word; a script or a test can compare them later (not proposed now).

### 4.6 `AGENTS.md` pointer changes (three lines, no rewrite)

`AGENTS.md` has uncommitted owner edits in the main checkout, and the two checkouts already differ. I propose only these line-level changes, for the owner to apply:
- Line 9: replace "Current work: `docs/architecture/protocol-slices.md`." by "Current work: see `docs/architecture/README.md`, section Current work."
- Line 8 (main checkout variant): drop "Do not implement from `docs/archive/`" unless Q1 restores an archive; drop `docs/HANDOFF.md`.
- Line 32: add "(prototype: `Start` and `Inspect`; the stream of ADR 0002 is not built)".
Nothing else in `AGENTS.md` needs to change for this consolidation.

## 5. Move, archive, delete, merge plan (ordered)

### 5.0 Paths that must not move

Cited from applied migrations [V]: `goal-planner-behavior-plan.md` (6), `web-slices-on-control-plane.md` (5), `DESIGN-TASK-CONTRACT.md` (3 and a pgTAP test), `observability.md` (2), `engine-and-harness.md`, `planner-design.md`, `protocol-slice-multimodal.md`, `hybrid-control-plane-prd.md`, `DESIGN-MULTI-GOAL.md`. Cited from build or tooling files: `PRD.md` (skills, `tooling/agent-stack`), `benchmarks.md` (`AGENTS.md`, `Makefile`, `scripts/bench.ps1`), `control-plane-test-coverage.md` (`.testcoverage.yml`), `voice-quality-test-plan.md` and `fault-injection-strategy.md` (workflows, `Makefile`).

### Step 1. Index and banners, no file moves

- Rewrite `docs/README.md` (4.2). Fix M1, M2, M3.
- Add banners (4.5) to the documents of M0, M7, M19, M21 and to every ADR. Skip `PROPOSAL-EVAL-PLATFORM.md` (foreign edit).
- Fix dangling references of M4 in the documents that hold them.
- Inbound references to update: none.

### Step 2. Delete session notes (if Q1 = delete)

| File | Inbound references to update |
|---|---|
| `robotelos-agent/CLAUDE-HANDOFF.md` | none |
| `robotelos-agent/NEXT-SESSION-PROMPT.md` | none |
| `architecture/claude-handoff-personas-mock-users.md` | `docs/README.md:51` |

Before deleting: copy the five "Decisions from the user" of `CLAUDE-HANDOFF.md` into `ROBOTELOS-AGENT-ADRS.md` or the ledger where they are not already recorded (the `state_machine` decision of 2026-11-22 is in MA-003; the "no destructive cleanup" decision is, as far as I found, only in the handoff [I]).

### Step 3. Mark superseded documents HISTORICAL in place (or archive if Q1 = archive)

| File | Inbound references (to update only if the file moves) |
|---|---|
| `robotelos-agent/DESIGN-EARLY-GOAL.md` | `DESIGN-TASK-CONTRACT.md`, `ROBOTELOS-AGENT-PROGRESS.md`, `ROBOTELOS-AGENT-TASKS.md` |
| `architecture/e1-real-composition-plan.md` | `docs/README.md`, `engine-and-harness.md`, `planner-design.md` |
| `architecture/slice-3-plan.md` | `docs/README.md`, `protocol-slices.md` |
| `architecture/deployment-units.md` (do not move) | `docs/README.md`, ADR 0005, 0011, 0016, `e1-real-composition-plan.md`, both hybrid documents, `queues-and-schedulers.md`, `slice-3-plan.md`, `runtime/internal/gateway/config.go` |

### Step 4. Rewrites in place

1. `architecture/project-structure.md` (B3). Inbound: `docs/README.md`, `goal-planner-behavior-plan.md`; no path change.
2. `architecture/engine-and-harness.md` sections 1 to 3 (M7, B6). No path change.
3. `robotelos-agent/ROBOTELOS-AGENT-ARCHITECTURE.md` (4.4). Inbound: `docs/README.md`, `CLAUDE-HANDOFF.md` (deleted in step 2).
4. `robotelos-agent/ROBOTELOS-AGENT-CURRENT-STATE.md`: replace the status table by a pointer to the ledger; keep the web UI surface sections (B4). Inbound: `docs/README.md`.
5. `docs/PRD.md` status line and section 12 (M5). Section 3 unchanged.
6. `robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md` header only (M11).

### Step 5. Decisions into ADRs (merge)

- Update statuses in `ROBOTELOS-AGENT-ADRS.md` in place: MA-004 accepted 2026-11-25 (study d.1); MA-005 retitled and its storage paragraph replaced by ReAct Q1, Q2, Q5; MA-003 "implemented for the Control API and releases (ledger P03, P05, I01)". Ids stay.
- New ADRs in `docs/adr/` (next free numbers 0019 and up) from the study's section 9 and 12, one per accepted decision group: execution provider and sandbox provider seams (d.2, d.12, d.14); Wasm scope (d.3 to d.8); Substrate sandboxes (d.9 to d.11); benchmarks gate (d.13). And one for the ReAct strategy (Q1, Q2, Q9, Q10, Q12, Q13, R-DYN) once revision 3 leaves DRAFT.
- Amend ADR 0009 (M14) and ADR 0011 (M6, fleet agent and operator).
- Ask the owner to set ADR 0010, 0013, 0014, 0015, 0018 to Accepted (Q3).
- Inbound references to update: `docs/README.md` ADR table; `ROBOTELOS-AGENT-ARCHITECTURE.md`; `REACT-STRATEGY-PLAN.md` (cites ADR-MA-004, 005, 009; ids unchanged, so no edit needed).

### Step 6. Small consistency edits

`features/README.md` "Active feature" (M8); `README.md:38` and `:75`; `CONTRIBUTING.md:48`; `web-migration-plan.md` table; `hybrid-control-plane-implementation-plan.md` table; `rls-multitenancy.md:2`; `site/content/docs/project/status.md` (M15); the doc comments of the doc-only packages (M22, with the code workstream).

### Step 7. Optional: `docs/research/` (only if Q8 = yes)

| File | Inbound references that would need updating |
|---|---|
| `learnings-dbos-postgres.md` | `docs/README.md`, `fault-injection-strategy.md`, `learnings-restate-temporal.md`, `PROPOSAL-EVAL-PLATFORM.md` (foreign), `slice-3-plan.md` |
| `learnings-durable-streams.md` | `docs/README.md`, `learnings-restate-temporal.md`, `protocol-slices.md` |
| `learnings-gardener.md` | `docs/README.md` |
| `learnings-go-libraries.md` | `docs/README.md`, `protocol-slice-multimodal.md`, `realtime-delivery-design.md` |
| `learnings-mastra-server.md` | `docs/README.md` |
| `learnings-restate-temporal.md` | ADR 0002, ADR 0003, `goal-planner-behavior-plan.md` |
| `earlier-version-analysis.md` | `PROPOSAL-EVAL-PLATFORM.md` (foreign) |
| `feature-candidates.md` | `measurement-design.md` |
| `STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md` | `NEXT-SESSION-PROMPT.md`, `PROPOSAL-EVAL-PLATFORM.md` (foreign) |

Two of these moves require an edit in the foreign-modified `PROPOSAL-EVAL-PLATFORM.md`. That is one more reason to skip step 7 for now.

## 6. Questions for the owner

1. **Archive or delete?** PR #61 removed the archive and the handoffs "from the public tree". Should superseded documents be deleted (git history keeps them), kept in place with a HISTORICAL banner, or moved to a restored `docs/archive/`? *Recommendation:* delete session notes (step 2); keep superseded designs in place with a banner (step 3); do not restore `docs/archive/`.
2. **Which `AGENTS.md` is the base?** The main checkout's text (with `docs/archive/`, `docs/HANDOFF.md` and the two new sections) or this branch's text? *Recommendation:* this branch's lines 1 to 83 plus the owner's two appended sections; then the three pointer changes of 4.6.
3. **Accept the built ADRs?** ADR 0010, 0013, 0014, 0015, 0018 are "Proposed" and built. *Recommendation:* set them to Accepted with `Implemented: yes | partly`, and state the open details as amendments; otherwise the skill tells agents to ignore them.
4. **Identity model.** Is "AgentExecution" the engine run (`robotelos_engine_runs`), and are Task and Effect meant to stay without tables of their own (Task = plan step, Effect = capability Operation with an outcome)? *Recommendation:* yes, record it in the glossary of `docs/architecture/README.md` and amend PRD 3.1 with one mapping sentence.
5. **Is the robotelos-agent review gate closed?** The plan, the tasks and the ledger say the planning documents are "not review-accepted", and work is at E24. *Recommendation:* declare `ARCHITECTURE`, `PRD` and `SDK-DESIGN` accepted as of a date after the rewrite of 4.4, and remove the gate sentences.
6. **ADR-MA-005 storage.** Confirm that the answers of 2026-11-25 (Operation ledger on `robotelos_engine_*`, a new `serving_connections` table in the data chain) replace the decision of 2026-11-22 that named `robotelos_executions` and `robotelos_dispatch_outbox`. *Recommendation:* yes; amend MA-005.
7. **`docs/development/concurrent-worktrees.md`.** Two indexes link to it and it is not on this branch. Was it lost in a merge, or does it live on another branch? *Recommendation:* restore it if it exists elsewhere; otherwise remove both links.
8. **`docs/research/`.** Move the learnings and studies? *Recommendation:* no move now; mark them HISTORICAL in the index.
9. **Language.** Translate the two German work-and-evidence documents? *Recommendation:* yes, English, same paths; they are an active plan.
10. **Normative external sources and the public site.** (a) Which work is the basis: "Goal Managers, Task Planners and Behavior Trees ..." edition 0.7, or "Reliable Conversational Agents" v1.4, and may either be cited in a public repository without being available? (b) Does `site/content/docs/specification/` or `protocol-v1-proposal.md` prevail for the protocol? *Recommendation:* (a) name one, cite by chapter, and copy the few rules that the code depends on into the target architecture; (b) `docs/` prevails until the site is declared the specification.
