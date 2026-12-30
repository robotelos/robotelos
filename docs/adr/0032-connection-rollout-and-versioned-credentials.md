# ADR 0032: MCP connection changes roll out on the connection, with versioned credentials

- **Status:** Accepted as direction, 2026-11-26 (owner decision D5 of that day). The design is open and needs its own document.
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-26
- **Scope:** How a changed URL or credential of an MCP server connection reaches an environment.
- **Depends on:** ADR 0014, 0015, 0018, 0024. Related: ADR 0025 (Proposed).

## In short

**Problem.** Re-applying an agent rollout after an MCP connection changed created no new generation, so a new URL or credential never reached the environment.

**Decision.** Changed on 2026-12-13: a new URL or credential reaches an environment through the rollout of the agent, which names the version of the connection. Credentials are versioned, and a compromised version can be revoked at once, without any rollout. Tool changes still go through a new server version and an agent rollout.

## Context

An agent rollout generation pins, per MCP server of the release, the binding version of its environment. Applying the same rollout again after a binding change creates no generation, so the new address does not reach the environment (open point DO3 of the [authoring contract](../architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md), section 5.5).

## Decision

1. A change of URL or credential gets its **own gradual rollout on the connection**, not through agent rollouts.
2. Credentials are versioned.
3. Tool changes are not part of it: they still go through a new server version and an agent rollout.

This supersedes DO3. DO4 was decided on 2026-11-26: creating a server still requires a binding.

## What the design must handle

- Immediate revocation of a compromised credential, which cannot wait for a gradual rollout.
- OAuth token refresh. Proposed, not decided by the owner: a refresh is **not** a new credential version.
- Calls whose outcome is `UNKNOWN` while the connection changes (ADR 0002).
- The default binding "all".
- Purge of old credential versions: stricter than ADR 0031 (early delete, at most one kept for rollback; owner decision of 2026-11-26).
- Constraint, the binding pins of the [PRD](../PRD.md) (section 3, item 4): agent definitions and releases are immutable, and executions pin their definition, policy, environment, model/capability bindings and engine compatibility revision. Also its control-plane rule: a rollback changes future admission and does not mutate already pinned executions.

Everything else is open: the resource, its steps and health signals, rollback, surfaces (CLI, MCP tools and web UI must offer the same), and the migration from the pin in `agent_rollout_connections`.

## Consequences

- Until the design is accepted, the `McpServer` and `McpServerBinding` kinds are blocked (MA-DECL-06); the design story is MA-DECL-31.

## Safe subset of apply before this design is built (2026-12-06)

The owner decided on 2026-12-06 to build `McpServer` through `robotelos apply -f` (issue #190) before this design exists, on one condition: apply never changes how an existing connection is reached.

- Apply may: create a server with its bindings (specific environments first, `all` last); apply `title` and `description`; add a binding in an environment that has none, when no `all` binding would be shadowed; report a binding with the same URL as unchanged.
- Apply may not: change a binding URL, `transport`, `authType`, `authConfig` or `forwardUserToken` of an existing server (refused before any write, naming the field and both values); add `dev`, `stg` or `prod` to a server that has an `all` binding (that environment would switch at once to a binding with no credential); delete or prune bindings; carry a credential or `secret_ref`. These stay with `mcp-server update`, `mcp-server binding create`, `mcp-server binding update`, `set-credential`, `credential-link` and `remove-credential` until this design is accepted and built.
- Known limit: a `binding create all` by someone else between apply's read and write cannot be closed client-side.
- The kind `McpServerBinding` as a file stays blocked (MA-DECL-06) until this design is built.
- Source: the issue and its plan check; not a test run for this document.

## Secrets today, as reported on 2026-12-06

Reported by the Kubernetes Setup session (fleet secrets work), not verified against a live cluster or read by the author of this section.

- On `main` there is no value store: tables hold only an opaque `secret_ref` (`secret://<kind>/<id>`, enforced by CHECK constraints in `db/control/migrations`). Nothing resolves a `secret_ref` to a value yet.
- Target (`docs/architecture/design-secrets.md`, not on `main`): encrypted, immutable versions in the fleet's data database; only the engine role reads them; only the intake role writes them; the control plane never sees a value. The value reaches the fleet through a short-lived signed grant that the control plane issues and the client presents to the fleet's intake.
- Consequences for apply: a file never carries a value or a `secret_ref`; `set-credential` stays a command and later fetches a grant. Rotation and the run-time switch to a new version belong to this design and are not built. A future `McpServerBinding` file would carry only the URL and the reference, and stays blocked with it (decision of 2026-12-06: keep it unbuilt).

## Verification

None: nothing is designed in detail or built.

## Amendment (2026-12-09, slice 3b; drafted for owner review)

Not accepted; the decision above is unchanged until the owner accepts this text. What slice 3b (robotelos/robotelos#193) built for "Immediate revocation of a compromised credential, which cannot wait for a gradual rollout", read against the code on 2026-12-09:

- A version of a fleet secret can be revoked at once, without any rollout: the revocation is written in the control plane and reaches every fleet holding the version with its next snapshot (`docs/architecture/design-secrets.md`, section 4a). It does not wait for, and does not change, any agent or connection rollout.
- Revoking is allowed for any version, also one that a rollout would pin; it is the emergency stop and fails closed. Nothing is deleted: the version's row and ciphertext stay.
- Not built: the rollout of credentials itself (design slice 3c), the run-time switch to a new version, and MCP and UI parity for revoke (follow-up issue). The "Verification" line above still holds for the rollout design.

## Amendment (2026-12-13, issue #448; owner decision 2026-12-12)

Decision 1 is amended: a change of URL or credential reference reaches an environment through the agent rollout, not through a rollout of its own on the connection. The rollout names the binding version (`AgentRollout.spec.connections`); a differing version makes one new generation of the same release (ADR 0018, amendment of 2026-12-13). Built for dev and staging with the immediate strategy only; production approval is step two of #448. The wider connection-rollout design (canary per credential, automatic fallback) stays open, and secret versions stay with #333.
