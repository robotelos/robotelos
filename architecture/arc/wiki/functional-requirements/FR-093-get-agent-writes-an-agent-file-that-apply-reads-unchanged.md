---
id: FR-093
type: functional-requirement
title: Get agent writes an Agent file that apply reads unchanged
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-226]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Get agent writes an Agent file that apply reads unchanged

## Story

As a [[STK-003-agent-builder|agent builder]] I want **`get agent` to write a file that `apply` reads back unchanged**, so that **the file is a faithful copy of the stored agent**.

Issue: [robotelos#226](https://github.com/robotelos/robotelos/issues/226).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Minimal round trip: Given an agent with a name and a model only, When get agent NAME -o yaml output is applied with apply -f -, Then apply reports unchanged and the draft revision does not change (integration, PostgreSQL).
- Full round trip: Given an agent with model, prompt, personality, skills, servers with tools, sub-agents, temperature and runtime settings, When its output is applied unchanged, Then apply reports unchanged and the stored spec equals the one before (integration).
- Status ignored: Given the output with the status block, When applied, Then the status block is accepted and not stored (negative case for a status key outside the block is still refused).
- Newer version exists (negative): Given the printed file is taken, and then a newer prompt version is published, When the printed file is applied, Then it does not move the agent to the newer version (option 1) and the output says so.
- Old model version (negative): Given the draft points at a model version that is not the current one, When get runs, Then it refuses naming spec.model.
- ID with no name (negative): Given a reference whose ID resolves to no record, When get runs, Then it refuses naming the field and the ID.
- Stored guardrails (negative): Given the draft has guardrails, When get runs, Then it refuses naming the guardrails and prints no file.
- No secret: Given any agent with a model that has an auth config, When get prints the file, Then the output contains no authConfig, credential or token value.
- … 2 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
