---
id: FR-109
type: functional-requirement
title: "Authorize privileged actions at the trusted dispatch boundary"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-005-isolate-tenants-and-authorize-every-access]]"]
building-blocks: ["[[BB-016-engine-role]]","[[BB-021-semantic-capability-layer]]"]
priority: Must
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Authorize privileged actions at the trusted dispatch boundary

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **have every privileged action checked against current rights and grants immediately before dispatch**, so that **a model, tool or delegated agent cannot expand its own authority**.

**PROBLEM / GOAL**

Plan admission is not sufficient. The trusted effect boundary must validate the pinned release, authenticated principal, capability, target, normalized parameters, current policy and scoped authorization; retries and delegated calls cannot bypass it.

**Success metric(s).**

Zero unauthorized dispatches in the negative authorization matrix.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a denied, expired, revoked or mismatched grant **when** a privileged operation is dispatched or retried **then** no unauthorized request is sent.
- **Given** an authorized parent **when** it delegates **then** child authority is no broader than the parent.
- **Given** a prior external effect has an unknown outcome **when** authorization changes **then** the Operation retains UNKNOWN until evidence resolves it; denial is not proof of non-application.

**Scope.** in: the behaviour above · out: implementation choices not yet decided.

## Hierarchy

- **Parent:** [[FR-005-isolate-tenants-and-authorize-every-access]].
- **Children:** rely on `parent:` backlinks.

> [!note] Open points
> Reuse the Operation ledger and existing policy seams. ADR 0035 is proposed, not accepted in full; grant schema and consistency choices remain open.

## History

- 2026-12-11: proposed from [robotelos issue #389](https://github.com/robotelos/robotelos/issues/389); not an implementation claim.
