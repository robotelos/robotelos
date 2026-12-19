---
id: FR-141
type: functional-requirement
title: "Manage personal assistant preferences"
status: draft
created: 2026-12-16
updated: 2026-12-16
sources: ["[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-132-inspect-and-control-persistent-assistant-memory]]","[[FR-136-use-a-reference-personal-assistant-through-public-interfaces]]"]
tags: [functional-requirement, issue-646]
stereotype: agile
level: story
parent: ["[[FR-137-serve-personalized-instances-from-shared-agent-definitions]]"]
building-blocks: ["[[BB-002-data-plane]]"]
priority: Should
lane: platform
order:
goal: ["[[GOAL-022-personalize-shared-agent-definitions-at-scale]]","[[GOAL-021-continuous-and-proactive-personal-assistant-experience]]"]
delivery:
delivery-checked:
---

# Manage personal assistant preferences

## Story
As a [[STK-002-customer-or-represented-party]] I want to name my concierge and choose supported preferences from any authorized client, so it feels like my assistant.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an eligible authenticated person, when they read, change or reset an allowed preference through a public interface, then the same logical assistant reflects it at the declared boundary across clients and supported channels.
- Given concurrent updates, obsolete schema, invalid value or another person's address, when a mutation is submitted, then handle the conflict or refuse without unauthorized changes.
- Given a release upgrade, when the new preference schema is applied, then preserve compatible values and handle incompatibility by documented migration/default; never use preference changes to grant new permissions.

## Hierarchy
- **Parent:** [[FR-137-serve-personalized-instances-from-shared-agent-definitions]].
- **Children:** none.

## History
[#646](https://github.com/robotelos/robotelos/issues/646).
