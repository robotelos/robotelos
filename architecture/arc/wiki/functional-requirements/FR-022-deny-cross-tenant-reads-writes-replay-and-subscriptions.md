---
id: FR-022
type: functional-requirement
title: Deny cross-tenant reads, writes, replay and subscriptions
status: draft
created: 2026-12-08
updated: 2026-12-12
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]]","[[QR-025-hostile-workloads-cannot-cross-isolation-boundaries]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-005-isolate-tenants-and-authorize-every-access]]"]
building-blocks: []
priority: Must
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Deny cross-tenant reads, writes, replay and subscriptions

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to deny cross-tenant reads, writes, replay and subscriptions**, so that **my customers' data stays mine, whatever path a request or a background job takes**.

**PROBLEM / GOAL**

Tenants share tables and connection pools. Isolation has to hold for every kind of access, including replay, subscriptions, reused pooled connections and background jobs.

**Success metric(s).**

Cross-tenant accesses in the row-security and replay tests: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** two tenants **when** one reads, mutates, replays, links or subscribes to the other's rows or events, including after pooled-connection reuse and in background jobs **then** access is denied.

- **Given** two principals within one account **when** one attempts to access a private conversation, replay stream, artifact, cache entry, workspace or diagnostic owned by the other without a sharing right **then** access is denied even though account scope matches.
- **Given** a durable worker resumes after a restart **when** it resolves scoped state **then** scope comes from the authenticated work record, never from an untrusted request parameter.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-005-isolate-tenants-and-authorize-every-access]].
- **Children:** none.

> [!note] Open points
> None.

## History

- 2026-12-11: proposed same-account private-resource checks from [robotelos #389](https://github.com/robotelos/robotelos/issues/389).
