---
id: SRC-019
type: source
title: "Terms, things and their relations: design review 2026-12-29"
status: ingested
local-authoring: true
created: 2026-12-29
updated: 2026-12-29
tags: [source]
source-type: interview
origin: conversation with the owner on 2026-12-29 (no file)
captured: 2026-12-29
sha256:
ingested-pages: ["[[FR-151-explain-the-words-of-an-organization-to-its-agent]]","[[FR-152-learn-what-a-cancellation-affects-and-decide-what-to-undo]]","[[QR-054-what-rests-on-a-changed-thing-is-found-completely-and-never]]","[[DR-052-what-the-types-of-things-mean-is-kept-in-reviewed-term-files]]","[[DR-051-a-graph-of-the-things-that-capabilities-return]]","[[FR-132-inspect-and-control-persistent-assistant-memory]]","[[FR-150-prepare-owner-controlled-handoffs-for-external-tasks]]"]
---

# Terms, things and their relations: design review 2026-12-29

A review with the owner of how an assistant learns words, keeps things and follows their relations, after the measurements for [robotelos#961](https://github.com/robotelos/robotelos/issues/961). No file was captured; the decisions are in ADR 0059 and ADR 0062 of robotelos.

## Closing round

1. Is a relation needed that says that a device was bought with an invoice? → open; recommended: decide with the first case that needs it (ADR 0059, decision 16).
2. How long is a remembered thing kept, and how is it erased? → decided on the same day in another review: [ADR 0066](https://github.com/robotelos/robotelos/blob/main/docs/adr/0066-retention-and-erasure-of-things.md).

## Decisions while grilling

- The words of an organization are written as text into the instructions of its agent; no block of its own is built (owner, 2026-12-29).
- Terms stay in memory and concrete things in the database; not everything of a household is stored, only what has a reason (owner agreed, 2026-12-29).
- Proposed and not confirmed by the owner yet: relations within one request, undoing as a goal of its own, and the measured reason for a graph database (ADR 0059, decisions 14, 15 and 17).
