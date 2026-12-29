---
id: FR-011
type: functional-requirement
title: Keep the platform verifiably correct
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: []
priority: Should
lane: backbone
order:
goal: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
delivery:
delivery-checked:
---

# Keep the platform verifiably correct

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **to have quality gates that prove the platform behaves as specified**, so that **a change cannot silently break durability, isolation or voice behaviour**.

**PROBLEM / GOAL**

The platform promises durability, isolation and voice behaviour that are easy to break by accident. Those promises are only worth something if a change that breaks them fails before it is merged.

Sources: robotelos CI and e2e issues; AGENTS.md.

**Success metric(s).**

No objective yet. Proposed measure: every quality requirement with `testable: true` has a gate in CI, and the required checks stay green on main. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-035-coverage-and-security-scores-show-on-the-readme-and-in-secur]], [[FR-038-the-install-test-removes-the-agent-prompt-and-model-it-creat]], [[FR-039-codecov-ignores-generated-protobuf-code-so-its-figure-matche]], [[FR-069-audit-postgresql-locking-migration-coordination-and-graceful]], [[FR-070-evaluate-frontend-compiler-and-tooling-and-strengthen-isolat]], [[FR-085-a-voice-run-keeps-its-audio-with-one-flag]], [[FR-086-a-failed-voice-chain-keeps-its-recordings-for-seven-days]], [[FR-088-a-postgresql-lock-wait-ends-at-a-set-bound-with-a-lock-timeo]], [[FR-089-the-accounts-engine-and-gateway-roles-stop-within-a-bound-an]], [[FR-096-the-two-rounds-scenario-tests-pass-in-the-coverage-check-on]].

> [!note] Open points
> The measure was proposed by the agent and confirmed by the owner on 2026-12-08.

## History
