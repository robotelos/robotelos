---
id: GOAL-014
type: goal
title: "Human and organizational control over autonomous actions"
status: draft
created: 2026-12-15
updated: 2026-12-15
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[FR-019-approve-the-exact-effect-before-it-happens]]","[[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]]","[[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]]","[[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]","[[STK-004-tenant-administrator]]","[[STK-005-operator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Number of unauthorized accesses, disclosures or new external effects in the adversarial authorization and recovery suite"
baseline:
target:
horizon:
---

# Human and organizational control over autonomous actions

## Objective

- **Purpose.** Agents can read, disclose data and act only within current delegated authority. People can approve consequential actions, revoke permissions, suspend or cancel work and inspect what happened.
- **Advantage.** Customers and administrators can trust agents with sensitive data and real-world consequences without giving up control.
- **Metric.** Number of unauthorized accesses, disclosures or new external effects in the adversarial authorization and recovery suite.

**Example.** An assistant may research travel options but cannot buy a ticket without the required grant. If permission is revoked during a wait, it cannot send a new purchase request.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]], [[STK-004-tenant-administrator]], [[STK-005-operator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Proposed target is zero violations in the defined suite, including same-account private data, delegated rights, expiry and recovery. Define in-flight and unknown effects separately. GOAL-004 protects cross-tenant isolation. Baseline, target and horizon remain open.
