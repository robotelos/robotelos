---
id: GOAL-004
type: goal
title: "Secure isolation between tenants"
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]","[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[QR-003-tenant-isolation]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-004-tenant-administrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "cross-tenant access in the row-security and replay tests"
baseline: "0 in existing pgTAP tests"
target: "0, including pooled-connection reuse and background jobs"
horizon: "first release v0.1.0"
---

# Secure isolation between tenants

## Objective

- **Purpose.** A tenant cannot read, change or receive another tenant's private data, including after reconnects or background processing.
- **Advantage.** Organizations can serve independent customers on shared infrastructure without exposing their data to one another.
- **Metric.** cross-tenant access in the row-security and replay tests.

**Example.** Two businesses use one runtime. An operator from the first attempts to open the second business's execution by its ID; access is refused.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-004-tenant-administrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> The existing account-isolation test target stays unchanged. GOAL-014 covers finer-grained authorization and private resources within an account. Existing target and horizon retained from the owner-confirmed 2026-12-08 baseline.
