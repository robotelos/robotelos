---
id: DT-033
type: domain-term
title: Concern
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [domain-term]
aliases: ["standing concern"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Concern

**Definition.** Proposed: a small standing rule owned by one person in one account that submits a finite [[DT-004-goal]] when it fires.

**In context.** A concern has a trigger (a kind of observation, or a schedule), a deterministic condition over facts and a goal template. It never runs a model. It acts with its owner's delegated identity, reads by default and writes only inside a scope the owner approved beforehand ([[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]], [[FR-106-book-on-a-schedule-through-a-standing-concern]], [[QR-021-bounded-unattended-work]]). The term and the design are proposed in [robotelos#294](https://github.com/robotelos/robotelos/issues/294) and not decided ([[FR-103-decide-how-goals-react-to-the-world-without-a-message]]).

**Distinguish from.** The agent PRD of robotelos (rule 3, Target) uses "concern" for durable context that a person states, such as "ask before destructive production changes", which is never silently promoted to a goal. Whether both are one concept is open (closing round Q5 of [[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]).
