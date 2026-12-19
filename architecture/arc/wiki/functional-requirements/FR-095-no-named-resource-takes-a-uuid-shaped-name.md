---
id: FR-095
type: functional-requirement
title: No named resource takes a UUID-shaped name
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-230]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# No named resource takes a UUID-shaped name

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **no named resource to accept a UUID-shaped name**, so that **a name can never be confused with an id**.

Issue: [robotelos#230](https://github.com/robotelos/robotelos/issues/230).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the shared function, When it is given 3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b and the same text in capitals, Then it refuses both. Run: go test ./runtime/internal/controlplane/core -count=1.
- Given the shared function, When it is given a1b2c3 and abcdefgh-ijkl-mnop-qrst-uvwxyz012345 (36 characters, not in the 8-4-4-4-12 hex layout), Then it accepts both. Run: the command of line 1.
- Given an account, When a create of an agent, prompt, skill, model, MCP server and account slug is sent with 3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b, Then each is refused with the invalid-argument code, the message names the rule, and no row is written. Run: go test -tags=integration ./runtime/internal/controlplane/agents ./runtime/internal/controlplane/prompts …
- Given an existing resource of each kind that supports rename, When it is renamed to the UUID-shaped name, Then the rename is refused and the name stays. Same command as line 3.
- Given a resource file with the UUID-shaped name, When robotelos apply -f <file> runs, Then the message names the rule and nothing is written. Run: go test ./runtime/app/cli ./runtime/internal/mcpapi -count=1. The web UI message is checked by hand (not checked how the UI shows the error).
- Given names that matched before, such as greeter and a1b2c3, When they are created, Then they succeed. Covered by the success cases of line 3's command.
- Given the new migration, When the control database is migrated twice, Then it applies both times and the pgTAP suite passes. Run: make test-integration.
- Given the query in Detail run against a development database, When it returns rows, Then the owner decides what happens to them before the check is merged. Not runnable by the builder without a database; the result is posted on the issue.
- … 1 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
