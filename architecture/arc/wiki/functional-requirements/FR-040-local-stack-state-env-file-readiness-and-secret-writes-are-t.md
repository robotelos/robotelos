---
id: FR-040
type: functional-requirement
title: Local stack state, env file, readiness and secret writes are tested without Docker
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-67]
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

# Local stack state, env file, readiness and secret writes are tested without Docker

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **the local stack's state, env file, readiness and secret writes tested without Docker**, so that **the CLI's local stack stays reliable and its coverage can rise**.

Issue: [robotelos#67](https://github.com/robotelos/robotelos/issues/67).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- *Given* a directory that does not exist yet, *when* the directory check runs on it, *then* the directory is created, the check returns no error, and no temporary file is left behind.
- *Given* a path whose parent is a regular file, *when* the directory check runs on it, *then* it returns an error that names the path.
- *Given* a stack directory, *when* the environment file is written, *then* the file holds the database password and the database name from the state, and its permissions are owner-only.
- *Given* an environment file path whose parent cannot be created, *when* the environment file is written, *then* it returns an error and writes nothing.
- *Given* a database address on a loopback port with nothing listening and a short timeout, *when* waiting for the database, *then* it returns an error that names the timeout, and it returns within a few seconds of that timeout.
- *Given* a cancelled context, *when* waiting for the database, *then* it returns the context's error without waiting for the timeout.
- Further criteria: see the issue.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
