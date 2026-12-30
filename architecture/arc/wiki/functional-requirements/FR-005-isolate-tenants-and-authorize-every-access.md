---
id: FR-005
type: functional-requirement
title: Isolate tenants and authorize every access
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-001-control-plane]]", "[[BB-002-data-plane]]"]
priority: Must
lane: backbone
order:
goal: ["[[GOAL-004-tenants-never-see-each-other]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]"]
delivery:
delivery-checked:
---

# Isolate tenants and authorize every access

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to be sure no other tenant can see or change my data and that every access is authorized**, so that **I can run sensitive work for many customers on one platform**.

**PROBLEM / GOAL**

Many tenants share one platform and one database. One missing filter in one query would expose another tenant's conversations, so isolation can't depend on every developer remembering it.

Sources: PRD 6; acceptance outcome 2.

**Success metric(s).**

See [[GOAL-004-tenants-never-see-each-other]]: 0 cross-tenant accesses in the row-security and replay tests, including pooled-connection reuse and background jobs (PRD acceptance outcome 2). The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]].

> [!note] Open points
> No success metric in the sources.

## History
