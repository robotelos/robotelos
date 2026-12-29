---
id: FR-062
type: functional-requirement
title: Record logical LLM invocations and physical attempts for authorized diagnostics
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-168]
stereotype: agile
level: story
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Record logical LLM invocations and physical attempts for authorized diagnostics

## Story

As a [[STK-005-operator|operator]] I want **each logical model call and its physical attempts recorded for authorized diagnosis**, so that **I can explain slow or failed model calls without exposing private content**.

Issue: [robotelos#168](https://github.com/robotelos/robotelos/issues/168).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Streaming/non-streaming, failure, cancellation and retry paths yield correlated records without double-counting usage.
- Diagnostic payload capture is off by default, redacted, bounded, access-controlled and retained separately with deletion policy; never expose hidden reasoning.
- Tenant-isolation tests and sanitized deterministic replay fixture demonstrate debugging without real provider credentials.
- Instrumentation adds measured bounded overhead and failures do not break model invocation.
- Architecture docs describe schema, retention and access boundaries.

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
