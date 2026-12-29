---
id: DR-049
type: decision-record
title: Dates read from documents the owner shares
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0056]
aliases: ["ADR 0056"]
kind: architecture
decided: 2026-12-23
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]", "[[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]", "[[QR-044-personal-context-and-notifications-respect-user-control]]"]
amends: []
superseded-by: []
---

# Dates read from documents the owner shares

> follows [[MADR]]. Mirrors robotelos [ADR 0056](https://github.com/robotelos/robotelos/blob/main/docs/adr/0056-dates-read-from-documents-the-owner-shares.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

School letters and club notices hold dates a family must plan around, but nothing read documents, and an owner's correction was not kept.

Details: [ADR 0056](https://github.com/robotelos/robotelos/blob/main/docs/adr/0056-dates-read-from-documents-the-owner-shares.md), section "Context".

## Considered Options

- Documents uploaded into the conversation
- A document source capability reading folders the owner shared (chosen)

The reasons for and against each are in [ADR 0056](https://github.com/robotelos/robotelos/blob/main/docs/adr/0056-dates-read-from-documents-the-owner-shares.md).

## Decision Outcome

`documents.dates` reads only folders the owner shared and keeps a value only if it is written in the document text. Conflicts come from the existing overlap check. A weekly view is a standing goal that tells only what is new; `documents.correct` keeps the owner's correction. Items from private documents are not told where others read along.

- **robotelos status:** Accepted
- **Implemented:** yes (2026-12-23, three slices)

## More Information

Status line of the ADR: Accepted, 2026-12-23. The owner accepted the recommendation of each of items 1 to 8, one by one. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
