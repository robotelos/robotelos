---
id: FR-006
type: functional-requirement
title: Run Robotelos self-hosted
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-004-fleet-agent]]", "[[BB-005-kubernetes-operator]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-005-install-and-run-fully-self-hosted]]","[[GOAL-013-infrastructure-and-provider-independence]]"]
delivery:
delivery-checked:
---

# Run Robotelos self-hosted

## Story

As a [[STK-005-operator|operator]] I want **to install and run the whole platform on infrastructure my organization controls**, so that **no vendor-operated service is in the path of my customers' work**.

**PROBLEM / GOAL**

Regulated organizations can't send customer conversations through a vendor-operated service. They need to run the whole platform on their own database, identity provider, secret store and cluster.

Sources: PRD 1 and 10.8; acceptance outcome 8.

**Success metric(s).**

See [[GOAL-005-install-and-run-fully-self-hosted]]: 0 calls to vendor-operated services during a documented on-premises install (PRD acceptance outcome 8). The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-023-install-on-own-postgresql-identity-provider-secret-store-and]].

> [!note] Open points
> No success metric in the sources.

## History
