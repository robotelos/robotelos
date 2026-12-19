---
id: FR-092
type: functional-requirement
title: An Agent file names its model, prompt, personality, skills and sub-agents
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-225]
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

# An Agent file names its model, prompt, personality, skills and sub-agents

## Story

As a [[STK-003-agent-builder|agent builder]] I want **an Agent file that names its model, prompt, personality, skills and sub-agents**, so that **I can write and review agent definitions by hand in version control**.

Issue: [robotelos#225](https://github.com/robotelos/robotelos/issues/225).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Model by name: Given a model named m1 with a current version, When an agent file names spec.model: m1, Then the stored draft holds that version and the output names it.
- Prompt by name, personality by name, skill by name: Given each exists once, When the file names it, Then the stored draft holds its current version.
- Sub-agent by name: Given an agent a1 with two releases, When the file lists a1 in subAgents, Then the newest release is stored.
- Unknown name (negative): Given no model nope, When the file names spec.model: nope, Then apply fails naming spec.model and nope, and no draft is written (test against a fake client that records writes).
- Ambiguous prompt, personality or skill name (negative): Given the name exists in two scopes, When the file names it, Then apply fails listing both scopes, and nothing is written.
- Archived model (negative): Given model m2 is archived, When the file names it, Then apply fails naming spec.model and m2, and nothing is written.
- Sub-agent without a release (negative): Given agent a2 has no release, When the file lists it, Then apply fails naming subAgents and a2.
- ID still accepted: Given a file that carries a version ID in spec.model, When applied, Then it is stored as today.
- … 4 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
