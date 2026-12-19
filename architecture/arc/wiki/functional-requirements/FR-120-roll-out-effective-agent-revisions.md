---
id: FR-120
type: functional-requirement
title: "Test, deploy and roll back complete agent configurations"
status: draft
created: 2026-12-12
updated: 2026-12-15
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

- **Given** a stable revision with URL v4/key v2 and a candidate with URL v5/key v3, **when** an authorized canary begins, **then** the selected share of eligible new work receives the complete candidate and the rest receives stable. No execution receives a mixture of the two configurations.
- **Given** an execution has been accepted on stable, **when** the candidate weight changes, the user switches client, the worker restarts or the execution resumes after a pending approval, **then** that execution still uses its recorded configuration. New conversations enter the current rollout policy. Work admitted under an existing conversation pin keeps that selection while eligible.
- **Given** the candidate passes the required gates, **when** the administrator promotes it, **then** it becomes stable using the same tested effective revision; a pause or weight change does not create another configuration version. If the editable binding changes again during the canary, an authorized promotion of the existing candidate still serves its pinned binding.
- **Given** a prior revision remains authorized, compatible and available, **when** rollback is requested, **then** a newer rollout generation selects that exact previous configuration for future admissions without restarting Kubernetes workloads or changing existing execution pins.
- **Given** a candidate lacks a mandatory readiness or authorization gate, **when** admission is requested, **then** it is blocked. Final production promotion requires its own applicable evidence and approvals; a policy-authorized canary can collect evidence before that final gate.
- **Given** a conversation has an idle pin on a canary revision and another execution on that canary is already awaiting approval, **when** the fleet applies an abort withdrawing that revision, **then** the idle conversation cannot start a new run on it and sees how to recover, while the accepted execution resumes on its original revision if authorization and dependencies still permit it. The platform never changes either pin implicitly.
- **Given** immediate delivery is requested, **when** the destination has not verified the exact staged revision or its policy requires live evidence, **then** the platform holds or rejects the request until the required conditions are met.
- **Given** a previous endpoint or credential is unavailable or revoked, **when** rollback is requested, **then** the platform rejects that target and shows the reason rather than substituting another dependency.

## Hierarchy

- **Parent:** [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
