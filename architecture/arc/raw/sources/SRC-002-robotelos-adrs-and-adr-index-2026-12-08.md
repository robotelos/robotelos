---
id: SRC-002
type: source
title: Robotelos ADRs and ADR index (2026-12-08)
status: ingested
created: 2026-12-08
updated: 2026-12-08
tags: [source]
source-type: document
origin: raw/ingested/robotelos-adrs-2026-12-08.md
captured: 2026-12-08
sha256: 3d19df1398ce7cda939307afe52ac0d057d017086b6af6a468c128e87f877405
ingested-pages: ["[[DR-001-runtime-harness-execution-hosts-and-durability]]", "[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]", "[[DR-003-scale-out-with-table-partitioning-read-replicas-and-citus]]", "[[DR-004-retention-erasure-and-gdpr]]", "[[DR-005-secrets-and-credential-encryption-on-aws]]", "[[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]", "[[DR-007-web-architecture-and-identity]]", "[[DR-008-license-strategy]]", "[[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]]", "[[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]", "[[DR-011-two-servers-the-control-plane-and-the-data-plane]]", "[[DR-012-next-js-web-application-with-go-control-api]]", "[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]", "[[DR-014-shared-runtime-pools-no-workload-per-agent]]", "[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]", "[[DR-016-openbao-as-a-portable-secrets-and-key-backend]]", "[[DR-017-control-plane-background-work-stays-on-postgresql-rows-no-ri]]", "[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]", "[[DR-019-capabilities-as-control-plane-resources-and-the-release-capa]]", "[[DR-020-personal-profile-avatars]]", "[[DR-021-self-service-delete-personal-account]]", "[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]]", "[[DR-024-execution-providers-sandboxes-and-webassembly]]", "[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]", "[[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]", "[[DR-027-delegated-credentials-for-mcp-servers-broker]]", "[[DR-028-persistence-of-task-and-effect-derived-from-the-plan-and-the]]", "[[DR-029-typed-ports-derivation-and-progressive-disclosure]]", "[[DR-030-measurement-and-the-small-model-benchmark-protocol]]", "[[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]]", "[[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]", "[[DR-033-version-retention-unused-old-versions-are-purged-by-a-housek]]", "[[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]]", "[[DR-035-monorepo-application-and-module-boundaries]]", "[[DR-036-the-robotelos-assistant-starts-as-a-react-agent]]", "[[DR-037-fleet-agent-and-kubernetes-operator-ownership]]", "[[DR-038-provided-agents-one-account-s-agent-offered-to-every-account]]", "[[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]", "[[DR-040-party-access-to-agents]]", "[[DR-041-release-versioning-and-publishing]]", "[[DR-042-voice-barge-in-heard-state-v3b-and-turn-detection-v3c]]", "[[DR-043-web-console-distribution-next-js-server-static-export-or-go]]", "[[DR-044-test-call-audio-is-recorded-only-at-the-simulated-caller-and]]", "[[SOL-001-durable-engine-with-separate-planes-on-postgresql]]", "[[BB-001-control-plane]]", "[[BB-002-data-plane]]", "[[BB-003-harness]]", "[[BB-004-fleet-agent]]", "[[BB-005-kubernetes-operator]]", "[[BB-006-web-ui]]", "[[BB-007-cli]]", "[[BB-008-mcp-server]]"]
---

# Robotelos ADRs and ADR index (2026-12-08)

The 44 files of `docs/adr/` on robotelos main and the ADR table of `docs/README.md`, concatenated; each ADR is mirrored as one decision record.

## Closing round
1. Duplicate ADR numbers 0019, 0020, 0033, 0034: renumber? → No; a test now rejects new duplicates (robotelos PR 274, TestEveryADRNumberIsUsedOnce).
2. ADRs that fail the decision test (0019 avatars, 0020 account deletion, 0040 test-call audio): keep as decision records? → Yes, the wiki mirrors robotelos.
3. MCP server block without an ADR? → Leave it, marked as an assumption.

## Decisions while grilling
- Every ADR is mirrored as a slim decision record that links the ADR instead of restating it (`custom/conventions.md`).
