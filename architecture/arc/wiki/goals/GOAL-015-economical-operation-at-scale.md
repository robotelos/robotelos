---
id: GOAL-015
type: goal
title: "Resource-efficient operation at scale"
status: draft
created: 2026-12-15
updated: 2026-12-16
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: ["[[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]]","[[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]]","[[QR-013-one-noisy-principal-does-not-starve-others]]","[[QR-031-ims-integration-adds-bounded-latency]]","[[QR-034-telephony-remains-available-under-ai-overload-and-drain]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-004-tenant-administrator]]","[[STK-005-operator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Total attributable platform infrastructure cost, excluding model inference, divided by verified completed goals under a defined concurrency and idle-agent workload"
baseline:
target:
horizon:
---

# Resource-efficient operation at scale

## Objective

- **Purpose.** Many logical agents can remain available without allocating dedicated compute to every idle identity; active work receives appropriate resources and isolation.
- **Advantage.** Organizations can serve large populations of assistants economically while maintaining latency and security.
- **Metric.** Total attributable platform infrastructure cost, excluding model inference, divided by verified completed goals under a defined concurrency and idle-agent workload.

**Example.** A provider offers assistants to a million customers. Their identities, preferences and pending goals persist while idle; active work uses shared capacity or isolated execution when required.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

**Native telephony extension.** Ordinary call signalling must not allocate an AI runtime or media worker per eligible subscriber. Allocate shared voice/participation capacity for active, authorized sessions; measure active-session capacity, CPU/memory, ownership renewal and reconciliation overhead and ordinary-call latency independently. Maintain the existing cost-per-completed-goal metric; no new numerical capacity or cost target is established here.

**Shared concierge extension.** Adding eligible principals or modifying their preferences must not multiply deployable definitions, revisions or dedicated idle workers. See [[GOAL-022-personalize-shared-agent-definitions-at-scale]] and [[QR-047-personalization-does-not-multiply-deployments]].

## Impact

- **Addressed stakeholders:** [[STK-004-tenant-administrator]], [[STK-005-operator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> The population is illustrative, not a capacity claim. Define load, cost accounting, idle duration, security and latency floors; report CPU, memory, storage, p95/p99 latency and isolation overhead. Baseline, target and horizon remain open.
