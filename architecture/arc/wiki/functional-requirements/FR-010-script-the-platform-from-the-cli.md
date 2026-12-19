---
id: FR-010
type: functional-requirement
title: Script the platform from the CLI
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-007-cli]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
delivery:
delivery-checked:
---

# Script the platform from the CLI

## Story

As a [[STK-003-agent-builder|agent builder]] I want **to manage resources from files and the command line**, so that **agent definitions live in version control and apply repeatably**.

**PROBLEM / GOAL**

Agent definitions should live in version control and be applied the same way every time, by people and by CI, instead of being clicked together.

Sources: robotelos CLI issues; ADR 0037.

**Success metric(s).**

No objective yet. Proposed measure: every resource the console can change can also be applied from a file with the CLI, with the same result. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-040-local-stack-state-env-file-readiness-and-secret-writes-are-t]], [[FR-042-mock-user-spec-files-keep-every-field-they-carry-and-refuse]], [[FR-043-expected-version-and-force-are-refused-together-before-any-r]], [[FR-044-a-version-conflict-shows-its-reason-and-the-stored-version]], [[FR-056-the-release-robotelos-links-no-server-code-and-dev-up-runs-t]], [[FR-057-robotelos-load-ships-as-its-own-archive-in-every-release]], [[FR-079-the-chat-shows-that-a-reply-was-interrupted]], [[FR-091-robotelos-delete-removes-a-prompt-model-skill-or-mcp-server]], [[FR-092-an-agent-file-names-its-model-prompt-personality-skills-and]], [[FR-093-get-agent-writes-an-agent-file-that-apply-reads-unchanged]].

> [!note] Open points
> The measure was proposed by the agent and confirmed by the owner on 2026-12-08.

## History
