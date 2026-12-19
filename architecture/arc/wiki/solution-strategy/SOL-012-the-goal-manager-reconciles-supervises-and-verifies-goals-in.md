---
id: SOL-012
type: solution-strategy
title: The Goal Manager reconciles, supervises and verifies goals in code
status: draft
created: 2026-12-09
updated: 2026-12-15
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]"]
related: ["[[GOAL-009-agents-reliably-achieve-desired-outcomes]]","[[GOAL-010-agents-proactively-fulfill-ongoing-responsibilities]]"]
tags: [solution-strategy]
drivers: ["[[QR-020-completion-only-on-evidence-of-the-full-objective]]", "[[QR-021-bounded-unattended-work]]", "[[QR-022-no-progress-detection-for-plan-revisions]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[QR-004-the-model-cannot-grant-authority]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]", "[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-030-measurement-and-the-small-model-benchmark-protocol]]"]
state: target
superseded-by:
---

# The Goal Manager reconciles, supervises and verifies goals in code

> follows [[arc42]] (section 4)

**In short.** Robotelos keeps a goal honest with ordinary code, not with a model that watches itself. The [[BB-018-goal-manager]] decides whether a goal is reached, still reachable or over. The engine applies that decision one step at a time. A language model is called only to plan or to revise a plan.

## Strategy

- **One owner.** Reconciliation, supervision and verification of a goal stay with the [[BB-018-goal-manager]]: the pure goal rules plus the engine's step ([[BB-016-engine-role]]). No separate Goal Supervisor is added. A Goal Manager service with priorities across goals was rejected earlier, and the engine stays the only goal authority ([[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]).
- **Deterministic over model.** Completion needs evidence: every criterion proven true ([[QR-020-completion-only-on-evidence-of-the-full-objective]]). A dropped outcome and a repeated refusal are found by comparing declared data ([[QR-022-no-progress-detection-for-plan-revisions]]). No judge model, no continuation prompts. This keeps cost and reliability independent of the model's size ([[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]], [[DR-030-measurement-and-the-small-model-benchmark-protocol]]).
- **Event-driven reconciliation.** The engine's step already works like a Kubernetes controller: it reads the committed state, computes one decision and commits it only if nothing changed ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]). New kinds of events (a person's cancel or change of [[DT-031-stopped-work]], later a provider's observation) wake the same step. No second control loop is added.
- **Tree or revision.** A contingency the plan modelled is handled by the [[BB-020-behavior-tree]] (a fallback). Anything else needs a [[DT-032-plan-revision]] by the [[BB-019-task-planner]], started by the person's words or a changed fact.
- **Concern, proposed.** A [[DT-033-concern]] is a small standing rule that submits finite goals when it fires. It never runs a model loop. Its work is bounded ([[QR-021-bounded-unattended-work]]).

> [!note] Current and target
> Built today: the reconciling step, completion on evidence, reconciliation of unknown outcomes, revisions that keep what took effect. Planned: [[FR-100-cancel-work-that-stopped]], [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]], [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]. Proposed and undecided: reopening, observation intake and concerns ([[FR-103-decide-how-goals-react-to-the-world-without-a-message]]). Robotelos has no ADR for this strategy yet, so no decision record mirrors it (closing round Q4 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]).

**Vision alignment.** The target is a persistent, goal-driven agent whose authorized ongoing concerns can initiate bounded work even without an active conversation. This does not imply a permanently running process or continuous model loop. The open design decisions in the note above remain open.
