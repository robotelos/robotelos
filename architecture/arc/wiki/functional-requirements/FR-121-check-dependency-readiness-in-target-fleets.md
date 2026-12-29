---
id: FR-121
type: functional-requirement
title: "Verify a candidate can operate in its target fleets"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]]"]
building-blocks: ["[[BB-011-release-compiler]]","[[BB-012-rollouts-and-environments]]","[[BB-013-fleet-sync]]","[[BB-016-engine-role]]"]
priority: Must
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]"]
delivery:
delivery-checked:
---

# Verify a candidate can operate in its target fleets

## Story

As a [[STK-005-operator|operator]] I want **to know whether each required fleet can actually run the candidate configuration**, so that **I do not send customer work to a revision with missing or unusable dependencies**.

Checks can include endpoint reachability, authentication, required permissions, MCP contracts, model availability and engine compatibility. Readiness is necessary but does not itself prove agent quality.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** a production candidate is assigned to fleets A and B but B does not have the exact credential version, **when** readiness is reported, **then** A and B have separate status; B is blocked and overall progression follows the environment's required-fleet policy.
- **Given** a candidate has a valid endpoint and a key that authenticates but lacks a required permission, **when** safe validation runs, **then** the missing permission is reported as a failure or unverified rather than success. Required unverified checks block the relevant gate.
- **Given** a fleet receives a release, **when** the operator inspects it, **then** delivery, application of the desired generation, dependency readiness and evaluation results can be distinguished. A fleet may stage the candidate at zero traffic while these checks run.
- **Given** an older fleet reports only the shared artifact digest or a readiness report refers to an earlier revision, split, generation, control epoch, fleet registration or required fleet set, **when** it is processed, **then** it cannot mark the current candidate ready.
- **Given** validation requires a real external write, **when** a safe probe is unavailable, **then** no uncontrolled side effect is performed; the required evidence remains unverified or must be supplied through an authorized evaluation.

## Hierarchy

- **Parent:** [[FR-013-roll-out-promote-pause-and-roll-back-a-release-by-cohort]].
- **Children:** none.

> [!note] Target requirement; implementation tracked by [robotelos issue 450](https://github.com/robotelos/robotelos/issues/450). Open design points: [[ISS-002-confirm-effective-revision-and-quality-targets]].

## History
