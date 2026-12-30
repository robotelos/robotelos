# ADR 0025: Delegated credentials for MCP servers (broker)

> [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) amends this: decision 1 does not hold for a person's own connection, whose token is kept in the fleet; open points 1, 2 and 4 are answered for that case. Decision 2 (fail closed) stays until ADR 0060 decision 9 is built.

- **Status:** Proposed, 2026-11-25. Open. Two parts are already decided and are stated as such: the constraint (no stored user credential, ADR-MA-009, approved 2026-11-22) and the behaviour of round one (fail closed, the project owner's answer Q7 of 2026-11-25). The broker itself is not designed and nothing here is agreed beyond those two.
- **Implemented:** no. Checked against the code on 2026-11-25 (read, not run).
- **See also:** [ADR 0060](0060-personal-connections-and-the-credential-broker.md) (Accepted, 2026-12-30) designs the broker for personal connections.
- **Date:** 2026-11-25
- **Scope:** How a tool call of a durable run reaches an MCP server that expects the **user's** identity (`forwardUserToken`), when the user's session may be over. Not servers with their own credential (ADR 0024), not the engine's calls to the Robotelos Control API (ADR 0029).
- **Depends on:** ADR 0002 (the engine is the Broker), ADR 0007 (Robotelos stores no credentials), ADR 0024, ADR 0029.
- **Evidence:** `runtime/controlplane/releases/compile.go` (the release carries `forwardUserToken` per server; read 2026-11-25); `REACT-STRATEGY-PLAN.md` Q7 and section 3.10; `ROBOTELOS-AGENT-ADRS.md`, ADR-MA-009 decision constraint, earlier version evidence and proposal point 2. The statements about the earlier version are from that evidence section (pinned commit `60cbe6829`), not re-read here.

## In short

**Problem.** Some MCP servers expect the caller's own token, so their data access is scoped to that person. Work that outlives the request has no valid caller token.

**Options.**

- Forward the live caller token
- Store the user's refresh token
- Token exchange or a broker

**Decision.** Robotelos stores no user credential. In the first round, a call to such a server fails closed with the reason `needs_live_session`, and the model continues without it. The source of a delegated credential is decided later.

## Context

An MCP server can be registered with `forwardUserToken`: it expects the caller's own token, so that its data access is scoped to that person. In the earlier version an interactive turn builds an MCP client with the caller's token for such a server, never caches it and closes it with the turn. For work that outlives the request, the short-lived request token is invalid there by design; a `forwardUserToken` tool is not replayable unless its binding declares a durable credential source (`static_server`, `oauth_refresh`, `credential_ref` or `broker_ref`).

In Robotelos a run is durable from the start: the gateway accepts the turn, and the engine performs the tool calls later, possibly after a restart, possibly after the person has gone. The engine never receives the caller's token.

ADR-MA-009 sets the constraint: "A durable execution may not treat a prior user session or authorization decision as a permanent Broker grant", and its proposal keeps the earlier version rule that "a user token is per request and never persisted. Robotelos stores no password or refresh token."

Two texts disagree on what happens when no credential is available. ADR-MA-009 proposal point 2: the step "opens a durable obligation asking the user to continue from a live session (`PENDING`, never a silent failure)". The ReAct plan (Q7, 3.10): the call is settled as `FAILED(needs_live_session)`, the server is never called, and the model continues.

## Decision

Decided:

1. **No stored user credential.** A user's token, password or refresh token is never persisted by Robotelos, in any table, release, connection row or snapshot.
2. **Round one fails closed.** A tool of a server with `forwardUserToken` is settled as `FAILED` with the reason code `needs_live_session`; the server is never called; the model is told and continues. Servers with their own credential run (ADR 0024).

Proposed, not decided:

3. **A broker in the engine obtains, per call, a credential that stands for the user, from a source the server's connection declares.** The credential is short-lived, bound to the account, the subject, the run and the Operation, and is requested at dispatch, so a revoked membership or grant blocks the next call.
4. **When no source can issue one, the step opens a durable obligation** asking the person to continue from a live session, as ADR-MA-009 proposed. Decision 2 remains the behaviour until the obligation is built.

## Alternatives considered

None of these is chosen. Each is a candidate source for decision 3; what is known about each is stated, and nothing was tested.

- **Forward the live caller token during the turn (the earlier version interactive path).** It needs the token to reach the place that makes the call. In Robotelos that place is the engine, which runs after the turn and does not receive the token. It would also not cover a call after a restart or after the session ended.
- **Persist the user's token or a refresh token.** Rejected in ADR-MA-009 and by ADR 0007: Robotelos stores no credentials.
- **A per-binding server credential (`credential_ref`).** Built as the target of ADR 0024 for servers with their own credential. It is not the user's identity: the server cannot scope data to the person. It answers a different requirement.
- **Token exchange at the identity provider at dispatch** (the engine presents its own identity and the subject, and receives a short-lived token for the user and the server's audience). It keeps decision 1. It ties every such tool call to the identity provider's availability and needs a provider that supports the exchange for a user who is not present; ADR-MA-009 notes that the identity provider's impersonation "needs a preview feature". Not verified against Keycloak here.
- **A Robotelos-signed delegation assertion, as for the Control API (ADR 0029).** It works where the server trusts Robotelos's key. A customer's MCP server would have to verify a Robotelos assertion, which is a requirement on the customer.
- **A privileged service client as fallback** (what the earlier version does when no user-scoped client can be built). Rejected in ADR-MA-009: scoping then happens in code and not in the server's own access control, and the earlier version evidence records tables that were readable that way before a guard was added.

## Consequences

- Until a broker exists, an agent whose tools need the user's identity cannot use them in a `react` run. The failure is explicit and visible to the model and in the ledger, never an empty success.
- Decision 4 changes the meaning of such a step from "failed, the model goes on" to "waiting for a person". The two must not both be active for one call; the switch is a behaviour change with its own tests.
- A broker makes the engine a client of an identity provider or a signer of assertions for third parties; either is a security-relevant path that needs the review ADR-MA-009 received.

## Verification

- For decision 2 (to build with the ReAct plan, slice of section 3.10): a scenario in which a tool of a `forwardUserToken` server is requested: the Operation is `FAILED`, attempt 0, error `needs_live_session`, the MCP mock counts zero calls, and the next model request holds that result.
- For decision 1: the existing rule that connection rows hold references only (ADR 0024), and a scan test that no token value appears in a ledger row, a span or a log.
- For decisions 3 and 4, when designed: the test gate of ADR-MA-009 applies ("a same-user reconnect resumes only authorized work; revoked membership or grants block every new effect; cross-account access remains denied; in-flight effects stay reconcilable from evidence").

## Open points

1. Which source the broker uses first. OPEN QUESTION; recommendation: decide after one target customer server is named, because the choice between token exchange and a Robotelos-signed assertion depends on what that server can verify.
2. Whether the durable obligation of decision 4 replaces `needs_live_session` or follows it (the model is told first, then the person is asked).
3. Expiry and revocation propagation of a brokered credential, and the behaviour of a call that is already dispatched or `UNKNOWN` when the grant is revoked (ADR-MA-009 "choice to make").
4. Whether the `goal_task` strategy needs the same broker for a capability implemented by an MCP tool (ADR 0019 stage 2). Under ADR 0020 that is a separate decision of the goal path.
