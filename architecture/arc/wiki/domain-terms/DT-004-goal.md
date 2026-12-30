---
id: DT-004
type: domain-term
title: Goal
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: Data plane engine
agreed: false
stereotype: 
---

# Goal

**Definition.** What a person wants achieved, accepted by the platform.

**In context.** A goal belongs to an owner: the account, environment, agent and verified principal the agent works for. That is a person today and a group later ([#1076](https://github.com/robotelos/robotelos/issues/1076)). A conversation is where the goal was asked. A person can have any number of open goals ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md), not built yet). A turn with no verified principal starts no goal, and the agent says so. Goal activation is an explicit authorized decision; a proposal or an already satisfied goal does not create duplicate work (PRD 5.3).

**Distinguish from.** [[DT-003-task]] (one unit of work inside a goal) and the Conversation it was inferred from.
