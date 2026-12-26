---
id: SRC-005
type: source
title: Robotelos target architecture, deployment charts and binaries (2026-12-08)
status: ingested
created: 2026-12-08
updated: 2026-12-08
tags: [source]
source-type: document
origin: raw/ingested/robotelos-architecture-and-deployment-2026-12-08.md
captured: 2026-12-08
sha256: 12eb8c7be0d5c2e3e1d7b313f7443d7748b87402aadacc368b702bfce9b986ba
ingested-pages: ["[[BB-010-resource-management]]", "[[BB-011-release-compiler]]", "[[BB-012-rollouts-and-environments]]", "[[BB-013-fleet-sync]]", "[[BB-014-release-store]]", "[[BB-015-gateway-role]]", "[[BB-016-engine-role]]", "[[BB-017-execution-providers]]", "[[BB-018-goal-manager]]", "[[BB-019-task-planner]]", "[[BB-020-behavior-tree]]", "[[BB-021-semantic-capability-layer]]", "[[BB-022-react-step-executor]]", "[[RS-001-publish-and-roll-out-a-release]]", "[[RS-002-carry-out-a-goal-task-turn]]", "[[RS-003-recover-an-operation-after-a-crash]]", "[[RS-004-attach-a-second-client-to-a-running-conversation]]", "[[DN-001-kubernetes-cluster]]", "[[DN-002-identity-provider]]", "[[DN-003-secret-store]]", "[[DN-004-control-database]]", "[[DN-005-data-database]]", "[[DN-006-control-plane-pod]]", "[[DN-007-web-ui-pod]]", "[[DN-008-mcp-server-pod]]", "[[DN-009-fleet-agent-pod]]", "[[DN-010-operator-pod]]", "[[DN-011-gateway-pod]]", "[[DN-012-engine-pod]]", "[[CC-001-tenant-isolation-with-row-level-security]]", "[[CC-002-the-engine-is-the-credential-broker]]", "[[CC-003-durable-progress-through-the-operation-ledger]]", "[[CC-004-observability-without-payloads]]", "[[CC-005-one-operation-every-surface]]", "[[CC-006-run-time-configuration-from-the-pinned-release-r-dyn]]", "[[CC-007-verification-gates-and-fault-injection]]"]
---

# Robotelos target architecture, deployment charts and binaries (2026-12-08)

The robotelos target architecture (ROBOTELOS-AGENT-ARCHITECTURE.md), an observability excerpt, the Helm chart templates and the binaries under cmd/.

## Closing round
1. Return arrows in RS-002 without uses: edges → leave them as findings; they are replies, not dependencies.
2. Voice gateway has no Helm chart → add a deployment node once voice deployment is known.

## Decisions while grilling
- None yet.
