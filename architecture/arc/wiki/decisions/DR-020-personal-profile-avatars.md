---
id: DR-020
type: decision-record
title: "Personal profile avatars"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0019]
aliases: ["ADR 0019"]
kind: architecture
decided: 2026-11-26
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Personal profile avatars

> follows [[MADR]]. Mirrors robotelos [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-personal-profile-avatars.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The Control API exposes a picture URL on personal accounts, but Robotelos has no object store for uploaded files.

Details: [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-personal-profile-avatars.md), section "Context".

## Considered Options

- Add an upload and an object store now
- Accept external HTTPS URLs only

The reasons for and against each are in [ADR 0019](https://github.com/robotelos/robotelos/blob/main/docs/adr/0019-personal-profile-avatars.md).

## Decision Outcome

Only external HTTPS URLs are accepted for avatars. No upload is built until a storage backend is chosen in a later record.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-26
