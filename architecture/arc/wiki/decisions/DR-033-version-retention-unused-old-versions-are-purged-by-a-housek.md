---
id: DR-033
type: decision-record
title: "Version retention: unused old versions are purged by a housekeeping job"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0031]
aliases: ["ADR 0031"]
kind: architecture
decided: 2026-11-26
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Version retention: unused old versions are purged by a housekeeping job

> follows [[MADR]]. Mirrors robotelos [ADR 0031](https://github.com/robotelos/robotelos/blob/main/docs/adr/0031-version-retention-and-purge.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Every versioned resource kept all its versions forever, and declarative files make the number of versions grow with normal use.

Details: [ADR 0031](https://github.com/robotelos/robotelos/blob/main/docs/adr/0031-version-retention-and-purge.md), section "Context".

## Considered Options

- Keep every version forever
- Delete by age alone
- Purge only unused, old versions

The reasons for and against each are in [ADR 0031](https://github.com/robotelos/robotelos/blob/main/docs/adr/0031-version-retention-and-purge.md).

## Decision Outcome

A housekeeping job purges a version only if it is unused and its last use is older than a configurable interval. The current version and the two before it are always kept.

- **robotelos status:** Accepted as direction
- **Implemented:** no

## More Information

Status line of the ADR: Accepted as direction, 2026-11-26 (owner decisions D8 and D10 of that day). The former open points were decided later that day; one detail is open (below).
