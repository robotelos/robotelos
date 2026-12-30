---
id: FR-009
type: functional-requirement
title: Work and inspect in the web console
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-006-web-ui]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]","[[GOAL-020-operational-transparency-and-safe-intervention]]"]
delivery:
delivery-checked:
---

# Work and inspect in the web console

## Story

As a [[STK-005-operator|operator]] I want **to see agents, executions, plans and evidence in the web UI**, so that **I can configure and diagnose without reading the database**.

**PROBLEM / GOAL**

Operators and builders need to see what an agent did and why, without writing SQL against the platform's database.

Sources: robotelos UI issues; ADR 0012.

**Success metric(s).**

No objective yet. Proposed measure: the common diagnosis questions (which release ran, which steps, which approvals, which effects) are answered in the console without a database query. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-046-prompt-skill-and-model-forms-show-their-help-text-not-a-raw]], [[FR-047-the-prompt-content-editor-fits-its-card-in-the-create-wizard]], [[FR-048-the-playground-offers-the-agents-that-have-a-rollout-in-the]], [[FR-049-the-agent-review-step-shows-the-ai-model-the-agent-will-use]], [[FR-051-an-environment-with-no-rollout-lets-a-person-deploy-a-publis]], [[FR-059-add-an-execution-explorer-backed-by-authoritative-execution]], [[FR-060-visualize-goal-plans-and-behavior-tree-execution-with-react]], [[FR-061-build-a-reusable-agent-activity-transcript-and-execution-tim]], [[FR-064-ship-a-contract-compatible-standalone-interactive-demo]], [[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]], [[FR-066-add-operational-dashboards-using-existing-telemetry-and-exec]], [[FR-067-compose-a-resizable-conversation-and-execution-workspace]], [[FR-068-evaluate-node-free-web-console-distribution-and-embedded-go]], [[FR-081-the-console-and-the-web-ui-show-an-interrupted-reply]].

> [!note] Open points
> The measure was proposed by the agent and confirmed by the owner on 2026-12-08.

## History
