---
id: FR-072
type: functional-requirement
title: A revoked fleet secret version stops resolving and its state is visible
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-193]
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

# A revoked fleet secret version stops resolving and its state is visible

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to revoke one version of a fleet secret and see its state**, so that **a leaked or rotated key stops working at once**.

Issue: [robotelos#193](https://github.com/robotelos/robotelos/issues/193).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an active version V1 of secret S in account A, environment dev, When a person of account A revokes V1 from the CLI, Then get secret shows V1 as revoked and the fleet reports the state to the control plane.
- Given V1 is revoked and is the only version of S, When the store is asked whether S is present, Then it answers false.
- Given V1 is revoked and V2 of S is active, When the store opens S, Then V2 is returned and V1 is not, and no revoked value is returned.
- *(negative)* Given V1 is revoked, When V1 is requested by its id, Then the store returns the revoked error with no value, and the error text holds no value.
- *(negative)* Given account B holds version V9 of a secret, When account A asks to revoke V9, Then the request is refused as not found and V9 is unchanged (row-level security test).
- *(negative)* Given S is revoked in dev, When prod of S is opened, Then it is still active (environments are separate).
- *(negative)* Given a person without the revoke permission, When they call the revoke route, Then the request is refused and nothing is written.
- *(negative)* Given a version id that does not exist, When a revoke is requested, Then it is refused and nothing changes.
- … 6 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-008-manage-secrets-and-credentials-safely]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
