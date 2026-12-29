---
id: SOL-016
type: solution-strategy
title: "Persistent agent-centric interaction and proactive communication"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]","[[raw/sources/SRC-017-personal-assistant-product-epic-and-daily-life-journeys]]"]
related: ["[[SOL-010-conversations-as-a-durable-journal-with-live-delivery]]","[[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]]","[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]","[[SOL-015-dependency-aware-agent-progressive-delivery]]","[[SOL-017-principal-aware-agent-instance-resolution]]","[[FR-148-research-current-information-with-verifiable-sources]]","[[FR-149-compare-eligible-offers-and-their-total-costs]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
tags: [solution-strategy]
drivers: ["[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]","[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[QR-041-responsive-conversations-during-background-work]]","[[QR-042-reliable-offline-updates-and-activity-attribution]]","[[QR-043-long-lived-assistants-remain-efficient-and-portable]]","[[QR-044-personal-context-and-notifications-respect-user-control]]","[[QR-045-assistant-upgrades-preserve-accepted-work]]","[[GOAL-025-make-informed-everyday-decisions-with-trustworthy-research]]","[[CON-013-personal-assistant-communicates-only-with-its-owner]]","[[CON-014-first-personal-assistant-journeys-use-goal-task]]","[[QR-053-research-results-support-accurate-and-reproducible-comparisons]]"]
decisions: []
state: target
superseded-by:
---

# Persistent agent-centric interaction and proactive communication

> follows [[arc42]] (section 4). Proposed target. Releases, owners and goal views follow [ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0064](https://github.com/robotelos/robotelos/blob/main/docs/adr/0064-every-client-sees-the-persons-goals.md) and [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md). Tracker: [#592](https://github.com/robotelos/robotelos/issues/592).

## In short

A personal assistant is a stable authorized logical address, not a forever-running process or model session. It presents one default ongoing conversation and views of the person's goals while independently executing finite goals. Session, group and task/A2A modes remain valid. Reuse RoboCoP, engine-owned progression, operation ledger, goal manager and existing authorization.

## Current evidence and gaps

At robotelos commit [7ef8fe2](https://github.com/robotelos/robotelos/tree/7ef8fe2ae10d8e04b7e49bd530ec011f0971a61a), `engine/submit.go` permits five open goals per conversation and `workitems.go` resolves individual work. `goalagent/reporter.go` durably posts results by event identity; `progress.go` is deliberately ephemeral and closes by conversation. Playground `threads.ts` stores discovery in browser local storage. Goals and runs currently require conversation IDs. Scheduling is proposed in `docs/architecture/queues-and-schedulers.md`; `accounts-and-memory.md` documents memory concepts, not verified lifecycle. These are inspection findings, not runtime test results.

## Responsibilities and realization

| Concern | Target design and reuse | Requirements / issue |
|---|---|---|
| Identity and interaction address | Reuse existing personal-agent owner and directory contracts if sufficient. Resolve a stable principal/account/agent/environment binding and primary logical conversation atomically at the authorized data plane. Internal segmentation/rollover is allowed; client IDs are not authoritative. No new per-user process. | [[FR-127-discover-and-resume-the-primary-assistant-conversation]], #593 |
| Release continuity | Keep the stable logical address distinct from physical journal and effective revision. Goals and standing goals move to the eligible release at the next safe point, the start of a step. One step never mixes two releases. An UNKNOWN Operation is looked up with the release that sent it. A changed approved action needs a new yes. A revoke wins. A short conversation of an ordinary agent may finish on its release ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8). Not built yet for goals. Conversations that exist when an agent opts in keep their first pin. | [[FR-134-upgrade-an-assistant-without-losing-identity-or-work]], #593 |
| Listener and goals | Listener takes bounded recent context, relevant memory, open obligations and goal references. Engine owns progress and controls; user-facing goal state is a projection of `GoalViews`, with no second reader of the engine's tables. Scope progress close and attribution by run. Limit admission by rate per turn and owner, not by a count of open goals ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6). | [[FR-128-manage-independent-activities-while-conversing]], #594 |
| Durable messages and delivery | Narrator/reporter derive messages from facts with stable cause and event identity; commit important results and decisions to journal. Keep transient live frames ephemeral. Read state and notification intents are authorized projections/outbox, with idempotent retries, expiry and provider uncertainty. Recheck destination permissions; avoid sensitive push payloads. | [[FR-129-receive-durable-agent-initiated-messages]], [[FR-130-receive-and-manage-authorized-offline-notifications]], #595 |
| Concerns and scheduling | Reuse #294 decision gate and [[FR-103-decide-how-goals-react-to-the-world-without-a-message]]–106; authenticated observation and durable occurrence matching, finite goal activation, read-only by default and scoped grants for writes. Decide horizon/reopening, DST/missed occurrences and budgets; no continuous model loop. No runtime implementation before accepted S34 ADR and prerequisites. | [[FR-131-manage-ongoing-responsibilities-and-scheduled-work]], #597 |
| Memory | Separate durable work from relevant learned context. Reuse fact scopes where appropriate; define provenance, consent, correction, erasure, retention and bounded retrieval. Preferences/inferences are data, never authority. | [[FR-132-inspect-and-control-persistent-assistant-memory]], #596 |
| Control and experience | Explicit controls distinguish disabling future triggers, stopping current work, revoking authority and erasing data. Public SDK/API reference app composes text, voice, files and generative UI with secure channel binding; reuse #449 and existing artifact/workspace issues. | [[FR-133-control-assistant-autonomy-and-lifecycle]], [[FR-135-continue-personal-work-across-modalities-and-channels]], [[FR-136-use-a-reference-personal-assistant-through-public-interfaces]], #598 |

## Delivery sequence and verification

Preserve the owner decision from December 18 ([[CON-014-first-personal-assistant-journeys-use-goal-task]]) and the following dependency gates transferred from #592. Proposed ADRs are not authority. The [study #765](https://github.com/robotelos/robotelos/pull/765) is input only; historical inspection at `b414737` was not executed.

| Stage | Work and gate |
|---|---|
| Foundation | #770 run-scoped progress, #464 ledger token accounting, #771 budgets, #773 fact provenance decision, #521 verified end-user subject and #410 principal isolation can begin in parallel when unblocked. |
| Identity | #774 (shared with #642) requires ADR 0049 effective revision accepted or amended; then #593 atomic discovery. Release selection follows ADR 0063. #640 owns generic principal-aware context, including #646 typed preferences. |
| Goals | #594 after #770. The projection follows ADR 0064 decision 5. |
| Messages | #595 after stable identity #593; notification outbox/push depends on ADR 0035 or 0036 settling destination authority. |
| Proactivity | #294 requires owner scheduling decision and accepted S34 ADR; token accounting #464 and budgets #771 are recommended prerequisites. File timer Operation, observation intake, matcher, reopen/successor and concern table slices only after acceptance. #597 integrates them. #772 protects interactive claims before any unattended run. |
| Memory | #596 follows #773; erasure depends on ADR 0004. Align memory and #646 preference ownership. |
| Research | #779 provider evaluation and unblocked read-only research can start independently; #791 uses the first shared fixture. Scheduled research remains gated by #294. |
| Reference app | #598 integrates capabilities and #790 integrated weekly journey after prerequisites. Incremental deterministic tests may run earlier. Later #775 only when a react assistant is scheduled and the runtime is available. |

Map [[QR-041-responsive-conversations-during-background-work]] to listener responsiveness; [[QR-042-reliable-offline-updates-and-activity-attribution]] to durable journal and goal identity; [[QR-043-long-lived-assistants-remain-efficient-and-portable]] to bounded context/replay and shared pools; [[QR-044-personal-context-and-notifications-respect-user-control]] to principal-scoped memory, grants and notifications; [[QR-045-assistant-upgrades-preserve-accepted-work]] to immutable revision selection; [[QR-053-research-results-support-accurate-and-reproducible-comparisons]] to research evidence and deterministic cost comparisons. Reuse [[SOL-010-conversations-as-a-durable-journal-with-live-delivery]], [[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]], [[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]], [[SOL-015-dependency-aware-agent-progressive-delivery]] and [[SOL-017-principal-aware-agent-instance-resolution]].

## Research and owner-controlled handoff

- Use provider-neutral typed research capabilities through the existing capability catalog and trusted dispatch boundary. Evaluate Perplexity Search API and its MCP integration (#779) for ranked results and provenance; compare a direct Go adapter if needed. Agent API is optional delegated research, not a replacement engine. Verify actual API access, pricing, data handling and terms before live use.
- Distinguish general web discovery from structured offer availability. Normalize eligible verified tariffs with deterministic arithmetic, retain links and retrieval timestamps, separate one-time incentives and recurring cost, preserve unknowns. No tariff API access is assumed. Send only authorized necessary inputs; never transmit private contract/meter identifiers to public search. External content is untrusted, not authority. Bound model calls, time and research costs.
- Under [[CON-013-personal-assistant-communicates-only-with-its-owner]], prepare drafts and artifacts; the owner carries out external communications and supplies replies. Durable waiting tracks owner input. Do not label a draft as sent or an option as booked. Structured authorized service APIs remain distinct from third-party messaging. Owner notifications follow current authority and quiet-hour policy.

## Evaluation and delivery discipline

The reference catalog is [[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]. Reuse the main repo's `ROBOTELOS-AGENT-E2E-SCENARIOS.md`, `runtime/internal/scenarios`, `runtime/internal/evalkit/e2e/testdata/specs` and existing evals.Spec; use Go integration tests for process faults. Test the smallest unblocked vertical slice with deterministic clock, scripted models, simulated services and independent effect read-back. Preserve one scenario suite. Separate live-model usefulness evaluation from deterministic invariants; do not assert an exact model call order as product success. Test unauthorized contact/access, unknown effects, retries, restart, duplicate events, revocation, concurrency and no-action cases. No real transaction in mandatory CI. Report actual commands/results, blocked assertions and optional live integration limits; follow AGENTS.md and signed commits.

## Trade-offs and open decisions

One literal endless journal simplifies UX but increases retention/replay costs and conflicts with the first-pin rule of ordinary conversations. ADR 0063 chose a stable address whose work moves to the eligible release at the next safe point. A single assistant identity may reuse existing binding instead of adding a resource type. Keep message durability separate from physical notification delivery. Bounded deterministic trigger matching is preferred to continuous LLM monitoring; broad contextual opportunity discovery remains optional later work. Memory and notification retention, channel security, concern admission, budgets and reference quality thresholds need owner review. No claimed change to accepted ADRs.

## Principal-scoped shared definition

[[SOL-017-principal-aware-agent-instance-resolution]] defines the generic admission, personalization and authority contract consumed by this personal interaction profile. [#593](https://github.com/robotelos/robotelos/issues/593) remains responsible for stable address and release selection; [#640](https://github.com/robotelos/robotelos/issues/640) owns shared-definition context resolution. No per-customer authored definition or idle deployment.

**Outstanding owner decisions (transferred from #592).** Schedule S34 now or after budgets/counting? Reopen achieved goals or create a linked successor? Use concern or responsibility as the domain term (DT-033 not agreed)? The cap of five open goals is closed: [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6 removes it, and fairness between interactive and background work is #772. Which memory/preference state belongs to #596 versus #646? Preserve the other questions as unresolved; neither this strategy nor the product epic authorizes implementation against Proposed ADRs 0035, 0046, 0049, 0050, 0004 or 0025. No second progression authority, no continuous model watcher, persist dispatch intent before effects and reconcile UNKNOWN rather than claiming exactly-once.
