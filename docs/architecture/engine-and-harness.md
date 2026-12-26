# Engine and Harness: where the line runs, and how the goal path enters the production processes

> Status: TARGET | 2026-11-25 | Built: section 6. Verified: `ROBOTELOS_GATEWAY_AGENT` defaults to `goal` (`runtime/dataplane/gateway/config.go`); the roles `gateway`, `engine`, `dispatch` exist (`runtime/dataplane/roles.go`). Sections 1 and 3 were rewritten from the code on 2026-11-25 (read, not run); sections 2, 4 and 5 are the design as written. Terms: `docs/architecture/README.md`; step executor and providers: ADR 0021 and ADR 0022. Path pinned by a migration.

Status when written: design for agreement, 2026-11-17. Nothing here was built then. It answers two requests of the product owner: think about how
the separation between the engine and the harness makes sense, and put the goal agent, the engine and the planner into the
production processes in place of the mock agent. It builds on ADR 0001 (Runtime and Harness), ADR 0002 (engine-owned
progression, the Broker), ADR 0009 (model access), ADR 0011 (two servers, roles) and `e1-real-composition-plan.md`.

## 1. What exists

Rewritten on 2026-11-25 from the code. When this design was written (2026-11-17), the engine and the goal agent ran in tests only, the gateway's only agent was the mock agent, and the data plane's role `engine` was the dispatch outbox worker.

| Piece | Where | What it is |
|---|---|---|
| Engine | `runtime/dataplane/engine` | claim with a fence epoch, decisions bound to the facts they read, the Operation ledger, planning calls, admission, Goal, evaluation of the behavior tree, dispatch to capability providers, waits for input and approval, the report to the conversation. |
| Goal agent | `runtime/dataplane/goalagent` | the protocol agent: interprets a turn, submits a run, has the narrator write the reply. |
| Composition | `runtime/dataplane/compose` | builds agent and engine from their dependencies; used by the data plane roles. |
| Data plane, role `gateway` | `runtime/dataplane/gateway` | the conversation protocol on PostgreSQL. Its agent is chosen by `ROBOTELOS_GATEWAY_AGENT`: `goal` (default) or `mock`. |
| Data plane, role `engine` | `runtime/dataplane/engine_role.go` | runs the engine above. |
| Data plane, role `dispatch` | `runtime/dataplane/internal/dispatch.go` | the older outbox worker that starts AgentExecutions on the Substrate host (the scaffold of ADR 0001). It is the default role when none is named. |
| Harness | `harness/`, `api/proto/robotelos/harness/v1` | the contract (`Start`, `Inspect`), transports, a conformance suite. |
| Execution host | `runtime/dataplane/internal/execution/hosts/substrate` | places a harness on an actor. |

## 2. The line

One question decides where something belongs: **who decides what happens next, and who runs code that is not ours?**

| | Engine | Harness |
|---|---|---|
| Role | decides, records, dispatches effects, owns progression | runs one bounded step of **agent code** |
| Trust | the platform | untrusted: customer code, a sandbox |
| State | PostgreSQL is authoritative | none; rebuilt from the recorded transcript |
| Credentials | model keys, capability credentials (it is the Broker) | none |
| Network | database, model APIs, providers | only the stream to the engine |
| Process | data plane, role `engine` | its own binary and image, on an execution host |
| Scales on | active runs | active agent runs (placement) |

Rules that follow:

1. **The Goal path is the engine's.** Interpreting a turn, planning, admitting, the Goal, the behavior tree, the capability
   calls and the report are platform orchestration in which a model only proposes. They need no sandbox and no harness. This is
   what the scenarios run; it is the whole of E1.
2. **A harness is for agent code and nothing else**: an agent that someone else wrote, or a free-form loop with tools (ADR 0009).
   It enters when a plan step is "let agent X do this" (delegation, slice 5 of the Goal plan) or when a deployed agent is
   started directly.
3. **A harness is a provider, not a second engine.** The engine starts it as an Operation of kind capability (`agent.run`). The
   provider opens the Harness stream for the claimed `(run, epoch)` and the harness speaks `Invoke`, `Model`, `Emit` and
   `Yield` to the engine (ADR 0002). Every `Invoke` is an engine Operation (authorized, recorded before sending, idempotent,
   `UNKNOWN` resolved by evidence); every `Model` call is an engine Operation made with `runtime/dataplane/models`. So the
   harness has no keys, no database and no way out except through the engine, and the ledger stays the single record.
4. **Genkit and the model keys live in the engine.** The harness side only has the typed Agent SDK. The same `models` package
   serves the interpreter, the narrator, the planner and the harness's `Model` messages.
5. **The Goal Manager, the planner and the behavior tree are Runtime, never in a sandbox** (ADR 0001). A delegated child run
   gets a bounded context and its own pinned planner, but the engine runs it.
6. **The execution host stays behind the harness provider.** Substrate (or a container, WASI, a customer host) is chosen by the
   provider; the engine does not know it.

## 3. What this changed in the code

Rewritten on 2026-11-25; the text of 2026-11-17 announced these as changes to come.

- **Done: the data plane's roles say what they do.** `engine` runs the engine (`runtime/dataplane/engine` through `compose`). The old outbox worker is the role `dispatch`, which stays the default so that existing deployments behave as before.
- **Not built: the outbox worker behind an `agent.run` provider.** It waits for delegation and the step executor (ADR 0021, ADR 0022).
- **One extension point for what runs a step: `engine.Provider`** (`Invoke`, `Lookup`). A domain capability and, later, an agent run are both providers. The engine has waits for input and approval; the wait for a harness `Yield` is not built.
- **The harness contract is unchanged:** `Start` and `Inspect`; the stream messages are not built.

## 4. Putting the goal path into the processes (replacing the mock agent)

**Gateway role.** The agent of the gateway is chosen by `ROBOTELOS_GATEWAY_AGENT`: `goal` (the default) or `mock` (kept for the
development mode without a model, as ADR 0011 describes). The goal agent is built with `compose.Agent` from:

| Variable | Meaning |
|---|---|
| `ROBOTELOS_MODELS_OLLAMA_URL` | the model server (Ollama first, ADR 0009) |
| `ROBOTELOS_MODELS_INTERPRETER`, `ROBOTELOS_MODELS_NARRATOR` | model names for the two fast calls |
| `ROBOTELOS_MODELS_NUM_CTX` | the context window Ollama is asked for, in tokens (default 16384); the engine role reads it too |
| `ROBOTELOS_GATEWAY_DATABASE_URL` | already exists (role `robotelos_app`); the agent submits runs with it |

A structured call to Ollama has a limit for the length of its answer, by role (`answerLimits` in `runtime/dataplane/models`). A model that
does not stop writing is cut off there; the call has failed (`models.ErrEndless`) and is tried again like any other.

**Engine role.** It builds the engine with `compose.Engine` and runs `Engine.Run`:

| Variable | Meaning |
|---|---|
| `ROBOTELOS_ENGINE_DATABASE_URL` | the engine's own database role (`robotelos_engine`) |
| `ROBOTELOS_ENGINE_APP_DATABASE_URL` | a pool as `robotelos_app`, for the report into the conversation (the same store the gateway uses) |
| `ROBOTELOS_MODELS_PLANNER`, `ROBOTELOS_MODELS_OLLAMA_URL`, `ROBOTELOS_MODELS_NARRATOR` | the models of planning and of the report |
| `ROBOTELOS_ENGINE_ZONE` | the IANA zone in which times are asked and answered (until the account has one) |
| `ROBOTELOS_ENGINE_ENVIRONMENT` | `local`, `dev`, `stg` or `prod`; stamped on the usage rows (ADR 0041). Empty or `local` states none |
| `ROBOTELOS_ENGINE_OWNER` | names the process in the run row; default host name and process id |

Both roles **validate their configuration before they start** and refuse to start with a missing model or database, instead of
answering with a mock. `robotelos dev up` sets all of it for a local stack (the goal agent and its sandbox need a build with `-tags devtools`; a release build serves the mock only). One process may run both roles
(`ROBOTELOS_DATAPLANE_ROLES=gateway,engine`); they still talk only through the database.

**The first capability.** A plan needs something to call. `reminder.create` is the first domain capability (E1 step 3): a table
`robotelos_reminders` (account, text, local time and zone, idempotency key unique, row level security as every account table), a
provider that honours the idempotency key and answers `Lookup` from it, and its registry entry with description, input schema and
outcome. A migration and a pgTAP test come with it. The provider runs in the engine role.

**What stays as it is:** the voice gateway and the console talk to the gateway over the protocol; they get the goal agent
without change. The mock agent stays for the in-memory development server and for the protocol conformance tests.

**Order of work (each step test first):**

1. Role rename (`dispatch`) and the configuration types with their validation, unit tests.
2. `reminder.create`: migration, pgTAP, provider, registry entry, integration test on PostgreSQL.
3. The engine role: `compose.Engine` in the data plane, started and stopped by `roles.Run`; an integration test starts the role on
   PostgreSQL with a scripted model and drives it over a real transport.
4. The gateway role: the goal agent instead of the mock; the gateway integration test chats over WebSocket and gets a Goal.
5. `robotelos dev up` (built with `-tags devtools`) with Ollama; the end-to-end suite of `test-pyramid.md` runs against it.

## 5. Decisions needed

1. **The line:** engine = decides, records, holds credentials and the Broker; harness = untrusted agent code, no state, no keys,
   enters as a provider (`agent.run`) when delegation is built. The Goal path never enters a harness.
2. **Renaming the roles:** today's `engine` role becomes `dispatch`; `engine` runs the new engine. Existing deployments set the
   roles explicitly.
3. **The agent of the gateway:** `goal` by default, `mock` only on request; a missing model is a start-up error, not a fallback
   to the mock.
4. **Configuration names** as in section 4.
5. **`reminder.create` as the first capability**, with its own table and migration.
6. **One process for development** (`gateway,engine`), separate processes in deployment.

## 6. Status (2026-11-17)

Built, test first, and run through real processes:

- **Roles.** `ROBOTELOS_DATAPLANE_ROLES` knows `gateway`, `engine` and `dispatch`. `dispatch` is the old outbox worker that starts AgentExecutions on the Substrate host and stays the default when no role is named, so existing deployments behave as before. `engine` is the new engine of ADR 0002 (`runtime/dataplane/engine_role.go`): it opens the engine database role and the application role, checks the schema version, opens the models, builds the engine through `compose.Engine` with the domain capabilities and runs it. Its configuration is read and checked at start (`LoadEngineConfig`); a missing database or model is a start-up error.
- **Gateway.** The agent is chosen by `ROBOTELOS_GATEWAY_AGENT`: `goal` (the default) serves the goal agent as `concierge`, built through `compose.Agent` from the models of the environment (`ROBOTELOS_MODELS_*`, read by `models.LoadConfig`); `mock` serves the mock agent. A gateway without its models does not start. `robotelos dev up` stays the development mode: it serves the mock unless `ROBOTELOS_GATEWAY_AGENT=goal` and the models are given, and the goal agent needs a build with `-tags devtools` (a release build refuses it at the start).
- **The first domain capability, `reminder.create`.** Migration `20261117100000_reminders.sql` (table with row level security, unique idempotency key), its pgTAP test, the catalog entry and the provider (`runtime/dataplane/capabilities`): the reminder is named by the idempotency key, `Lookup` answers from the key, the local time is turned into an instant in the engine's zone. `engine.Call` carries the account.
- **Deployment examples** and the README of `deploy/gateway` list the new variables and an engine deployment.

Tests: configuration and assembly are unit tests; `reminders` (once under repeated attempts, zone, lookup, contract) and the whole path are integration tests. **The whole path** (`dataplane/goal_path_integration_test.go`): the data plane runs the roles `gateway,engine` on PostgreSQL; a person connects over WebSocket, asks for a reminder, the goal agent interprets the turn, the engine plans it from a frozen call whose context carries tomorrow's date, calls `reminder.create`, and the report reaches the client; one reminder exists for the right account at tomorrow 09:00 in Berlin; the Goal is achieved and the run completed. With a scripted model it runs in four seconds. **With a real model** (`qwen3:8b` on Ollama, opt-in with `ROBOTELOS_EVAL_OLLAMA_URL`) the same test passes in twelve seconds: the agent confirms the request at once and reports the reminder at the end.

Found by that test: the engine's report into the conversation did not reach connected clients for many seconds, because the engine's conversation store did not announce its commits with NOTIFY; it does now (`WithNotify`). Also found: the narrator mentions the reminder's id in its closing message although its prompt says not to; the fact carries the id, so either the facts of a report must not carry internal ids or the prompt rule needs a check. Not done: the harness provider (`agent.run`), the Behavior Tree beyond a sequence of independent steps, accounts' time zones (the engine takes one from its configuration), per-account policy (every account may use the catalog).
