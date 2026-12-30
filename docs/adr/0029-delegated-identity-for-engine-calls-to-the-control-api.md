# ADR 0029: Delegated identity for engine calls to the Control API, and claim-based Control API tokens

> [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: decision 2 (no refresh token is stored) does not hold for a member's own connection to a third party, whose token is kept in the fleet store. Nothing changes for calls to the Control API.

- **Status:** Accepted. Approved by the project owner on 2026-11-22 as ADR-MA-009 (design first), with its follow-up decisions of the same day. Recorded as a numbered ADR on 2026-11-25 without a change of content.
- **Implemented:** partly. See "Implemented and open". Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-22 (decisions); 2026-11-25 (this record)
- **Scope:** With which identity a durable run acts when the engine calls the Robotelos Control API for a person (agent authoring), and how the Control API authorizes a caller from a verified token. Not user credentials for third-party MCP servers (ADR 0025).
- **Depends on:** ADR 0002 (the engine is the Broker), ADR 0005 and ADR 0016 (keys), ADR 0007 (identity; Robotelos stores no credentials), ADR 0012 (Control API).
- **Carries:** ADR-MA-009. The full original text, the earlier version's evidence and the dated implementation notes stay in the history section of [`ROBOTELOS-AGENT-ADRS.md`](../architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md); code and one applied migration cite the id `ADR-MA-009`, which remains valid as an alias of this ADR.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/internal/domain/delegation/` (`delegation.go`, `keyfile.go`), `runtime/controlplane/internal/apiaccess/apiaccess.go`, `runtime/internal/controlplane/scopes/scopes.go`, `runtime/controlplane/internal/signingkeys/` (and `openbao/`), `runtime/controlplane/internal/server/native.go` (`ROBOTELOS_API_DELEGATION_PUBLIC_KEY`, `ROBOTELOS_API_DELEGATION_KEYS_FILE`), `runtime/dataplane/engine_role.go` (`ROBOTELOS_ENGINE_CONTROLAPI_ADDR`), `runtime/dataplane/capabilities/agentauthoring/provider.go` (`Connect`, `UserIDOf`), `db/control/migrations/20261122180000_claimed_role.sql`, `api/proto/robotelos/controlplane/v1/accounts.proto` (`IssueApiToken`). The proofs named below are rows of `ROBOTELOS-AGENT-PROGRESS.md`; they were not re-run.

## In short

**Problem.** A run outlives the session that started it. Acting with the user's session token would either stop legitimate work or let work continue with authority the person no longer has.

**Options.**

- Reuse the reconnecting client's token
- Store the user's token or refresh token
- An unbounded execution identity
- The identity provider's impersonation
- A delegated identity checked again at use

**Decision.** A durable run never treats an earlier session as a permanent grant. The engine calls the Control API with a delegated identity scoped to the actor, account and grant, which the authorization boundary checks again at each use.

## Context

A run outlives the session that started it. If the engine acted with the starting user's session token, a reconnect, an expiry or a revoked membership would either stop legitimate work or let work continue with authority the person no longer has. The earlier version solved the second case with a privileged service client, so that scoping happened in code and not in the database.

## Decision

1. **Constraint.** A durable execution does not treat a prior user session or authorization decision as a permanent grant. Dispatch is scoped to the durable actor and account and to a grant that the authorization boundary can check again at use.

2. **No stored user credential.** A user token is per request and never persisted. Robotelos stores no password and no refresh token.

3. **A signed delegation assertion per attempt.** For a call to the Control API the engine signs a short-lived assertion with its own key: account, subject, run, operation key, allowed method, a unique id and an expiry. The Control API verifies it against the engine's registered public key, authenticates the request as that subject and enforces the method allow-list. The subject's current permissions are evaluated by the same row level security as a direct call, so the engine never has more than the subject has, and the database always sees the caller. There is no fallback to another credential.

4. **Revocation and reconnect.** A reconnect of the same user needs nothing, because nothing depends on the session. A revoked subject makes the next attempt a permission failure, reported as not applied, and the run pauses with a visible reason. A refusal on an attempt after the first is `UNKNOWN`, because an earlier attempt may have committed. An attempt already dispatched stays reconcilable only through evidence the subject may still read.

5. **The subject is the control-plane user id carried in the conversation token** (participant id `par_` plus user id). There is no mapping table. A subject of another form names no user and is refused, never guessed.

6. **Scopes are a registry with default deny.** A scope names the RPCs it covers. Delegation may sign only the scopes registered as delegable; a delegation for `CreateAgent` is bound to the command id it was signed for.

7. **Engine keys are registered per engine, with the accounts each may act in.** A delegation must name a registered key, be signed by it and be for one of its accounts.

8. **Run ownership.** A run acts with the authority of the person who started it, so only that person's approval, change or stop is taken for it. An answer to a question starts a new run whose subject is the answerer.

9. **The Control API accepts its own token type.** Audience `robotelos-api`, signed by the control plane's key, carrying subject, account, role and scope, short-lived, issued only to a caller with an identity provider's token (a claimed token cannot issue another). The conversation token is not accepted by the Control API and the API token is not accepted by the gateway. The database uses the claimed role for the claimed account, otherwise the membership lookup. Interactive calls trust the claim until the token expires; delegated effects of a durable run are checked live against the database.

## Alternatives considered

From ADR-MA-009, each with its reason there:
- **Reuse the reconnecting client's token.** Rejected: the run would depend on a session.
- **Persist the original user token or a refresh token.** Rejected: Robotelos stores no credentials (ADR 0007).
- **An unbounded execution identity.** Rejected: it is a permanent grant, against decision 1.
- **The identity provider's impersonation.** Not chosen: it needs a preview feature and ties every effect to the identity provider's availability. It remains open as an option for customers who forbid a second signer.
- **A privileged service client as fallback (the earlier version behaviour).** Rejected: scoping happens in code, not in the database.
- **A membership version in the claim for delegated effects.** Proposed, then withdrawn on 2026-11-22: the Control API already evaluates current membership in its own transaction. Deferred until the Control API trusts claims for more than interactive calls.

## Consequences

- The engine holds a signing key, and the Control API a registry of engine keys. A compromised engine key can act only as subjects of its registered accounts, only for the delegable methods, and only with the permissions each subject currently has.
- A role change shows for interactive Control API calls after the token lifetime (about five minutes); for delegated calls at once.
- The database cannot itself tell a forged claimed-role setting from a real one; the guarantee is that no path leads from a request field to that setting, which is a property of the server code and is tested there.
- Every new RPC that an agent should call for a person needs a scope and an explicit entry in the delegable set.

## Implemented and open

Implemented, with the ledger proofs that ADR-MA-009 names: the Ed25519 assertion with method allow-list and account binding (`delegation`; proofs P10, P11, I04, I05); the subject from the conversation token (P12, I06, I07); the scope registry and the delegable set; signing keys with a published key set, a PEM file backend and an OpenBao Transit backend (P15, I11); the API token, its issue endpoint and its use by the CLI and the MCP server (P16, I12); the claimed role in the permission functions (migration `20261122180000_claimed_role.sql`; I13); the engine role's configuration and the authoring capability (P14, I09, I10); several engine keys per account; run ownership.

Open (from ADR-MA-009, unchanged):
1. Provisioning and rotation of the engine's signing key; a key-management backend for it (it is a PEM file); the AWS KMS provider.
2. Whether identity-provider impersonation is an acceptable alternative for customers who forbid a second signer (point c).
3. One scope per RPC for the whole API; scopes on conversation tokens; a shared verifier for the gateway and the Control API; sender-constrained tokens.
4. Mapping the same claims from the customer's identity provider.
5. The interactive path for `forwardUserToken` MCP servers: ADR 0025.

## Verification

The test gate of ADR-MA-009 stands: with real authorization boundaries, a same-user reconnect resumes only authorized work; a revoked membership or grant blocks every new effect and the disclosure of receipt data; cross-account access stays denied; in-flight effects stay reconcilable from evidence; an assertion for another method, another account or an expired id is refused, and a replayed id does nothing beyond the idempotent command. The proofs listed above cover it for agent authoring; scenarios L, O and J of `ROBOTELOS-AGENT-E2E-SCENARIOS.md` are the end-to-end form.
