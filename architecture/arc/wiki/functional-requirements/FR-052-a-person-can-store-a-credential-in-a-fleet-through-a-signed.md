---
id: FR-052
type: functional-requirement
title: A person can store a credential in a fleet through a signed single-use grant
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-124]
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

# A person can store a credential in a fleet through a signed single-use grant

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to store a credential in a fleet through a signed, single-use grant**, so that **the control plane never sees the secret value, and a grant can't be reused**.

Issue: [robotelos#124](https://github.com/robotelos/robotelos/issues/124).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a session with the account role and permission, when the control plane is asked for a grant for account A, environment E, secret S, then it returns a grant that names A, E, S and one new version id, and it writes one audit record with the actor and the secret reference and no value. Run `go test` on the grant and verification packages, and `make test-integration` for the audit record.
- Given a session without the permission (negative), when it asks for a grant, then no grant is returned and no version id is allocated.
- Given a valid grant, when a value is sent to the fleet intake with it, then the value is stored under that version and the answer holds `has_credential` true and the version id, and nothing else. Run `go test ./runtime/internal/...` for the intake and the integration test against PostgreSQL.
- Given an expired grant (negative), when it is used, then it is refused and no row is written.
- Given a grant already spent (negative), when it is used again, then it is refused and the stored row is unchanged.
- Given two concurrent uses of one grant, when both reach the intake at once, then exactly one stores and the other is refused.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-008-manage-secrets-and-credentials-safely]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
