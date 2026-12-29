---
id: FR-108
type: functional-requirement
title: "Execute untrusted code in an on-demand isolated environment"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: ["[[BB-017-execution-providers]]","[[BB-003-harness]]","[[BB-016-engine-role]]"]
priority: Should
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Execute untrusted code in an on-demand isolated environment

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **run customer-provided or generated executable code outside the trusted runtime**, so that **the code cannot access another principal's data or the platform's privileges**.

**PROBLEM / GOAL**

Untrusted native plugins, shell commands and generated programs require an enforced isolation boundary. The environment is acquired only when required, with scoped access, resource limits and a controlled lifecycle.

**Success metric(s).**

Every untrusted-code test runs in an eligible isolation backend; zero unauthorized host, peer-workspace or internal-service accesses.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** an approved isolated-code operation **when** it is dispatched **then** an eligible provider is selected, resources and egress are constrained, and the result is recorded against the original Operation.
- **Given** cancellation, idle expiry or host loss **when** the environment is released or restored **then** committed work remains available and stale leases cannot dispatch further effects.
- **Given** a requirement for hardware isolation **when** only a weaker backend is available **then** execution is refused.

**Scope.** in: the behaviour above · out: implementation choices not yet decided.

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** rely on `parent:` backlinks.

> [!note] Open points
> Provider-neutral lifecycle, optional scoped persistent workspace and snapshot support; do not require a sandbox for every Operation. ADR 0022 remains authoritative.

## History

- 2026-12-11: proposed from [robotelos issue #389](https://github.com/robotelos/robotelos/issues/389); not an implementation claim.
