<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: a released agent answers chat

> Status: BUILT on branch `feat/released-agents-chat` (2026-12-03). Verified by integration tests (`runtime/dataplane/gateway/release_agent_integration_test.go`); Verified once on a live local kind install on 2026-12-03: `TestInstallReleasedAgentAnswersChatThroughTheGateway` passed (model `qwen3:8b` on a local Ollama, agent released and rolled out to `dev`, the conversation pinned to that release). One run on one machine; Linux, repeated runs and the full `make check` are not verified. Original proposal: 2026-12-02, checked against `main` at 5bc2b81b, where the gateway served two fixed agents and nothing that ran read a serving release.
>
> Update 2026-12-02: the Helm chart and the kind install now wire the data database access (`gateway.releasedAgents.environment`, secret key `data-url`, wait init container; checked by `scripts/helm-check.sh`, not yet by a live install). Section 3 point 4 says "a login that is a member of `robotelos_app` (new Helm secret key)": the login is the existing `svc_gateway`, reused with the same password as `app-url`, not a new login; only the key `data-url` is new.

## 1. Why

In the local kind install a person can create an agent in the control plane, release it, roll it out to `dev`, and see it in the Agent Playground list. Chatting with it fails: the gateway answers "unknown agent". Only the fixed agents `concierge` (goal agent) and `mock` answer. The release is stored in the data database and nothing connects it to a conversation.

The goal of this slice: **a conversation with a released agent in `dev` answers with that release's instructions and model, pinned per conversation, without the control plane running.**

## 2. What exists and what does not

| Piece | State | Where |
|---|---|---|
| UI lists control-plane agents with a rollout and sends their id as the participant | built | `ui/app/workspace/[account]/chat/_lib/agents.ts:30-38`, `use-playground.ts:123` |
| Gateway looks the id up in a fixed map | built, the reason for the failure | `runtime/dataplane/gateway/agents.go:21-40`, `protocol/server/commands.go:223-228` |
| Fleet agent writes the release into `serving_releases` / `compiled_releases` of `robotelos_data` | built and wired | `operator/app/fleetagent/main.go`, `releasestore/releasestore.go` (`Writer.Activate`) |
| Reader and split router (stable/candidate, canary, claims) | built, tested, **no caller in any binary** | `releasestore.Reader.Admit`, `dataplane/split/router.go` |
| `configprovider.Provider`: release to `Config` (model, instructions, personality, tools) and a pin per conversation | built, tested, **no caller in any binary** | `dataplane/configprovider/` (`Admit`, `RunTurn`) |
| `engine.AgentAdmitter` (run acts for the pinned release) | built, **not passed in** by the dataplane or gateway | `engine/types.go:80-82`, `configprovider/engine.go` |
| Resolving a `SecretRef` to a credential at the data plane | **does not exist** | only the control plane calls `secretstore.Get` |
| `react` strategy executor | not wired (needs `StepModel` and `Agents`, both nil) | ADR 0024, `engine/stepper.go:49-63` |
| Gateway connection to `robotelos_data` | built: since robotelos/robotelos#677 its main database is `robotelos_data` too (engine and data chains in one database); the second setting `ROBOTELOS_GATEWAY_DATA_URL` names the same database | `gateway.go`, `deploy/helm/robotelos-data/templates/gateway.yaml` |

`configprovider.RunTurn` is the smallest proof that a release is what runs: one model call with the release's instructions and personality, refusing any strategy except `goal_task`.

## 3. Proposed slice

**One turn of conversation with a released `goal_task` agent: a reply written by the release's model with the release's instructions and personality.** No tools, no goals or tasks, no engine runs. It proves the whole path (release, pin, model, reply) with the code that already exists and is tested.

How:

1. **Gateway resolves the agent id.** If the id is not one of the fixed agents, the server asks a resolver. The resolver admits the conversation (`configprovider.Provider.Admit`, environment from the gateway's configuration, `dev` in the nonprod install) and returns the agent for that conversation's pinned release. The first message of a conversation chooses and pins the release, later messages keep it, as `Admit` already does (`conversation_releases`).
2. **A release agent** implements the protocol's `server.Agent` for one admitted release. Per turn it builds the model request from the release (instructions, personality, the conversation so far) and the reply streams back through the same path as `concierge`. The only record of which release a conversation ran on is its pin in `conversation_releases` (digest and variant); the turn itself carries no metadata.
3. **The model** is resolved from the process's model configuration (`ROBOTELOS_MODELS_*`, Ollama in the kind install). The release names provider and model; if the process cannot serve that pair, the turn is refused with a clear message ("the model of this release is not available in this deployment"). The `SecretRef` of a release is ignored for provider `ollama` (exact, case-sensitive): the local server takes no credential, and the control plane writes a non-empty `SecretRef` on every model version, so refusing it would refuse every control-plane agent. A stored credential of an ollama model (for example an operator's auth proxy) is therefore dropped without notice. A release of any other provider with a non-empty `SecretRef` is refused the same way until credentials are designed (section 6).
4. **Data database access.** (Update 2026-12-17, robotelos/robotelos#677: the second pool now names the gateway's own database, `robotelos_data`, which holds the engine chain and the data chain; the rights below are unchanged.) The gateway gets a second pool on `robotelos_data` as a login that is a member of `robotelos_app` (new Helm secret key). That role can select from `serving_releases` and `compiled_releases` and select and insert on `conversation_releases` (the pin), all under row level security by account; it is not read-only, because the pin is written. No new migration is needed for the grants (checked in the migrations, not run).
5. **Concierge stays.** The playground lists `concierge` and every released agent of the environment. Nothing changes for conversations with `concierge`.

Not in this slice: tools and skills of a release, the `react` strategy, the engine acting for a release (`AgentAdmitter`), secrets, canary routing by claims beyond what `Admit` already does, production and Substrate.

## 4. Parity of surfaces

Chat goes through the conversation protocol (RoboCoP) for every client, so the UI playground, the CLI and any MCP client get the behaviour from the server. Nothing is added per surface. The playground's agent list already offers released agents.

## 5. Failure modes and tests

| Case | Behaviour |
|---|---|
| No serving release for the agent in this environment | the turn fails with the message "this agent is not deployed here": `Reply` returns a failed turn with that text and no error, because any other error shows the person only "The agent could not answer." (`server.go:643-647`) |
| Release is not `goal_task` | refused (`ErrUnsupportedStrategy`) |
| Release of a provider other than `ollama` has a `SecretRef`, or has an unreadable field (`Config.Unreadable`) | refused, never run with a default (the `SecretRef` of an `ollama` model is ignored) |
| Model server or data database down | the error wraps `server.ErrAgentUnavailable`: the turn is released and tried again, behind the same circuit breaker as `concierge` (`models.IsOutage`) |
| Control plane down | still answers: only the data database is read (ADR 0013) |
| Rollout moves while a conversation is open | the conversation keeps its pinned release |

Tests, first: (a) a scenario test with a scripted model and a release row in a test data database: the reply uses the release's instructions, the pin is recorded, a second conversation after a rollout step gets the new release while the first keeps the old; (b) refusals in the table above; (c) a Helm check for the gateway login (`svc_gateway`) and its grants; (d) an install test: create, release and roll out an agent through the Control API, chat with it through the UI, and assert the conversation's recorded digest is that release's. The model's wording is not asserted, only that a reply arrives from the pinned release.

## 6. Credentials and the model (open design)

The release holds a reference, not a secret. The kind install has one process-wide model server, so this slice uses it and refuses what it cannot serve. For `ollama` the `SecretRef` is ignored (no credential is needed, and one stored on an ollama model is dropped without notice); for other providers a `SecretRef` is refused. A real design (a data-plane secret store, per-agent credentials, rotation) is a separate decision and is deferred.

## 7. Decisions (taken by the owner; the options as they were put)

1. **Slice size:** start with the single-model-call agent (this document), or build the goal agent with the release's instructions and tools at once (larger, depends on capabilities of a release that are not wired)?
2. **Data access:** the gateway reads `robotelos_data` directly with the login `svc_gateway`, a member of `robotelos_app` (proposed; not read-only, because the pin is written), or through a small service of the data plane?
3. **Environment:** nonprod serves `dev` only (proposed), or the gateway serves the environment named in its configuration?
4. **Unsupported releases:** refuse (proposed) or fall back to `concierge`? A fallback hides a broken release, so refusal is proposed.
5. **`react`:** after this slice, as its own step (ADR 0024), not part of it.

## 8. What is not verified

The `Admit` and `RunTurn` code was read and is covered by its own tests, but it has never run in a binary. Whether the existing data-database roles can be given the narrow grants of section 3 without a new migration is not checked. The UI's behaviour on a refusal message is not checked. Model parameters of a release (temperature and the like) are not mapped in this slice: the model is called with its name only.

## 9. How the server finds a release agent

The server looks an agent up in a fixed map at four places (creating a conversation, adding an agent, queueing replies, running a turn). Two of them run inside a store transaction that carries no account, so the lookup must do no I/O and must not use the caller's account (a guest from another account could be the caller). The proposal is a pure resolver: an agent id that is a UUID is a release agent, and the release agent admits the conversation inside `Reply`, using the conversation's own home account and its id from the event. A server without the resolver behaves as today.
