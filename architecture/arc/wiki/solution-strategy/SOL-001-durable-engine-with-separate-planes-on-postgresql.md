---
id: SOL-001
type: solution-strategy
title: Durable engine with separate planes on PostgreSQL
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[QR-003-tenant-isolation]]", "[[QR-004-the-model-cannot-grant-authority]]", "[[QR-005-executions-are-pinned-to-an-immutable-release]]", "[[CON-002-open-source-under-apache-2-0]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]", "[[CON-006-go-control-plane-and-data-plane-on-postgresql]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]", "[[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]", "[[DR-008-license-strategy]]"]
state: target
superseded-by:
---

# Durable engine with separate planes on PostgreSQL

> follows [[arc42]] (section 4)

**In short.** Robotelos keeps every accepted piece of customer work in PostgreSQL and lets its own engine move it forward step by step, so a crash or a lost client never loses or repeats work. Managing agents and running them are split into two servers with separate databases, so heavy conversation traffic can't slow down or break agent management, and the other way round.

## Strategy

- Accepted work must survive restarts and never duplicate effects ([[QR-001-accepted-work-survives-restarts-and-lost-clients]], [[QR-002-no-duplicated-or-guessed-external-effects]]) → the engine owns progression and writes every step to one [[DT-021-operation-ledger|Operation ledger]] before acting, with [[DT-022-fencing|fencing]] ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]); Task and Effect are keys on that ledger, not tables ([[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]).
- Management and execution have different workloads ([[CON-006-go-control-plane-and-data-plane-on-postgresql]]) → two servers, control plane and data plane ([[DR-011-two-servers-the-control-plane-and-the-data-plane]]), with separate databases and a compiled [[DT-012-release|flat release]] pulled by the [[DT-024-fleet-and-fleet-agent|fleet agent]] ([[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]).
- Self-hosting at reasonable cost ([[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]) → shared [[DT-025-runtime-pool|runtime pools]] instead of a workload per agent ([[DR-014-shared-runtime-pools-no-workload-per-agent]]).
- The model cannot grant authority ([[QR-004-the-model-cannot-grant-authority]]) → two separate execution strategies, `goal_task` and `react`, each admitted by deterministic code ([[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]).
- Tenant isolation ([[QR-003-tenant-isolation]]) → agent visibility and addressing scoped to the tenant ([[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]).
- Adapters never redefine domain state ([[CON-005-adapters-never-redefine-domain-state]]) → the in-house delivery layer for the conversation protocol ([[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]).
- Open source ([[CON-002-open-source-under-apache-2-0]]) → Apache-2.0 for the whole repository ([[DR-008-license-strategy]]).
