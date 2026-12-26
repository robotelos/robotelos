---
id: FR-020
type: functional-requirement
title: Resume accepted work after a process restart
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-004-execute-work-durably-with-safe-effects]]"]
building-blocks: []
priority: Must
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Resume accepted work after a process restart

## Story

As a [[STK-005-operator|operator]] I want **to resume accepted work after a process restart**, so that **a crash or a deployment never loses work a customer already handed over**.

**PROBLEM / GOAL**

Data plane processes are restarted for deployments and crash on faults. Work that was accepted before the restart must carry on from where it stopped.

**Success metric(s).**

Accepted runs lost after a kill and restart of the data plane: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a run with accepted work **when** the data plane is killed and restarted **then** the run resumes from its last recorded Operation.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-004-execute-work-durably-with-safe-effects]].
- **Children:** none.

> [!note] Open points
> None.

## History
