---
id: FR-110
type: functional-requirement
title: "Use third-party credentials only through trusted call adapters"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-008-manage-secrets-and-credentials-safely]]"]
building-blocks: ["[[BB-016-engine-role]]","[[BB-017-execution-providers]]"]
priority: Must
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Use third-party credentials only through trusted call adapters

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **allow agents to use third-party capabilities without revealing reusable credentials**, so that **secrets remain in the fleet trust zone and can be revoked independently of agent state**.

**PROBLEM / GOAL**

Trusted adapters resolve the applicable credential at use time and authenticate the approved request. Untrusted environments receive scoped capability access, not plaintext OAuth tokens, API keys or decrypt permissions.

**Success metric(s).**

Zero secret disclosures in model inputs, gateway/harness, tool outputs, artifacts and telemetry in the credential test suite.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a current credential and authorized call **when** the adapter invokes its provider **then** the upstream authenticates and the reusable secret stays outside untrusted state.
- **Given** a revoked or unresolved credential **when** a new call is attempted **then** it fails closed.
- **Given** an isolated program **when** it tries direct egress, a forbidden redirect or private endpoint **then** it is denied.

**Scope.** in: the behaviour above · out: implementation choices not yet decided.

## Hierarchy

- **Parent:** [[FR-008-manage-secrets-and-credentials-safely]].
- **Children:** rely on `parent:` backlinks.

> [!note] Open points
> Build on the fleet secret store and existing intake/revocation design; #333's exact call adapter placement is a proposed owner decision.

## History

- 2026-12-11: proposed from [robotelos issue #389](https://github.com/robotelos/robotelos/issues/389); not an implementation claim.
