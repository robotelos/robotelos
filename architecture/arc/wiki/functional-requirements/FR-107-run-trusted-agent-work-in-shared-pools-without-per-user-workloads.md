---
id: FR-107
type: functional-requirement
title: "Run trusted agent work in shared pools without per-user workloads"
status: draft
created: 2026-12-11
updated: 2026-12-15
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-006-run-robotelos-self-hosted]]"]
building-blocks: ["[[BB-016-engine-role]]","[[BB-017-execution-providers]]","[[BB-004-fleet-agent]]"]
priority: Must
lane: backbone
order:
goal: ["[[GOAL-015-economical-operation-at-scale]]"]
delivery:
delivery-checked:
---

# Run trusted agent work in shared pools without per-user workloads

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **serve independent principals on shared trusted runtime capacity**, so that **idle agents do not consume dedicated compute and I can require stronger isolation for regulated workloads**.

**PROBLEM / GOAL**

Ordinary API-only, RAG and deterministic planning work does not require an isolated environment; administrators can require dedicated tenant placement without changing the agent model.

**Success metric(s).**

Zero per-principal pods/Actors for native API-only work; two authorized independent principals can run concurrently in one trusted pool.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** two independent principals in the same eligible pool **when** each executes a trusted API-only goal **then** both use shared capacity and neither receives a dedicated sandbox.
- **Given** a release requires stronger isolation **when** no eligible pool or provider exists **then** admission is refused with a reason; the platform never silently downgrades the requirement.

**Scope.** in: the behaviour above · out: implementation choices not yet decided.

## Hierarchy

- **Parent:** [[FR-006-run-robotelos-self-hosted]].
- **Children:** rely on `parent:` backlinks.

> [!note] Open points
> Dedicated tenant placement is an optional profile; the pool backend and SLOs remain subject to architecture review.

## History

- 2026-12-11: proposed from [robotelos issue #389](https://github.com/robotelos/robotelos/issues/389); not an implementation claim.
