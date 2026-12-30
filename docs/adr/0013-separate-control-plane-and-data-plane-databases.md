# ADR 0013: Separate control plane and data plane databases, with a compiled flat release

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-16 on the project owner's direction (split by workload; the data plane keeps a flat configuration of an agent). **Amended 2026-11-18:** distribution is by pull, by the fleet agent, not by push from a control plane role (decision 5); the decisions, consequences and alternatives below say so.
- **Implemented:** partly. Decisions 1, 3, 4, 5 and 9 are built for agents and releases; the conversation and engine tables are not in the data chain yet, and decisions 6 (staleness policy), 7 (account erasure as an event) and 8 are open or unverified. See "Amendments" at the end.
- **Date:** 2026-11-16
- **Scope:** Which PostgreSQL databases exist, who owns which tables, and how agent configuration travels from the control plane to the data plane. Not the engine's logic (ADR 0002), not the shape of the Control API (ADR 0012).
- **Depends on:** ADR 0011 (two servers), ADR 0012, ADR 0002, 0003, 0004 and 0005.
- **Evidence:** `db/README.md`, `db/migrations/*` on `main` and on `feat/goal-manager`, ADR 0011 (database roles per process role), ADR 0003 (colocation by `conversation_id`), and the earlier version's documents `runtime-control-plane-isolation-plan.md` and ADR-0060. Behaviour of Citus or RDS is not verified here.

## In short

**Problem.** Both servers used one database and one migration chain, although their workloads differ: the control plane has rare writes and strong consistency needs, the data plane has a high write rate and must scale out.

**Options.**

- One database, separated only by roles
- Control tables as reference tables in a Citus cluster
- Two logical databases

**Decision.** There are two logical databases, a control database and a data database, and no query or foreign key crosses between them. They may share one PostgreSQL instance in small installations. A publish compiles an agent into a flat, immutable release, which the fleet agent pulls into the data plane.

## Context

Today both servers use one database and one migration chain. ADR 0011 separates them by process and by PostgreSQL role (`robotelos_web` for the control plane `accounts` role; `robotelos_app`, `robotelos_worker`, `robotelos_engine` for the data plane). The control plane is about to gain agent definitions, immutable releases, environments, deployments and runtime-pool intents (see the hybrid control plane PRD).

The two sides have very different workloads:

| | Control plane | Data plane |
|---|---|---|
| Writes | rare: edits, publishes, promotions | constant: journal events, ledger, wakeups, turns |
| Reads | configuration, cacheable | hot path, per conversation |
| Scaling | one primary and a replica | partitioning, replicas, possibly Citus (ADR 0003) |
| Notification | few | `LISTEN/NOTIFY` per shard (ADR 0003 decision 6) |
| Retention | keep history and audit | short, per class; partition drops; erasure (ADR 0004) |
| If it is down | publishing and admin stop | users are disconnected |

ADR 0002 requires that the engine commits a decision, its Operations and wakeups in one transaction with the facts it read. That holds only for tables in one database, and ADR 0003 colocates them by `conversation_id`. The control plane tables are keyed by account and are not part of that atomic commit.

An agent definition is naturally a graph (agent, versions, prompts, skills, model, tools, each with versions). That form suits editing and validation. At run time the engine and harness need one self-contained document.

## Decision

1. **Two logical databases.** The **control database** holds the control plane's data. The **data database** holds the conversation journal, the engine and everything ADR 0003 colocates with it. No query or foreign key crosses between them. Both may run on one PostgreSQL instance in development and small installations, but the separation is enforced from the first migration.

2. **Ownership.**

   | Control database | Data database |
   |---|---|
   | accounts, memberships, invitations, sessions | conversations, journal, receipts, members, approvals |
   | agents, drafts, versions, dependency versions (prompts, skills, models, tools) | engine runs, Operation ledger, facts, goals, wakeups, turns |
   | environments, environment bindings | **compiled releases** (flat, immutable) |
   | deployments (desired), deployment history, promotions, approvals, evaluation results | **active release pointers** per (account, agent, environment) |
   | fleets and registrations, runtime pool intents | observed pool and fleet status as reported (a projection back to the control database is a separate path, see 8) |
   | control audit events, control outbox | retention classes and policy rows used by `retention` |

3. **No foreign key across the boundary; pin by value.** An engine run stores `release_id`, the release `digest` and the `schema_version` of the flat release. It holds no reference to a control database row. The release, in compiled form, is in the data database, so a run never needs the control database to continue, resume or replay.

4. **The flat release is the compiled artifact.** Publish (in the control plane) is the only operation that reads the normalized graph. It resolves every dependency, validates, canonicalizes and hashes, and produces one self-contained document. That document is both the immutable release and the data plane's runtime configuration.

   - **Who compiles:** the publish operation (control plane `releases` role), once. The fleet agent's activation adapter copies it verbatim; the deployment reconciler moves only the desired pointer. Nothing downstream recompiles.
   - It carries `schema_version`, the digest, the source version ID, and the IDs of every resolved dependency version (provenance).
   - It carries secret *references* only, never values (ADR 0005).
   - Anything that differs per environment (endpoints, credentials, quotas) is outside the digest, in the environment binding, so one digest can be promoted unchanged.
   - Large parts (long skills, documents) may be stored by digest in object storage, with a pointer in the document.
   - A data plane that does not understand the `schema_version` refuses the release; it never guesses.
   - The table is append-only, keyed `(account_id, release_id, digest)`, with row level security on `account_id`. Immutable, so the cache key never needs invalidation. Only the active pointer changes.

5. **Distribution is pull, by the fleet agent.** The fleet agent dials out to the coordinator (ADR 0011, 0015), receives the snapshot of what its fleet must serve, verifies each compiled release against its digest, and writes it into **its own fleet's data database** through its activation adapter (`releasestore.Writer`) with a dedicated login role, `robotelos_release_writer`. That role may insert releases and move pointers forward and nothing else; it cannot read conversations or touch engine tables. There is no control plane role that reads the outbox and pushes into data databases: the outbox feeds the reconciler, which advances each fleet's revision, and the fleet pulls from there.
   - Insert of a release is idempotent on `(account_id, release_id, digest)`. A different digest for an existing key is an error and an alert.
   - A pointer update carries a monotonic `generation` and is applied only if higher, by the table and not only by the code. A reordered or duplicated delivery is harmless.
   - **Why pull.** The control plane holds no credential and no route for any fleet's data database, and a fleet behind a firewall works with an outbound connection only. The same agent already carries the fleet's other desired state. The engine and the gateway still hold no control plane credential: the agent is a separate program.
   - **What it costs.** The agent holds a login to its data database, so a compromised agent can write releases there; the role's grants limit it to adding releases and moving pointers, a release must hash to its digest, and the pointer cannot move back. A fleet's data database is only as fresh as its agent's connection (decision 6).
   - **Push is the alternative, not built.** A control plane role that pushes would suit a data database that lives in the same network as the control plane and needs no agent. See the alternatives.

6. **Admission reads local data.** Starting a run reads the active pointer and the compiled release from the data database. If the pointer is stale, admission follows a policy per environment (serve last known release, or refuse). A revocation (disable, tenant offboarding) must be an explicit pointer state that the engine checks, and its propagation delay is a documented, measured limit. Control plane downtime does not stop running or new executions of already distributed releases.

7. **Identity without a foreign key.** Accounts live in the control database. The data database stores `account_id` on every row with row level security (`robotelos.account_id`), as today. The gateway trusts the JWT issued by the control plane `accounts` role and needs no account lookup. Account deletion and erasure (ADR 0004) is an explicit event processed by each database, not a cascade.

8. **Status flows back as data, not as a join.** The data plane reports what it observed (release loaded, pool capacity, errors) as events. The control plane stores them in its own status tables, keyed by the generation they refer to. Status never changes a desired spec.

9. **Two migration chains, two role sets.**
   - `db/control/migrations` and `db/data/migrations` (or equivalent), each with its own checksummed runner invocation, its own owner role and its own pgTAP suite. Both follow the existing rules in `db/README.md` (forward only, never edit an applied file, run twice safely).
   - The existing migrations are the data database. The control `accounts` tables on `feat/goal-manager` move to the control database.
   - Roles: `robotelos_web` and the new control roles (deployments, releases) belong to the control database. `robotelos_app`, `robotelos_worker`, `robotelos_engine`, `robotelos_retention` and the release writer role (`robotelos_release_writer`, used by the fleet agent) belong to the data database. Any new table with `account_id` needs a policy in either database; the pgTAP suite fails otherwise.

10. **Fleets.** A fleet that must run independently of a central data plane gets its own data database (its own conversations, engine and compiled releases). It receives releases through its fleet agent, which writes them into that database. A fleet that is only compute behind `ExecutionHost` does not need a data database of its own. Which one a fleet is, is decided in the fleet ADR; this ADR only makes the first option possible.

## Consequences

- The engine, the gateway and `retention` scale and are backed up independently of publishing and administration.
- "Control plane down" has a precise, testable meaning: new releases and edits are unavailable; existing releases keep running.
- The run to release link is a value check, not a constraint. A bug in the activation adapter can leave a pointer without a release, so the pointer write checks the release exists in the same transaction, and a reconciliation job compares both sides.
- Account lifecycle, quotas and policy that span both databases become explicit events with idempotency keys.
- More operations work: two databases to migrate, back up and monitor. On one instance in development this stays cheap.
- Publishing has a compile step with its own tests: same inputs give the same digest, and one golden document per `schema_version`.

## Alternatives considered

- **One database, split by roles only (today).** Simplest, and acceptable for a first slice. It couples the workloads, ties migrations together and prevents sharding the data plane without carrying the control tables. Not chosen as the target.
- **Control tables as reference tables in a Citus cluster.** Keeps foreign keys and one cluster, but couples control plane availability and upgrades to the data cluster and does not suit the fleet case. Revisit if the data database moves to Citus and the split is later judged too costly.
- **Push by a control plane distributor** (the first version of decision 5). A control plane role reads the outbox and writes into each data database. It needs a route and a credential into every data database, which is hard for fleets behind firewalls and gives the control plane the keys to every fleet's data. Not chosen. It may still suit a central data database next to the control plane, where no agent runs; that would be one more writer of the same tables with the same role and the same rules.
- **Resolve the graph at run time (the earlier version today).** Needs the control database on the hot path and a large first read. The compiled release removes both.

## Open questions and spikes

1. ~~Push by distributor, or pull by the data plane?~~ Settled 2026-11-18: pull by the fleet agent. Open: whether a central data database next to the control plane also gets a push writer, or an agent of its own.
2. Revocation latency target and the pointer state that expresses it.
3. Where large release parts live (database column, object store) and the size above which they move.
4. ~~Whether the control outbox and the release distributor are one role or two.~~ There is no distributor role: the reconciler consumes the outbox and the `fleets` role serves the coordinator.
5. Staleness policy defaults per environment.
6. Spike: write a compiled release and a pointer with `robotelos_engine`-independent roles, and prove with pgTAP that the writer role cannot read or write anything else. Done: `db/tests/data/release-store.test.sql`.
7. Spike: replay an execution on a data database restored from backup with the control database unavailable.
8. Migration of the `accounts` tables from the single chain into the control chain, without losing the checksum history on existing databases.

## Implementation note (2026-11-17), superseded in part by the note of 2026-11-18

The control plane proof of concept ([control-plane-poc.md](../architecture/control-plane-poc.md)) uses **one physical database**: the
control tables are in `db/migrations` beside the accounts tables, under the same row level security, with foreign keys only among
control tables and to `accounts`. No control table references the conversation or engine tables and none of them reads a control table,
so decision 1 (two logical databases) is not contradicted and the split stays a move of files and roles. Decisions 3 to 6 are not
implemented yet: there is no `compiled_releases` or `serving_releases` in a data database, and fleets receive compiled releases in their
snapshot (`fleetsync`), which carries the same pinned-by-digest guarantee. Distribution is by pull, as decision 5 now says (the note of 2026-11-18 below). The compile step (decision 4) is implemented as described, in `controlplane/releases`.

## Implementation note (2026-11-18): the data database exists

Decisions 3 to 6 are implemented for releases, as a proof of concept. `db/data/migrations/` is a chain of its own (pgTAP tests in
`db/tests/data/`): `compiled_releases` is append only and re-hashes its text against its digest, and `serving_releases` pins a release
by id and digest and moves forward only, with revocation at the generation it revokes. `releasestore.Writer` implements `fleet.Runtime`
as the fleet agent's activation adapter (role `robotelos_release_writer`), and `releasestore.Reader.Admit` reads the pointer and the
release from the data database alone. The end-to-end test `TestAnAgentIsCreatedThroughThePlatformAPIAndPromotedFromDevToProd` creates
an agent through the Platform API (control database), promotes it from dev through stg to prod with an approval, and checks that each
fleet's separate data database holds the same compiled text and the right pointers, that the control database holds no data plane
table, and that admission still works with every control database connection closed.

The release store is the public package `releasestore`, so the fleet-agent binary uses it: `ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE` (a
file holding a `postgres://` URL whose login acts as `robotelos_release_writer`) makes the agent activate releases in a data database in
place of a directory. A second test, `TestKindJourneyAcrossANonprodAndAProdCluster`, runs the same journey with two kind clusters and
two such agent binaries, one per cluster and data database.

Still open: the conversation
and engine tables are not in the data chain yet; and the staleness policy (decision 6) and revocation latency are not measured.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** Three migration chains with their own pgTAP suites: `db/migrations` (conversations and engine), `db/control/migrations`, `db/data/migrations` (`db/README.md`, "Three chains"). The compile step is `runtime/controlplane/releases/compile.go`. The release store is the top-level package `releasestore` (`Writer.Activate`, `Reader`), on `compiled_releases` and `serving_releases` of the data chain (`20261118090000_release_store.sql`, `20261118210000_serving_releases.sql`, `20261118230000_pointer_epoch.sql`). Distribution is by pull through the fleet agent (`fleet/agent.go`).
- **Not implemented.** The conversation journal and the engine tables are still in `db/migrations`, not in the data chain (the note of 2026-11-18 says so and it still holds). The staleness policy and the revocation latency of decision 6 are not measured. Account deletion as an explicit event per database (decision 7) is not built. Decision 8 (status back as data) was not re-verified here. Spike 7 (replay with the control database unavailable) is not recorded as done.
- **Added by later decisions, recorded elsewhere.** What varies per agent or release is read at run time from the release store, never from process configuration (requirement R-DYN, ADR 0023). The data chain gains a `serving_connections` table for the `react` strategy (ADR 0024, TARGET). Agent visibility travels with the serving pointer, not with the release (ADR 0023, TARGET).
- **Open details that stay open:** open questions 1 (second half), 2, 3, 5, 7 and 8 above.

Note (2026-11-29): on the local kind installation the data plane chart runs the conversation gateway on a development
database of its own that holds **both** `db/migrations` and `db/control/migrations`, because the gateway requires the
newest migration of each. This is a stopgap, not the data database of this decision: the control tables in it stay
empty, and the conversation tables still have to move into the data chain.

Note (2026-11-29, release store on the kind installation): with `releaseStore.dev` the fleet agent of both kind
clusters publishes into `robotelos_data`, a database of its own on the same development PostgreSQL, which holds the data
chain alone ([deploy/helm/README.md](../../deploy/helm/README.md), "Releases and canary rollouts"). Its limits: the
database has no volume, and after it restarts the agent must be restarted: until then nothing is published again and the
control plane keeps showing the earlier rollouts as `Ready` (observed 2026-11-29). The fleet reports a canary's split as
applied, but the gateway does not read releases yet, so no conversation is served by a candidate. A separate database deviates from decision 3 of
[ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md), under which the gateway reads the release store in
the database its application roles already connect to. Revisit it when the gateway reads releases: the control and data
chains share migration version numbers, so they cannot be applied to one database as they are.

History note (2026-11-26, TARGET, not built): [ADR 0031](0031-version-retention-and-purge.md) narrows "keep history and audit" of the control database: unused old versions may be purged, leaving a tombstone. It needs a record of last use, which spans both databases; no query or foreign key crosses them, and unknown usage counts as used.

History note (2026-12-15, TARGET, not built): a second exception to "keep history and audit" of the control database. A `REVOKED` rollout may be deleted with its revisions, observations and connections; an audit record and an outbox event stay as the trace ([design-delete-rollout.md](../architecture/design-delete-rollout.md), [ADR 0018](0018-agent-rollouts-and-promotions-as-desired-state-resources.md), section of 2026-12-15). Only control-database rows are deleted. What the fleet and the data-plane pointer do afterwards is checked on a live kind install before the build.

Note (2026-12-17, robotelos/robotelos#677, owner's decision): the two notes of 2026-11-29 are superseded. On the kind
installation the data plane has **one** data database, `robotelos_data`, with the engine chain (`db/migrations`: the
conversations and the engine) and the data chain (`db/data/migrations`) in one ledger. The gateway, the engine and the
fleet agent all connect to it; the separate conversation database (`robotelos` in the data chart) is gone. The control
chain is not in it: it shares five versions with the data chain (`20261118190000` to `20261118230000`), and
`robotelos-migrate` refuses any command that would bring the two into one ledger and names those versions; the engine
chain shares no version with either (`db/README.md`, "Three chains"). The gateway's check of its database asks whether
the newest engine migration is recorded, and its data pool asks the same for the newest data migration. No right
changed: each role holds on each table what it held where that table's chain was alone (an integration test of
`runtime/app/migratecmd` compares them). What stays open: the conversation and engine tables are still their own chain,
not part of the data chain, and the local Compose stack and the judged stack keep the engine with the control chain in one
database, because they serve no released agents. A database migrated in the old layout is recreated, not migrated (no
installation holds data to keep, owner's assumption).
