---
id: FR-063
type: functional-requirement
title: Harden provider resilience, health reporting and policy-based fallback
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-169]
stereotype: agile
level: story
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Harden provider resilience, health reporting and policy-based fallback

## Story

As a [[STK-005-operator|operator]] I want **model provider failures handled with health reporting and policy-based fallback**, so that **agents keep working when one provider is down**.

Issue: [robotelos#169](https://github.com/robotelos/robotelos/issues/169).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Deterministic fake-provider tests cover transient errors, hard credential errors, quota limits, cancellation, half-open recovery and timeout budgets.
- Tenant or credential failure cannot incorrectly open another tenant's breaker.
- No transparent restart after committed partial stream output or side effects; policy and tests define safe behavior.
- Health reporting and diagnostics integrate with model invocation records; no secrets are exposed.
- ADR/design note explains library decision, state scope and retry ownership; avoid layered retry amplification.

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
