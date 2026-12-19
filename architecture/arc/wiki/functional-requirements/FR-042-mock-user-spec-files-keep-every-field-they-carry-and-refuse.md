---
id: FR-042
type: functional-requirement
title: Mock-user spec files keep every field they carry and refuse unknown keys
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-92]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Mock-user spec files keep every field they carry and refuse unknown keys

## Story

As a [[STK-003-agent-builder|agent builder]] I want **mock-user spec files to keep every field and refuse unknown keys**, so that **a typo or a dropped field in my file never goes unnoticed**.

Issue: [robotelos#92](https://github.com/robotelos/robotelos/issues/92).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a spec file with userId, actorKind set to customer, linkedAuthUserId, name, description and scope, when mock-user create runs against a fake MockUsers client, then the recorded request's spec carries every one of those values.
- Given the same file, when mock-user update <account> <id> --expected-version 3 runs against the fake, then the recorded request carries every value and expected version 3.
- Given a spec file with the proto names (user_id, actor_kind, linked_auth_user_id), when create runs against the fake, then the recorded request carries the same values as case 1.
- (negative) Given a spec file with an unknown key such as actor_kinds, when create or update runs, then the command fails with an error that names actor_kinds and MockUserSpec, and the fake records no request.
- (negative) Given a spec file that is not valid JSON, or a --spec-file path that does not exist, when create or update runs, then the command fails and the fake records no request.
- (negative) Given a spec file with only the key name (the other fields absent), when update runs, then the request carries the name and the other fields are empty as the file says. Not a refusal: a missing key is allowed.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
