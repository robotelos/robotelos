---
id: DR-021
type: decision-record
title: "Self-service delete personal account"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0020]
aliases: ["ADR 0020"]
kind: architecture
decided: 2026-11-26
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Self-service delete personal account

> follows [[MADR]]. Mirrors robotelos [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-delete-personal-account.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Users must be able to delete their own account, but team ownership and foreign keys can block it, and credentials live in the identity provider.

Details: [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-delete-personal-account.md), section "Context".

## Considered Options

- Admin-only deletion
- Self-service deletion with confirmation and blocking rules

The reasons for and against each are in [ADR 0020](https://github.com/robotelos/robotelos/blob/main/docs/adr/0020-delete-personal-account.md).

## Decision Outcome

A user deletes their account by confirming their email. Deletion is blocked while they own a team account or other blocking resources, which they must transfer or delete first.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-26
