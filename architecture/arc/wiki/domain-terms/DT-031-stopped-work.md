---
id: DT-031
type: domain-term
title: Stopped work
status: draft
created: 2026-12-09
updated: 2026-12-29
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [domain-term]
aliases: ["paused run", "stopped run"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Stopped work

**Definition.** Work on a [[DT-004-goal]] that the engine has stopped and left waiting for a person, because it could not go on by itself.

**In context.** The engine stops work when a step was refused and no other choice is left, when the plan finished without meeting the goal's criteria, when an outcome is unknown ([[DT-030-unknown-outcome]]), or on an internal fault. The person is told once. In the code the [[DT-001-run]] has the status `PAUSED`, and its goal stays active. Stopped work counts toward no limit of open goals ([ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 6, not built yet). Today the person who started it can cancel it ([[FR-100-cancel-work-that-stopped]]). They can change it only if it stopped for a business reason, such as a refusal with evidence that nothing was done ([[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]).

**Distinguish from.** Suspended work, which the person asked to wait and can ask to go on. Cancelled work, which is over. A goal that is blocked, which the robotelos design reserves for "nothing can run, tasks are waiting".
