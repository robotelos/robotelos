# ADR 0023: Agent visibility, addressing and tenant isolation on the data plane

- **Status:** Accepted, 2026-11-25. The project owner's answer Q10, the binding answer to design note D1 and requirement R-DYN of `REACT-STRATEGY-PLAN.md` (sections 1, 1a and 4), and consolidation decision O3 on the visibility default, all of 2026-11-25. **Amended in the fix round of 2026-11-25:** O3-fix (personal agents, decision 8) and the owner's ruling that serving `goal_task` releases through the directory is required (decision 3).
- **Implemented:** partly. The release store, row level security on it and the owner-only rule (`AllowedPrincipal`) are built. The agent directory, the visibility field outside the control database and the run-time resolution in the gateway are not. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Amended by:** [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (2026-12-28), for assistant conversations: the pinned release can move at the next turn (decision 1).
- **Scope:** How a client names the agent it talks to, which agents a client may reach, where the data plane learns which agents exist, and what must never be read from process configuration. Not the rollout that decides which release of an agent serves a conversation (ADR 0018), not sub-agent calls.
- **Depends on:** ADR 0011 (two servers), ADR 0013 (release store, admission reads local data), ADR 0015 (fleet sync), ADR 0018 (rollouts, canary, the per-conversation pin).
- **Evidence:** read on 2026-11-25, nothing executed: `db/control/migrations/20261117100001_control_plane_resources.sql` (`agents.visibility`, `agent_versions.visibility`), `fleet/types.go` (`Item.AllowedPrincipal`), `releasestore/releasestore.go`, `db/data/migrations/20261118090000_release_store.sql` and `20261119180000_serving_allowed_subject.sql`, `runtime/dataplane/internal/configprovider/provider.go`, `runtime/dataplane/gateway/agents.go`, `runtime/dataplane/gateway/config.go`, `protocol/server/server.go` (`Config.Agents`, the `agents` map). The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The gateway served one fixed agent chosen by an environment variable, and an agent deployed through the control plane never reached it. Visibility and tenant isolation of agents on the data plane were undefined.

**Options.**

- Register every active agent in the gateway at start
- Keep the default visibility `internal`
- Read everything per agent at run time from the release store

**Decision.** A rollout never needs a redeployment of the gateway or the engine (requirement R-DYN): everything that varies per agent is read at run time from the data plane's release store. An agent of another account is reported as unknown, never as forbidden.

## Context

The gateway serves a fixed agent (VERIFIED): `gateway.agents` returns one `server.AgentSpec`, either the goal agent under the id `concierge` or the mock, chosen by `ROBOTELOS_GATEWAY_AGENT`; `protocol/server` keeps the specs in a map built at start. An agent deployed through the control plane reaches the fleet's release store, and nothing in the gateway reads it: `configprovider` and the split router have no production caller.

The control database has had `agents.visibility` since the first resource migration: `text NOT NULL DEFAULT 'internal'` with the values `public` and `internal`. No Go code, proto field or fleet item reads or writes it. `agent_versions` has a second, unrelated `visibility` column with the default `private`, also unused.

One addressing rule is built: `fleet.Item.AllowedPrincipal` travels to `serving_releases.allowed_subject`, and `configprovider` admits a call to such a release only from that subject (the owner of a personal agent).

## Decision

1. **Requirement R-DYN: a rollout never needs a redeployment of the gateway or the engine.** Everything that varies per agent or per release is read at run time from the data plane's release store, never from process configuration, a registration at start or a compiled-in table. That covers the agent directory, tools, skills, settings, step limit, tool deadline, model name and parameters, connections, the strategy and the capability list. A new agent, a new release, a changed canary share or match, a promotion and a rollback take effect for **new** conversations without a restart; conversations already pinned keep their release. Process configuration holds only platform-wide limits and endpoints.

2. **What a process cannot do without new code is refused at admission** with a named reason and reported as `Blocked` through fleet sync: an unknown implementation type, a model provider that is not compiled in or configured, a release schema it does not know, a strategy it cannot run. It is never discovered in the middle of a run.

3. **An agent directory resolves agents per request from the release store only.** `protocol/server` gets an optional directory beside its fixed list (TARGET; the proposal names `server.Config.Directory` with a question "is this agent known to this principal" asked when a conversation is created or an agent is added, and a non-blocking lookup of the agent's spec for the worker). The gateway implements it over the release store. It may cache only with invalidation on a pointer change and a bounded staleness. No list of agents is built at start. The directory serves agents of **both** strategies: serving `goal_task` releases through it is required, not optional (owner ruling of the fix round), because decision 1 binds every agent and `goal_task` is the only strategy that runs today. The fixed agent id of the gateway is not the target for either strategy.

4. **Tenant isolation comes from the caller's token.** The directory is asked for the principal's account, and the store is read as `robotelos_app`, bound to one account by row level security. An agent of another account is **unknown**, never forbidden: the answer does not reveal that it exists.

5. **A client names the agent it talks to, and not every principal may reach every agent.** A personal agent is reachable only by its owner (`AllowedPrincipal`, built). A team agent is reachable by the members of the account that the rollout's selector admits.

6. **Visibility has two values.** `public`: a client may address the agent. `internal`: the agent is usable only as a sub-agent and is never addressable by a client. The directory answers "known" only for a `public` agent with an active release in the environment, whose account matches the token and whose subject rule admits the principal.

7. **Visibility is a property of the deployed item, not of the release artifact.** Like `AllowedPrincipal` it travels Control API field, desired state, fleet item, serving row, admission. Changing it needs no new release and does not change a digest.

8. **Default and migration (O3, O3-fix).** New agents default to `internal`, and the field is explicit in the Control API and in the manifest. The migration that carries visibility to the data plane sets every existing agent with an active rollout to `public`, team agents and personal agents alike, so that **no deployed agent becomes unreachable**. A personal agent keeps its owner rule (`AllowedPrincipal`) unchanged: it is `public` and reachable by its owner only. Visibility and the subject rule are independent, and both must admit the caller. The unused `agent_versions.visibility` column is dropped or documented as unused.

## Alternatives considered

- **Register every active agent in the gateway at start.** Rejected in the owner's answer to D1: it is not dynamic; a new agent or a rollback would need a restart, which decision 1 forbids.
- **Keep the column default `internal` and apply the visibility rule literally.** Rejected (report B, deficiency A4): every existing agent would become unreachable for clients on the day the field reaches the data plane.
- **Visibility inside the release artifact.** Rejected: opening or closing an agent to clients would then need a new release and a rollout, and the same digest could not be promoted with a different visibility.
- **Answer "forbidden" for an agent of another account.** Rejected: it confirms that the id exists in another tenant.

## Consequences

- A public type of `protocol/server` changes (the optional directory). Embedders that pass a fixed list keep working.
- The gateway and the engine role read the release store in the database their application roles already connect to (the release tables are in that database), as `robotelos_app`, and each needs an environment name to read pointers for: `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_ENGINE_ENVIRONMENT`. Neither variable exists in the code yet.
- Staleness after a pointer change is bounded by the cache rule of decision 3; the bound is not chosen yet (open point 1). ADR 0013 decision 6 (staleness policy, revocation latency) is still unmeasured.
- A release that names a model provider the process did not configure is `Blocked` until per-request provider selection exists; the models layer opens one provider with one key per process today (`runtime/dataplane/models`).
- An `internal` agent is refused for a client. Sub-agent calls will read the same store without the visibility filter; they are not designed.

## Verification

- Built: `runtime/dataplane/internal/configprovider/provider_test.go` (admission, the owner-only rule), pgTAP `db/tests/data/release-store.test.sql` (the writer role can do nothing else; reads are bound to the account).
- To build (named in the ReAct plan, slices 14, 16a, 17, 18, 24): `TestAnAgentDeployedWhileTheGatewayRunsIsReachableWithoutARestart`, `TestAChangedCanaryShareAppliesToNewConversationsAndNotToPinnedOnes`, `TestARollbackAppliesWithoutARestart`, `TestAnAddedConnectionAndRotatedSecretAreUsedWithoutARestart`; a test that an agent of another account and an `internal` agent both answer as unknown to a client; a migration test that an existing team agent and an existing personal agent with an active rollout are both `public` afterwards, that the personal agent still admits its owner only, and that an agent without an active rollout and a new agent are `internal`; a test that a `goal_task` release deployed while the gateway runs is served through the directory without a restart.

## Open points

1. The staleness bound of the directory cache, and whether invalidation uses the existing serving notification (`db/data/migrations/20261118220000_serving_notify.sql`).
2. Whether a pinned sub-agent must itself be deployed in the environment, and how a sub-agent call is authorized (report B, deficiency A12). Decide before sub-agent calls are built.
3. ~~How a personal agent's visibility is set.~~ Answered by the owner (O3-fix): see decision 8.
4. Display-name addressing of platform resources inside a plan (owner decision O11) is a planner prototype and not part of this ADR.

Note (2026-12-17, robotelos/robotelos#677): the deviation from decision 3 that ADR 0013 recorded on 2026-11-29 (the gateway
read releases from a database of their own, beside its conversation database) is closed on the kind installation. The
gateway, the engine and the fleet agent share one data database, `robotelos_data`, with the engine chain and the data
chain, so the release store is in the database the gateway's application roles already connect to. The gateway keeps its
second setting (`ROBOTELOS_GATEWAY_DATA_URL` in the chart, `DataDatabaseURL` in the code); it now names the same database.
A data database with the data chain alone is refused at start (`runtime/dataplane/gateway/datapool.go`, `checkDataVersion`).
