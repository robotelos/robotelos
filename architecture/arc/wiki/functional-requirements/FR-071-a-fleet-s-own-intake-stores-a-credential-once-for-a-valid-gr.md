---
id: FR-071
type: functional-requirement
title: A fleet's own intake stores a credential once for a valid grant and refuses every replay
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-181]
stereotype: agile
level: story
parent: ["[[FR-008-manage-secrets-and-credentials-safely]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A fleet's own intake stores a credential once for a valid grant and refuses every replay

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **a fleet's intake to store a credential once for a valid grant and refuse every replay**, so that **a captured request can't be used to overwrite a credential**.

Issue: [robotelos#181](https://github.com/robotelos/robotelos/issues/181).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the test signer and a grant for account A, environment E, secret S and version V, when the value is submitted to the intake, then the response reports `has_credential` true and version V, and the store opens the value for A, E, S and V.
- Given a grant that was used once, when the same grant is submitted again (negative), then it is refused and the row for V is unchanged.
- Given two concurrent submissions of one grant (negative), then exactly one stores and the other is refused.
- Given a grant for account A, when it is submitted for account B (negative), then it is refused and no row is written for B.
- Given a grant for environment E, when it is submitted for F (negative), then it is refused.
- Given a grant for secret S, when it is submitted for S2 (negative), then it is refused.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-008-manage-secrets-and-credentials-safely]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
