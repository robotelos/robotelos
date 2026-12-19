# Proposal: order of work for the persistent personal agent (epic #592)

> Status: PROPOSED | 2026-12-18 | Proposal for the owner, not a plan to implement from. It aligns the issues of epic https://github.com/robotelos/robotelos/issues/592 with the requirements wiki (`robotelos-arc`, `main` at `79e0f78`) and with the ADRs, and it names what blocks what. Nothing here is decided; a slice that waits on an ADR below must not be started. Read from the issues, the wiki and the code of `main` at `b414737` on 2026-12-18; nothing was run. Marks: **Read** means read in the source named, **Inferred** means concluded from several sources and open to correction.

## 1. Why this document exists

The epic has six child issues, a gate issue (#294) and a shared-definition epic (#640) that overlaps it. Their owners wrote them separately, so a coding agent that picks one up cannot tell what must be decided first, which strategy it serves, or what it must not build. This document gives one order, the blocking decisions, and the rules every agent working on the epic needs. When the owner accepts or changes a point, change it here and in the issue.

## 2. The map

All issues are open unless marked. State and bodies **Read** with the API on 2026-12-18.

| Issue | Role | Owns | Does not own | Waits on |
|---|---|---|---|---|
| #592 | epic | personal UX, acceptance scenario | accepts no ADR | order in its checklist |
| #593 | child, P0 | primary address, primary conversation, release selection for new work | the instance registry (#642) | its own ADR; ADR 0049; **#521 and #410 are not listed but its negative test needs them** (Inferred) |
| #594 | child, P0 | user-facing activities, run-scoped progress, controls | the Explorer, transcript and workspace (#165, #167, #171: all open) | nothing declared |
| #595 | child, P0/P1 | durable proactive messages, unread state, notification outbox | exactly-once delivery, phone calls | #593 (the address); ADR 0035 or 0036 for destination authority (Inferred) |
| #596 | child, P1 | memory scope, consent, provenance, correction, erasure | a parallel authority store | ADR 0004 (Proposed) for erasure |
| #597 | child, P1 | the user contract for responsibilities and schedules | a scheduler, an observation engine | the S34 ADR (#294), budget prerequisites |
| #598 | child, P2 | reference app, multi-day scenario | a privileged backend path | the other slices; #294; #450 |
| #294 | gate | one ADR on six points (horizon, reopen, concern authority, budgets, scheduling, scope), then slice issues | any code | owner decision to schedule S34; counting of model calls |
| #640, #642 | related epic and ADR | principal-scoped instances of a shared definition | the primary address (#593), memory (#596), the app (#598) | #642 first |
| #450, #449, #389 | related | rollout and effective revision; IMS; isolation | | ADR 0049 and ADR 0046 are Proposed |

## 3. Findings that change the order

1. **No strategy is named.** The epic and the children #593 to #598 never mention `goal_task`, `react` or strategy (**Read**: a search of all seven bodies found none). The acceptance scenario and the machinery it relies on (goals, `reporter.go`, `MaxOpenGoals`, concerns, exact approval) are `goal_task`. ADR 0033 (Accepted) says the built-in assistant starts as a `react` agent, and the `react` runtime is **not built** (ADR 0033 "Implemented: no"; ADR 0021 and 0024). **Proposal:** the first journey is `goal_task`; a `react` personal assistant is a later track. The owner decides this once, in the epic.
2. **Reopen against successor is undecided and the sources disagree.** #294 proposes an `ACHIEVED` to `ACTIVE` transition and names a new linked goal as the alternative, and the ADR picks one. Wiki FR-104's acceptance text says "the goal is reopened". The study `STUDY-HARNESS-PATTERNS-CODEX-OPENCLAW.md`, section 4.7, argues for a linked successor Goal. That is input to the ADR, not a decision. Do not code either.
3. **"Concern", "responsibility" and "maintain goal".** #592 and #294 say concern; #597 and FR-131 say responsibility; wiki term DT-033 `concern` is `agreed: false` and has a second meaning (the product rule of a standing caution that is never promoted to a hard constraint). "Maintain goal" appears only in the study. One word must be chosen in the S34 ADR and recorded in the glossary.
4. **#593, #642 and #640 may produce two competing release-selection ADRs.** Each defers to the other and each names ADR 0018, 0023, 0049 and #450. **Proposal:** one ADR, one owner, written once for #593 and #642.
5. **ADR status.** Proposed, and binding this epic: ADR 0049 (effective revision), ADR 0050 (who may give an agent a task), ADR 0004 (erasure), ADR 0035 (authorization), ADR 0025 (delegated credentials), ADR 0046 (isolation; belongs to #389). Accepted: 0002, 0018, 0023, 0026, 0029, 0030, 0033, 0048, and 0036 as direction. Wiki issues ISS-001 and ISS-002 cite "ADR 0046" for effective revisions; on `main` that is ADR 0049.
6. **The cap of five open goals.** `MaxOpenGoals = 5` per conversation (`runtime/dataplane/engine/submit.go:73`, **Read**). A persistent assistant has one primary conversation, so proactive goals would consume the person's five slots. No issue states a rule. Decide it in #594 and the S34 ADR.
7. **Counting is not done.** The ledger does not count model calls or tokens; only a metrics histogram exists (**Read**: RDM-005 "adopted and not built"). #294 needs the count for budgets. #293 is closed.
8. **#165, #167 and #171 are open.** "Reuse the existing Explorer" in #594 and #598 means either wait for them or build a thin projection; say which.
9. **Memory against preferences.** #596 forbids a parallel store; #646 (under #640) adds typed personalization preferences. The boundary is unstated. **Proposal:** memory is learned, inferred or stated fact with provenance; preferences are typed settings; neither grants authority.
10. **Memory is not a prerequisite of proactivity,** but an origin class on facts is a prerequisite of observation facts and of "an unattended run never writes memory" (study, track A). Neither #596 nor #294 records it.
11. **Wiki gaps** (**Read**): no building block, decision, runtime scenario or roadmap entry exists for #592 to #598; SOL-016 has no decisions; no domain terms for assistant, activity, responsibility, primary conversation or notification; FR-104 to FR-106 and QR-043 (bounded replay of a long journal) have no issue of their own; the S34 slices are not filed. The #294 comment links to a folder on a branch, not to merged files.

## 4. Order of work

Track: **S** shared (below both strategies), **G** `goal_task`, **R** `react`. "Owner" is the project owner.

| Step | Slice | Issue | Needs first | First vertical slice and its test | Track |
|---|---|---|---|---|---|
| 1 | Run-scoped progress and completion | #594 | nothing; a defect fix | Two runs: A waits for approval, B completes. B's completion does not close A's progress. "Cancel it" with two open items asks which. | G |
| 2 | Count model calls and tokens in the ledger | #295, #294 prerequisite | nothing | A scripted-model test reads the count per run from the ledger | S |
| 3 | Per-run budget with its own stop reason; a background class in the claim | none filed | step 2 | An exhausted budget ends the run with a distinct reason, never ACHIEVED; a background run yields to an interactive claim | S |
| 4 | Origin class on facts (design, then unit test) | #596 | ADR 0004 question below | An unattended run cannot write a fact of user origin | S |
| 5 | **ADR-1: identity, primary conversation, release selection** | #593 with #642 | accept ADR 0049 and the pin policy; **owner** | merged ADR, one owner for #593 and #642 | S |
| 6 | Verified end-user subject and principal isolation | #521, #410 | their own work | needed for the #593 negative test | S |
| 7 | Atomic, idempotent resolve of the primary conversation | #593 | steps 5, 6 | Two fresh devices resolve the same conversation; a foreign same-account principal is refused; clearing local storage keeps the address; an existing run keeps its pin through an upgrade | S |
| 8 | Activity projection | #594 | decision on #165, #167 | Reconnect returns the same state; no reasoning or secret in the payload; the A and B scenario | S (source: G) |
| 9 | Durable message, stable event identity, unread state | #595 | step 7 | Offline completion appears once after reconnect; a retried reporter makes no duplicate | G first |
| 10 | Notification outbox and one provider | #595 | step 9; ADR 0035 or 0036 for destination authority | A disabled destination or revoked binding delivers nothing; a provider timeout is recorded `UNKNOWN` | S |
| 11 | **ADR-2: S34** (intake, reopen against successor, concern or responsibility, autonomy, budgets, machine principal, cap of open goals) | #294 | owner decision to schedule S34 now (the #294 comment recommends parking it until counting exists); ADR 0050 on the machine principal | merged ADR; S34a to S34c, Q1 and Q2 filed as skipped deterministic scenarios | G |
| 12 | S34 slices: timer Operation, intake, matcher, successor or reopen, concern table | to be filed | steps 3, 11 | A duplicate event gives one effect; an event after the horizon gives zero runs and zero model calls | G, S |
| 13 | Responsibilities and schedules, user contract | #597 | steps 11, 12 | A weekly briefing under restart and a duplicate trigger gives one run per occurrence; revoked authority starts no effect | G |
| 14 | Memory implementation | #596 | step 4 | A diet preference is remembered on a new device and corrected later; a deleted item is absent from retrieval | S |
| 15 | Reference app and the multi-day scenario | #598 | steps 7 to 10, 13; #450 | the epic's acceptance journey, split into one scenario per slice | G |
| 16 | `react` track: loop guard, compaction, reader step, tool policy | to be filed | the `react` step executor and the ADR 0021 stream | not specified here | R |

**Can start now, in parallel:** steps 1, 2, 3, 4 (design only), and 6 (outside this epic's owner). **Blocked on an undecided ADR:** 5 (ADR 0049), 7, 9, 10, 11, 12, 13, 14 (ADR 0004), 15.

## 5. Rules every coding agent on this epic needs

1. Implement only from Accepted ADRs and IMPLEMENTED or TARGET documents. ADR 0035, 0046, 0049, 0050, 0004, 0025, this proposal and the harness study are not authority.
2. Order of authority: `AGENTS.md`, `docs/PRD.md`, ADR 0002 and the code, then the wiki. Where the wiki differs from an Accepted ADR or the code, the ADR or the code wins; raise the difference as an issue in `robotelos-arc`.
3. Write no observation, concern, schedule or reopen code before the S34 ADR is merged (#294 says so).
4. Change no conversation pinning or release selection before ADR-1 is accepted; the requirement is "no silent repinning" (FR-134).
5. The engine owns progression. A scheduler, notifier or watcher must not become a second authority (ADR 0002, ADR 0030).
6. Persist dispatch intent before an external effect, keep identities stable, treat an ambiguous outcome as `UNKNOWN`, and never claim exactly-once delivery.
7. Proactive work is read-only by default; a write needs an explicit, owner-approved scope; a model output or a memory item never grants authority; no model loop that watches.
8. One vertical slice per issue. Reuse #165, #167, #171, #450 and #521 and #410; create no duplicate store or scheduler.
9. Say which strategy the code serves. The two strategies share nothing above the engine and the ledger, and `react` does not run today.
10. Ship deterministic tests for duplicate events, restart, revocation, cross-principal access and concurrent clients, and quote the exact commands and results.

**Documents to update when a slice lands:** the status and delivery of its requirement in the wiki, the ADR it touches, `docs/README.md`, `docs/architecture/README.md`, `ROBOTELOS-AGENT-E2E-SCENARIOS.md` and `goal-planner-behavior-plan.md` for S34, `PLANNING-IMPROVEMENTS-ROADMAP.md`, `DESIGN-FACT-CHANGE-ENDPOINT.md`, `site/data/maturity.yaml`, and the checklist of #592.

## 6. Edits that would remove the misalignments (none has been made)

1. **#592:** add a strategy paragraph (first journey `goal_task`, `react` later); add #521, #410, #449 and the S34 slices to the checklist.
2. **#593:** add #521 and #410 as prerequisites, name ADR 0049 as the blocking ADR, and merge its release-selection ADR with #642's.
3. **#594:** say what happens with #165, #167 and #171, and add the rule for `MaxOpenGoals` in one primary conversation.
4. **#596 and #646:** state the memory against preferences boundary and the origin-class prerequisite.
5. **#294:** update the body (#293 is closed), add the questions of section 3 (reopen against successor, naming, autonomy, cap, machine principal), and replace the branch links with merged file links.
6. **Wiki:** add domain terms (assistant, activity, responsibility or concern, primary conversation, notification intent), building blocks (instance resolver, notification outbox, activity projection), runtime scenarios (primary-conversation resolve, the multi-day journey), roadmap entries for #593 to #598, `decisions:` on SOL-016 once ADR-1 and ADR-2 exist, and wiki issues for the S34 gate, the strategy decision, ADR 0049 and the stale "ADR 0046" in ISS-001 and ISS-002.
7. **Code repository:** add ADR-1 and ADR-2 as Proposed stubs; resolve the duplicate numbers 0019, 0033 and 0034.

## 7. Limits

The sub-issues of #449, #450 and #640 (#643 to #648) were listed but not read, so their scope is not in the map. The `react` packages exist in part (`runtime/dataplane/react`, `runtime/dataplane/steps`) and their bodies were not read; this proposal relies on ADR 0033 and the harness study for their state. Whether `usagegate` fails open was not verified. The epic itself states that its source findings are inspection, not tested claims.
