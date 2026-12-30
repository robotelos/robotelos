---
id: FR-132
type: functional-requirement
title: "Inspect and control persistent assistant memory"
status: draft
created: 2026-12-16
updated: 2026-12-29
sources: ["[[raw/sources/SRC-014-persistent-personal-assistant-experience]]","[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: ["[[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]"]
tags: [functional-requirement, issue-596]
stereotype: agile
level: story
parent: ["[[FR-126-provide-a-persistent-personal-assistant-interaction-profile]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: ["[[GOAL-018-persistent-agent-identity-memory-and-context]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Inspect and control persistent assistant memory

## Story

As a [[STK-002-customer-or-represented-party]] I want **to see and correct what the assistant remembers**, so that **personalization is useful without giving up privacy**.

Issue: [robotelos#596](https://github.com/robotelos/robotelos/issues/596).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- A relevant authorized preference is recalled across devices and conversations; source, scope and whether inferred or stated are visible.
- Correction supersedes the earlier item; deletion excludes it from future retrieval and derived indexes per retention/erasure contract. Learning can be disabled.
- Retrieval is bounded and scoped to the principal and authorized agent context; another principal cannot access it, and a memory item cannot confer capability authority.
- A device, a contract or a similar thing is remembered only when the person asks for it or a task has just found it; nothing is collected in advance. (added from [[DR-051-a-graph-of-the-things-that-capabilities-return]]; see [[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]])
- Such an entry holds what the thing is called, the dates that matter, the other party's name and a reference to its document. The content stays in the document and is loaded when needed, only for a person who may see it.

## Hierarchy

- **Parent:** [[FR-126-provide-a-persistent-personal-assistant-interaction-profile]].
- **Children:** none.

> [!note] Target requirement. Delivery and policy choices remain subject to the linked issue and [[SOL-016-persistent-agent-centric-interaction-and-proactive-communication]].
