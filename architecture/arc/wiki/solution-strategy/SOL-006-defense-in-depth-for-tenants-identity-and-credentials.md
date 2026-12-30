---
id: SOL-006
type: solution-strategy
title: Defense in depth for tenants, identity and credentials
status: draft
created: 2026-12-08
updated: 2026-12-12
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]","[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]","[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [solution-strategy]
drivers: ["[[QR-003-tenant-isolation]]", "[[QR-004-the-model-cannot-grant-authority]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
decisions: ["[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]", "[[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]]", "[[DR-016-openbao-as-a-portable-secrets-and-key-backend]]", "[[DR-005-secrets-and-credential-encryption-on-aws]]", "[[DR-027-delegated-credentials-for-mcp-servers-broker]]", "[[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]", "[[DR-040-party-access-to-agents]]"]
state: current
superseded-by:
---

# Defense in depth for tenants, identity and credentials

> follows [[arc42]] (section 4)

**In short.** Tenants are kept apart on three layers, so one mistake can't leak data: the authenticated request, explicit account checks in queries, and row-level security in the database. Credentials are only ever decrypted inside the engine for one call, and a run gets only the narrow rights it needs.

## Strategy

- Tenant isolation on three layers: authenticated context, explicit account predicates, forced row-level security with separate database roles ([[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]).
- The engine is the only holder of credentials and calls the Control API with a short-lived delegation assertion per attempt ([[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]]).
- Secrets behind a portable backend (OpenBao proposed, AWS as one deployment option), resolved on every call ([[DR-016-openbao-as-a-portable-secrets-and-key-backend]], [[DR-005-secrets-and-credential-encryption-on-aws]]).
- Authorization extends the native model with [[DT-027-grant|task grants]] instead of a relationship store; party access through token exchange and audiences ([[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]], [[DR-040-party-access-to-agents]]).
- Delegated user credentials for MCP servers through a [[DT-029-broker|broker]] is still open ([[DR-027-delegated-credentials-for-mcp-servers-broker]]).

For the proposed shared-runtime and on-demand sandbox refinement, see [[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]. It extends this strategy without claiming that the proposed authorization mechanisms are already implemented.
