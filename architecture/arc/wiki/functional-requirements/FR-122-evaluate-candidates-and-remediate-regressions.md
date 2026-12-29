---
id: FR-122
type: functional-requirement
title: "Evaluate agent candidates and stop unsafe rollouts"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]]"]
building-blocks: ["[[BB-012-rollouts-and-environments]]","[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
delivery:
delivery-checked:
---

# Evaluate agent candidates and stop unsafe rollouts

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **to define and apply evidence gates to agent rollouts and see the resulting decisions**, so that **I can detect a regression even when runtime infrastructure is healthy**.

Mandatory evidence/approval enforcement and safe manual remediation are the baseline. Configurable continuous metric providers and automated rollback are the proposed follow-up; they must never weaken the baseline. Exact policy metrics and thresholds remain open.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a candidate and an environment's evaluation policy, **when** required checks run, **then** the platform records the exact revision, destination environment, stage, applicable generation, policy version, observation scope, window and outcome and makes them available to the rollout decision.
- **Given** a configured canary compares goal completion, tool errors, safety, latency or cost, **when** sufficient matching evidence meets its thresholds, **then** the rollout may advance under its authorization policy.
- **Given** too few samples, a missing metric provider, inconclusive or stale evidence, or missing required approval, **when** a gate is evaluated, **then** neither a manual nor an automatic transition can pass that gate; the status explains the reason and supports pause or bounded retry.
- **Given** a confirmed regression and a usable previous revision, **when** configured remediation executes, **then** the rollout aborts or restores stable admission. If no safe target exists, it pauses or blocks affected admission and alerts the operator.
- **Given** a candidate, policy, control epoch or required fleet set changes, **when** older evidence arrives, **then** it cannot authorize progression in the changed rollout scope.
- **Given** a candidate has a confirmed regression and matching progression evidence is lost, **when** an authorized operator aborts, **then** the platform can still withdraw candidate admissions and reports which fleets have applied the withdrawal.

## Hierarchy

- **Parent:** [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
