---
id: FR-023
type: functional-requirement
title: Install on own PostgreSQL, identity provider, secret store and cluster
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-006-run-robotelos-self-hosted]]"]
building-blocks: []
priority: Should
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Install on own PostgreSQL, identity provider, secret store and cluster

## Story

As a [[STK-005-operator|operator]] I want **to install on own PostgreSQL, identity provider, secret store and cluster**, so that **I can run Robotelos where my customers' data is allowed to be, with no vendor service in the path**.

**PROBLEM / GOAL**

Regulated organizations need to install everything on their own infrastructure, from published images and charts, using their own database, identity provider, secret store and cluster.

**Success metric(s).**

Calls to vendor-operated services during an on-premises install: 0.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** an organization's own infrastructure **when** Robotelos is installed from the published images and Helm charts **then** it runs without a call to a vendor-operated service.

**Scope.** in: the behaviour above · out: what the parent epic and [[CTX-001-robotelos-platform-scope]] exclude.

## Hierarchy

- **Parent:** [[FR-006-run-robotelos-self-hosted]].
- **Children:** none.

> [!note] Open points
> None.

## History
