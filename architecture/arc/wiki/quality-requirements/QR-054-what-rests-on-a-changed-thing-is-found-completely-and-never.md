---
id: QR-054
type: quality-requirement
title: "What rests on a changed thing is found completely and never undone unasked"
status: draft
local-authoring: true
created: 2026-12-29
updated: 2026-12-29
sources: ["[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: ["[[FR-152-learn-what-a-cancellation-affects-and-decide-what-to-undo]]","[[QR-003-tenant-isolation]]","[[QR-044-personal-context-and-notifications-respect-user-control]]"]
tags: [quality-requirement]
dimensions: ["reliable","safe"]
priority: must
testable: true
---

# What rests on a changed thing is found completely and never undone unasked

**Quality goal / stakeholder benefit.** People can rely on hearing about every consequence of a cancellation, and on keeping the decision.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A provider that reports a cancellation, or the person.
- **Stimulus.** A thing is undone on which others rest, directly or through another thing; the same report arrives twice.
- **Environment.** Relations are stored in PostgreSQL. Things of other people, other agents and other accounts exist beside them.
- **Response.** Code follows the stored relations, without a model. The person gets one message that names what still matters. When a limit cuts the list, the message says that there is more.
- **Measure.** In the scenarios, over at most three relations and 50 things: no related thing is missing without a hint, no thing of somebody else is named, a repeated report brings no second message, and nothing is cancelled without a yes.

**Applies to.** [[FR-152-learn-what-a-cancellation-affects-and-decide-what-to-undo]].

> [!note] A time limit for the query is not set. [[DR-051-a-graph-of-the-things-that-capabilities-return]] looks at a graph database only when a measured query is too slow for a person who waits.
