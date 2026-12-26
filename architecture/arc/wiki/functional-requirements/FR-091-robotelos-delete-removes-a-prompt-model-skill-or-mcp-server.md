---
id: FR-091
type: functional-requirement
title: Robotelos delete removes a prompt, model, skill or MCP server by name
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-220]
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

# Robotelos delete removes a prompt, model, skill or MCP server by name

## Story

As a [[STK-003-agent-builder|agent builder]] I want **`robotelos delete` to remove a prompt, model, skill or MCP server by name**, so that **I can clean up any resource kind the same way**.

Issue: [robotelos#220](https://github.com/robotelos/robotelos/issues/220).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a stored prompt, when robotelos delete prompt NAME --yes runs, then it prints prompt/NAME deleted, and a following robotelos get prompt NAME (once #219 lands) or prompt show reports it missing. Integration against PostgreSQL, for each of the four kinds.
- Given a stored model, when robotelos delete model NAME runs on a non-terminal without --yes, then it refuses, names --yes, and the model is still stored. *(negative)*
- Given a terminal, when delete runs without --yes and the answer is no, then nothing is deleted. *(negative; test with an injected terminal check, not by hand)*
- Given a model that an agent release uses, when delete runs with --yes, then the server refusal is shown, the message says to archive, and the model is still stored. *(negative)*
- Given a version that moves between the read and the delete, when delete runs, then the conflict is reported, nothing is removed, and the message names the stored version. *(negative; fake that returns a version conflict)*
- Given a prompt name in two scopes, when delete runs without --scope, then it is refused and names --scope; with --scope only that prompt is deleted. *(negative for the first part)*
- Given no such name, when delete runs, then it is an error; with --ignore-not-found it exits 0. *(negative for the first part)*
- Given the old commands, when robotelos prompt delete ..., model delete, skill delete or mcp-server delete runs, then it answers "unknown command" with a pointer to robotelos delete KIND NAME, and removes nothing. *(negative)*
- … 2 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
