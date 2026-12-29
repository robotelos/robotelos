---
id: FR-120
type: functional-requirement
title: "Test, deploy and roll back complete agent configurations"
status: draft
created: 2026-12-12
updated: 2026-12-29
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]]"]
building-blocks: ["[[BB-012-rollouts-and-environments]]","[[BB-013-fleet-sync]]","[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]"]
delivery:
delivery-checked:
---

# Test, deploy and roll back complete agent configurations

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to use the existing AgentRollout for a new agent configuration even when only a dependency changed**, so that **I can introduce a change gradually and restore the previous usable configuration**.

Preserve existing immediate, canary, blue/green, pause and rollback operations. A rollout is delivery intent; its generation increases even when it points back to an older configuration. An execution pin is not permission to use a revoked dependency.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a stable revision with URL v4/key v2 and a candidate with URL v5/key v3, **when** an authorized canary begins, **then** the selected share of eligible new work receives the complete candidate and the rest receives stable. No step receives a mixture of the two configurations.
- **Given** work has been accepted on stable, **when** the candidate weight changes, the user switches client, the worker restarts or the run resumes after a pending approval, **then** a step already started keeps its recorded configuration, and each step uses exactly one recorded configuration. A goal or standing goal moves to the eligible configuration at its next safe point, the start of a step, while the capability versions pinned in its plan stay fixed. New conversations enter the current rollout policy. A short conversation of an ordinary agent may finish on its configuration.
- **Given** the candidate passes the required gates, **when** the administrator promotes it, **then** it becomes stable using the same tested effective revision; a pause or weight change does not create another configuration version. If the editable binding changes again during the canary, an authorized promotion of the existing candidate still serves its pinned binding.
- **Given** a prior revision remains authorized, compatible and available, **when** rollback is requested, **then** a newer rollout generation selects that exact previous configuration for future admissions and for goals at their next safe point, without restarting Kubernetes workloads or changing the recorded configuration of a step already started.
- **Given** a candidate lacks a mandatory readiness or authorization gate, **when** admission is requested, **then** it is blocked. Final production promotion requires its own applicable evidence and approvals; a policy-authorized canary can collect evidence before that final gate.
- **Given** a goal is awaiting approval on a canary revision, **when** the fleet applies an abort withdrawing that revision, **then** a step already started finishes on it and the goal's next safe point uses the eligible release. If the release is revoked, a step in flight on it sends nothing more. When no release is eligible, the goal pauses and the person is told. A changed approved action needs a new yes.
- **Given** a conversation of an ordinary agent has an idle pin on a canary revision, **when** the fleet applies an abort withdrawing that revision, **then** the conversation cannot start a new run on it and sees how to recover. The platform never changes that pin implicitly.
- **Given** immediate delivery is requested, **when** the destination has not verified the exact staged revision or its policy requires live evidence, **then** the platform holds or rejects the request until the required conditions are met.
- **Given** a previous endpoint or credential is unavailable or revoked, **when** rollback is requested, **then** the platform rejects that target and shows the reason rather than substituting another dependency.

## Hierarchy

- **Parent:** [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]]. Release moves follow [ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md) and [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8. Moving goals is not built yet.

## History
