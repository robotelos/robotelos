---
id: FR-053
type: functional-requirement
title: A turn's span carries the load run id, so the run link finds its store spans
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-126]
stereotype: agile
level: story
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A turn's span carries the load run id, so the run link finds its store spans

## Story

As a [[STK-001-core-maintainer|core maintainer]] I want **each turn's trace span to carry the load-test run id**, so that **a load-test report links straight to the traces of that run**.

Issue: [robotelos#126](https://github.com/robotelos/robotelos/issues/126).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- a request whose valid run id is on the request span, the server starts the turn it causes, the turn span has the attribute robotelos.load.run.id with the same value. *(span recorder test)*
- a request with no run id, the server starts its turn, the turn span has no robotelos.load.run.id attribute. *(negative)*
- a request whose run id is invalid under the server's rule, the server starts its turn, the turn span has no attribute and the turn completes. *(negative)*
- a turn that is retried after a lost lease, it is claimed by another worker, its span carries the same run id as the first attempt.
- a turn with a run id, metrics and logs are recorded for it, no metric attribute and no log field contains robotelos.load.run.id. *(negative)*
- the migration, it is applied to a database with existing turn rows, the rows keep working and the new column is empty (no id). *(pgTAP or migration test as in db/tests)*
- a checkout of this change, go test ./protocol/... runs from the repository root, it passes.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
