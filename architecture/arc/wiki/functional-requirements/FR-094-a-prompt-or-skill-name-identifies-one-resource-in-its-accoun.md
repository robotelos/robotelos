---
id: FR-094
type: functional-requirement
title: A prompt or skill name identifies one resource in its account
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-227]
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

# A prompt or skill name identifies one resource in its account

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **a prompt or skill name to identify exactly one resource in my account**, so that **a name in a file or command always means the same thing**.

Issue: [robotelos#227](https://github.com/robotelos/robotelos/issues/227).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a database in which one account holds a team prompt greeter and a personal prompt greeter, When the control migrations run, Then the migration fails and its error names both ids, the scopes and the owner, and no row changes.
- Given a team prompt greeter in account A, When a member of A creates a personal prompt greeter, Then the create is refused with ABORTED and no row is written.
- Given member X holds a personal prompt notes in account A, When member Y of A creates a team prompt notes, Then the create is refused with ABORTED and the message is the same text as for a team clash.
- Given account A holds greeter, When account B creates greeter, Then the create succeeds.
- Cases 2 to 4 hold for skills.
- Given prompts alpha and beta in account A, When beta is renamed to alpha, Then the rename is refused with ABORTED and beta keeps its name.
- Given greeter (team) and greeter-2 (a personal prompt of another member), When a member duplicates greeter, Then the copy is named greeter-3, and the copy succeeds.
- Given the existing policy tests in db/control/tests/prompts.test.sql and skills.test.sql, When they run after the change, Then every policy assertion still passes and only the name assertions changed.
- … 1 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
