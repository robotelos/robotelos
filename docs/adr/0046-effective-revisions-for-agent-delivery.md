# ADR 0046: Effective revisions for agent delivery

- **Status:** Proposed. Review for [issue #450](https://github.com/robotelos/robotelos/issues/450).
- **Implemented:** no. Reviewed against Robotelos main at `7c6e2c7b72e4`.
- **Date:** 2026-12-12

## Context

The owner selected one logical AgentRollout for agent, endpoint and credential changes. Today a rollout pins MCP connections per generation and slot. The deploy service compares release IDs to decide whether to prepare a candidate and whether a previous version is eligible for rollback. It resolves current binding versions when writing a new generation. Consequently a binding-only change cannot be staged alongside the same artifact, and a canary step or rollback can pick up a newer binding than the one tested. Fleet reports and evaluations use artifact identities, so they cannot prove which effective configuration was observed or evaluated. [Source issue](https://github.com/robotelos/robotelos/issues/450) · [Requirements and strategy](https://github.com/robotelos/robotelos-arc/pull/7)

## Decision proposed for acceptance

1. Preserve the environment-independent **AgentRelease** and its artifact digest. An **effective revision** is an immutable, account/agent/environment-scoped record of that artifact plus the exact applicable configuration lock. Its versioned canonical lock includes the compiled dependency pins by artifact reference and every separately resolved choice required at runtime, including binding versions, logical credential version IDs and compatibility constraints where applicable. Hash that lock and deduplicate within its scope. Keep generation, weights, evidence, current availability and change causes outside the lock. Publish causal events separately, including when a previously seen lock becomes applicable again.
2. Maintain declared selectors and immutable locked edges as separate records. A dependency write commits a durable signal with its state. Reconciliation resolves consistent current state against the desired target and prepares an effective candidate or records a blocker. An explicit fixed selector stays fixed. Candidate preparation leaves serving slots and any candidate under evaluation in place. Select an exact prepared revision with the existing AgentRollout and generation preconditions.
3. Distribute the complete stable/candidate locks over fleet pull. Record the observed effective identity for each applicable slot. Retain the existing conversation-based cohort selection and preserve the persisted conversation selection across clients and subsequent executions of that conversation. Record the selected effective revision for an admitted execution before effects and use it on resume, regardless of later rollout generations. Promotion, abort and rollback change future admission. An unresolved historical pin requires explicit operator recovery. Runtime must not infer one from current state.
4. Require destination readiness and stage-specific evidence. Authorize canary entry before sampling live traffic. Bind final approval and observed evidence to the exact destination candidate, applicable rollout step/generation, policy revision and observation scope. Readiness reports must come from the entitled fleet set. Manual and automatic transitions share admissibility checks. A rollback uses a retained and currently admissible stable revision. A blocked rollback leaves an explicit operator decision rather than choosing an unverified target.
5. Keep credential values in the fleet engine trust zone. Logical credential updates use this delivery path. Routine refresh and key rewrap preserve identity while the authorized logical binding stays the same. Revocation overrides every pin and runs independently. Define fleet-local authorization freshness and connected propagation before credential-backed serving is enabled. Normal deletion requires reference safety across planes. Leases, watermarks or other retention coordination must fail closed on unknown fleet state. Emergency revocation and mandatory erasure take precedence.
6. Extend the existing Go Control Plane worker and rollout state machine. Physical runtime pool delivery remains independent. The implementation uses PostgreSQL, the Control API and the existing fleet protocol.

## Alternatives considered

| Option | Consequence |
|---|---|
| Put environment-specific dependencies in the artifact digest | Loses the identity of the artifact promoted across environments. |
| Use rollout generation and slot as configuration identity | Recreates configuration identities on weight changes and leaves execution pins tied to prunable rollout history. |
| Roll out connections or credentials independently | Permits combinations of artifacts, endpoints and credentials outside the configuration under evaluation. |

## Existing decisions and adoption

On acceptance, supersede the independent rollout direction in [ADR 0032](0032-connection-rollout-and-versioned-credentials.md) and amend [ADR 0013](0013-separate-control-plane-and-data-plane-databases.md), [ADR 0018](0018-agent-rollouts-and-promotions-as-desired-state-resources.md) and the [secrets design](../architecture/design-secrets.md). Resolve the prior credential retention cap against actual serving, execution and rollback references before enabling deletion. Keep prior decisions and measured results as dated history. See the [product invariants](../PRD.md) and [engine progression and Operation ledger](0002-engine-owned-progression-and-operation-ledger.md). The [implementation plan](../architecture/dependency-aware-agent-delivery-plan.md) records the source review, migration and verification.
