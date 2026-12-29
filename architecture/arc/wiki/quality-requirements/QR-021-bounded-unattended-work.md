---
id: QR-021
type: quality-requirement
title: Bounded unattended work
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [quality-requirement]
dimensions: [safe, secure, efficient]
priority: could
testable: false
---

# Bounded unattended work

**Q42 dimensions.** Safe, Secure, Efficient.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A [[DT-033-concern]] whose trigger fires, or an observation from a provider.
- **Stimulus.** Work starts with no person writing a message.
- **Environment.** Unattended operation over days, including engine restarts.
- **Response.** Each concern has a firing limit per period. Each goal it starts has a wall-clock horizon and a cap on model calls, read from the ledger. A spent budget ends the goal with a reason of its own, set by the system only, and the goal is never reported achieved ([[QR-020-completion-only-on-evidence-of-the-full-objective]]). A write happens only inside a scope the owner approved beforehand.
- **Measure.** Proposed: 0 runs started beyond a concern's firing limit, 0 model calls beyond a goal's cap, 0 goals active after their horizon, and exactly one run per scheduled firing across an engine restart, all in the scenario suite. The limits themselves are not set yet.

> [!note] Proposed in [robotelos#294](https://github.com/robotelos/robotelos/issues/294) and not decided ([[FR-103-decide-how-goals-react-to-the-world-without-a-message]], point 4). No number is given for the firing limit, the horizon or the call cap (closing round Q7 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]). The goal path with a person is already bounded by fixed limits: 3 planning calls per plan, 2 revisions per run, 6 steps per revision.

**Applies to.** [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], [[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]], [[FR-106-book-on-a-schedule-through-a-standing-concern]], [[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]]
**Tensions.** [[QR-004-the-model-cannot-grant-authority]]: unattended work acts with its owner's delegated identity and must not widen it.
