# A2A plan: task-based agents over A2A 1.0, built on a2a-go

> Status: TARGET | 2026-12-05 | Plan; M1 is partly built (see its status line), the rest is not. Read: the earlier TypeScript SaaS product (`apps/agent-runtime/src/mastra/a2a`, `.../auth`, `packages/ext-agent-a2a`, `packages/sdk`, `docs/a2a-api-access.md`); here `protocol-v1-proposal.md` section 16, `protocol-slices.md`, ADR 0009, 0011, 0023, 0026, 0036, `db/migrations/20261113130000_goals_and_engine.sql`, `mcpserver/mcpapi/prompts.go`. External, read through web pages on 2026-12-05: the A2A specification 1.0.0 (a2a-protocol.org, verbatim to section 11.3, later sections only as page summaries; no release date stated), `a2aproject/a2a-go` v2.9.0 (2026-11-17): README, `go.mod`, `STABILITY.md`, `CHANGELOG.md`, GitHub tags and releases, and a scratch module outside the repository that built `a2a`, `a2aclient`, `a2asrv` and `a2agrpc/v1` with Go 1.27.4 (nothing from it is committed); the ADK Go A2A quickstart. The prompt contract of the earlier SaaS product for D6: `a2a-prompt-contract.ts`, `a2a-message-params.ts`, `prompt-structured-output.ts`, `agent-card.ts` (read, not run). Genkit Go: no A2A support found by search; not confirmed in its repository.

## 1. Purpose and scope

A2A is a second way in, for agents that are **task-based**, not conversational: one request, one run, a structured result (for example "extract these fields and return JSON that matches this schema"). Conversational agents, groups, approvals with people and multi-turn state stay on MCoP.

- A2A is **not an alternative to MCoP** as the core. It is a projection of the engine for callers that want a task API. MCoP keeps cursors, receipts, multi-party and obligation binding that A2A does not have (`protocol-v1-proposal.md` section 16).
- The engine stays the owner of progression, fencing, the Operation ledger and effects (ADR 0002). Neither Genkit nor ADK Go may own the loop (ADR 0009).
- Non-goals: porting the saas router, the `a2a_tasks` table, the Supabase verifiers, charging admission, blocking budget or channel resolution; DT gateway integration (D2).

## 2. Findings that shape the plan

| Finding | Consequence |
|---|---|
| Genkit has no A2A. ADK Go's A2A launcher is tied to ADK's agent loader and session service, marked experimental, and ADR 0009 rejected ADK for owning the loop | Use neither for A2A |
| `a2a-go` v2.9.0 (`github.com/a2aproject/a2a-go/v2`, Apache-2.0, A2A 1.0) is a protocol library: you give it an `a2asrv.AgentExecutor`; it serves JSON-RPC, REST and gRPC and offers a client. Extension points `taskstore.Store`, `workqueue.Queue`, `eventqueue.Manager`, `push.ConfigStore` and plugins are interfaces. Its stability policy promises additive changes within `v2` | Use it as a library under the engine. D4 is answered in section 5 |
| A2A **Task** is not a Robotelos **Task**. Robotelos Task is a plan step with no table (ADR 0026). The A2A Task is one Goal with its Run (`robotelos_engine_runs`, one to one with a goal today) | Map A2A Task to Goal plus Run. Never to a plan step |
| `robotelos_goals.conversation_id` is `NOT NULL`. A one-shot call has no conversation | Decision D5: how a task-only call gets a conversation |
| A prompt version stores `args`, `output_mode` (text, object, array, enum), `output_schema`, `output_enum_values`, `output_strict`; `runtime/internal/promptcontract` checks them on save only. A release carries them (`releases.PromptRef.Args`, `.Output`). I found no code that renders the arguments or validates an answer against the contract at run time (read, not run) | The contract exists as data; enforcing it at run time is new work and belongs to the engine, not the A2A binding. See D6 |
| A2A 1.0 differs from the saas runtime (0.x names, `kind`, single `url`) | Port no wire code from saas. Use its tests only as behaviour cases |

## 3. A2A 1.0 in one page (as read; verify against the spec text before coding)

- **Operations:** `SendMessage`, `SendStreamingMessage`, `GetTask`, `ListTasks`, `CancelTask`, `SubscribeToTask`, `Create`/`Get`/`List`/`DeleteTaskPushNotificationConfig(s)`, `GetExtendedAgentCard`. REST paths such as `POST /message:send`, `GET /tasks/{id}`, `POST /tasks/{id}:cancel`. Public card at `/.well-known/agent-card.json`.
- **Task states:** `TASK_STATE_SUBMITTED`, `_WORKING`, `_INPUT_REQUIRED`, `_AUTH_REQUIRED` (interrupted), `_COMPLETED`, `_FAILED`, `_CANCELED`, `_REJECTED` (terminal), `_UNSPECIFIED`.
- **Content:** a `Part` has exactly one of `text`, `raw`, `url`, `data` (any JSON). Structured results are an `Artifact` whose part is `data`.
- **Card:** required `name`, `description`, `supportedInterfaces` (`url`, `protocolBinding`, `protocolVersion`, optional `tenant`), `version`, `capabilities`, `defaultInputModes`, `defaultOutputModes`, `skills`. Signing by JWS with JCS canonicalization.
- **Versioning:** `A2A-Version` header, `Major.Minor`; empty means 0.3; unsupported returns `VersionNotSupportedError`.
- **Errors:** `TaskNotFoundError` (-32001) to `VersionNotSupportedError` (-32009).
- Page inconsistencies to resolve against the spec source: `category/action` method template versus PascalCase examples; examples still showing `A2A-Version: 0.3`; `security` versus `securityRequirements`.

## 4. Mapping

| A2A | Robotelos |
|---|---|
| Task | Goal and its Run. The request becomes the goal's `objective` and criteria. The task id is stable per request (idempotency, section 6) |
| `SUBMITTED`, `WORKING` | goal `PROPOSED`/`ACTIVE`; run claimed or running |
| `COMPLETED` | goal `ACHIEVED` |
| `FAILED`, `REJECTED` | goal `FAILED`; admission refusal (agent not addressable, policy) is `REJECTED` |
| `CANCELED` | goal `ABANDONED` after `robotelos.request_cancellation` (slice 6). *Note (2026-12-29, [ADR 0064](../adr/0064-every-client-sees-the-persons-goals.md)): that command is dropped; the person's words steer a goal, and a stop is applied after their yes.* |
| `INPUT_REQUIRED`, `AUTH_REQUIRED` | an open obligation of the run (wait) |
| Unknown external outcome | stays `UNKNOWN` in task metadata. No A2A state for it; never reported as `COMPLETED` or `FAILED` |
| `contextId` | the conversation of the call: a `direct` conversation with the agent (ADR 0044) |
| Result artifact (`data` part) | the typed output of the run, validated against the output schema before `COMPLETED` |
| `tenant` | not used for isolation. The account comes from the caller's token (ADR 0023). Decision D7 |
| Agent addressing | ADR 0023 directory. An agent that is `internal` or of another account is unknown, answered identically |

## 5. Decisions needed before the first build milestone

| Id | Question | Recommendation |
|---|---|---|
| D1 | Spec version | A2A 1.0. Serve 0.3 only if a client needs it (a2a-go has `a2acompat/a2av0`, unverified) |
| D2 | DT gateway integration (StarGate, Iris, `X-Auth-Identity`) in this repository | Out of scope; revisit as M5 |
| D3 | Served by the data plane only | Yes, with the card and directory read from the release store (ADR 0011, 0023) |
| D4 | `a2a-go` as dependency | Yes, with conditions. Section 5.1 and [ADR 0043](../adr/0043-a2a-go-as-the-a2a-protocol-library.md) (Proposed) |
| D5 | A task call has no conversation | A `direct` conversation with the addressed agent, created per call; its id is the `contextId`. [ADR 0044](../adr/0044-a2a-task-calls-use-a-direct-conversation.md) (Proposed). No new kind, no nullable column |
| D6 | Where an A2A call's input arguments and output schema come from | The agent's pinned prompt version, as in the earlier SaaS product. Answer in section 5.2 |
| D7 | Meaning of `tenant` | Accept and ignore if it equals the caller's account; refuse with `TaskNotFoundError`-style opacity otherwise |

### 5.1 D4: a2a-go (verified 2026-12-05)

| Check | Result |
|---|---|
| License | Apache-2.0 (LICENSE read). Allowed by `scripts/dependency-licenses.ps1`. Its three direct non-standard imports in the packages used (`a2a`, `a2aclient`, `a2asrv`) are `github.com/google/uuid` (BSD-3-Clause), `golang.org/x/mod` and `golang.org/x/sync` (BSD-3-Clause), read from the module cache. The repository's own license tool was not run |
| Go version | `go 1.26.0`; Robotelos is on `go 1.27.0` (toolchain 1.27.5). The policy says a minor release may raise the minimum to any Go version supported upstream |
| Dependencies | `go.mod` requires gRPC, protobuf, genproto, OpenTelemetry (v1.47.0) and the old `github.com/a2aproject/a2a-go v0.3.15` (for compatibility). Robotelos already uses equal or newer gRPC (v1.85.0), protobuf, genproto and otel v1.47.0, so no downgrade is expected; `go mod tidy` in this repository was not run. In the scratch build, `a2a`, `a2aclient` and `a2asrv` pulled in only uuid, x/mod and x/sync; the gRPC handler (`a2agrpc/v1`) added gRPC, protobuf, genproto, x/net, x/sys, x/text |
| Layout | The gRPC handler is `a2agrpc/v1`, not `a2agrpc` as the README shows (the README is out of date on this; the build with `a2agrpc/v1` passed). Protocol 0.3 clients: package `a2acompat/a2av0` |
| Stability | `STABILITY.md`: within `v2`, exported identifiers and signatures stay; extension-point interfaces (`AgentExecutor`, `taskstore.Store`, `workqueue.Queue`, `eventqueue.Manager`, `push.ConfigStore`, `a2aclient.Transport`) stay stable; new capabilities arrive as optional interfaces. Behaviour changes may land in minor releases, with an `A2AGODEBUG` opt-out kept for two minor releases. `a2asrv.RequestHandler` may gain a method when a protocol method is added |
| Maturity | Tags v2.5.0 to v2.9.0 seen; v2.7.0 on 2026-10-21, v2.8.0 on 2026-11-06, v2.9.0 on 2026-11-17: a release every one to three weeks. 2.9.0 lists behaviour changes (reply `contextId`, history length, push-config errors). Pin an exact version and review each changelog |
| Features relevant here | Plugins on server and client (call, executor, task store, push), card signing in `a2acrypto`, HTTP caching of the card, `NewErrorSanitizer`, `NewAgentCardEnforcer`, `ExecutorContext.AcceptedOutputModes`, OAuth client support, a structured input extension (2.8.0) |

Conditions: (1) put the binding in its own package outside `protocol/`, `server/`, `client/`; only that package imports a2a-go. (2) Record the dependency in an ADR with the pinned version. (3) Run `pwsh scripts/dependency-licenses.ps1` and `make check` with the dependency added before M1 merges. (4) Do not use a2a-go's task store as the source of truth; the engine's ledger is (section 4).

### 5.2 D6: prompt contract for input and output (from the earlier SaaS product)

How the earlier SaaS product does it, read in code:

- An agent version points at a **prompt version**. The prompt declares `args` (name, description, required) and an output contract: `outputMode` (`text`, `object`, `array`, `enum`), `outputSchema`, `outputEnumValues`, `outputStrict`.
- **Input.** A call carries arguments as a `data` part (an object is merged; a non-object needs `metadata.name`) and in `Message.metadata`, which wins. Text parts are the user turn. File parts and unknown parts are not delivered and are reported, never silently dropped. Keys that could reach the prototype are refused and internal-only keys are stripped, because the arguments cross a trust boundary. A required argument that is missing or blank, and an object value that the template would print as `[object Object]`, are refused with JSON-RPC -32602 **before** a task row exists and before any model call.
- **Output.** The schema becomes a validator; an array or enum answer is wrapped in an object (`items`, `value`) so the contract is always validated as an object. A non-conforming answer is a typed error, not a completed task. The answer travels as a text part plus a `data` part.
- **Card.** `inputModes` gains `application/json` when the prompt has arguments; `outputModes` is `application/json` instead of text when the output mode is not `text`; one card extension (`https://robotelos.dev/a2a/ext/prompt-arguments/v1` (the earlier product used its own host)) lists the arguments, the output mode, the schema and the wrapping field. The card never contains the template text, which is tenant content. The extension is `required` exactly when an argument is.

What Robotelos has: the stored contract, the save-time check and the release fields (`PromptRef.Args`, `PromptRef.Output`); no run-time rendering or validation was found.

Recommendation:
1. Same source of truth: the **pinned prompt version of the release**. The card and the send path read the same release data, so the card cannot advertise a contract the runtime does not enforce.
2. A call may **supply** arguments (data part, metadata, text) and may **not** widen or replace the schema. Narrowing is not needed in the first slice.
3. Enforce in the **engine** (M2a below): validate arguments before the goal is created, validate the answer before the goal is `ACHIEVED`, and put the contract result into the ledger. The A2A binding only translates (parts to arguments, answer to a `data` part, refusal to -32602).
4. In A2A 1.0 terms: use `data` parts (no `kind` field) and `AgentExtension` in `capabilities.extensions`; the A2A 1.0 `Part` is flat, so classification is by field.
5. Keep from saas: refuse before creating state; report undelivered parts; strip internal keys. Leave behind: the Handlebars regex scan for `[object Object]`; Robotelos should use its own template engine's parse, if it renders arguments at all.

## 6. Milestones

Each milestone is one thin vertical slice and is done when its tests pass and `make check` is green.

### M0: decisions
- Close D1 to D7. Record D4 and D5 as ADRs. Split row 10 of `protocol-slices.md`.
- Spike (scratch module, outside the repository): an `AgentExecutor` stub served by a2a-go over JSON-RPC and REST, built with the repository's Go version; read `go.mod`, `STABILITY.md` and the license list (`scripts/dependency-licenses.ps1`). Acceptance: written result in the ADR; no production code.

### M1: card and discovery
- Card from a release for a `public` agent: arguments and output contract as an extension in `capabilities.extensions` (D6), `defaultInputModes` and `defaultOutputModes` from them, skills from capabilities, `defaultOutputModes` including `application/json` when the output mode is object or array, `supportedInterfaces` for the bindings served. Card signing through a2a-go if it provides it, else a small Go package for JWS and JCS.
- Status (branch `feat/a2a-binding`, not merged), decision of 2026-12-06: the `public` flag travels in the compiled release, because the data plane has no control plane database.
  - Built:
    - `runtime/dataplane/internal/a2abinding`: card, the extension, a JSON-RPC route that refuses every operation, the `Directory` interface and `Binding.Middleware`.
    - The import guard.
    - `releases.AgentInfo.Visibility` and `.Description`, written into the release only for a public agent, so every existing digest is unchanged.
    - `agents.resolveSource` reads both from the `agents` table.
    - `runtime/dataplane/internal/a2adirectory`: the `Directory` over `serving_releases`. Unknown, foreign, internal, personal (`allowed_subject`), revoked and other-environment agents are all not found.
    - The gateway option `ROBOTELOS_GATEWAY_A2A` (needs the data database, `ROBOTELOS_GATEWAY_AGENT=goal`, the public URL and a dev, stg or prod environment).
    - A gateway integration test of the whole chain.
    - Visibility authoring: the control plane API, CLI and MCP server write it (`UpdateAgent`, `visibility`: `internal` or `public`; empty keeps the stored value; a personal agent cannot be public; the change is audited and does not move the agent's version).
    - The web UI: a Visibility switch on Settings › General that sends `visibility` only when it changed against the saved snapshot, and a hint that shows the relative card path of a saved public agent. The hint is not a fetched or validated card. A Playwright live spec covers it.
    - A test that the client library of a2a-go resolves the card over HTTP (`a2abinding/client_test.go`).
    - Protection of the lookup: a cache of 15 seconds in front of the directory (found and not found alike, never a failure, keyed by account; a withdrawn card is gone for callers after at most that time) and a limit of 20 requests a second with a burst of 40 for each account, answered with 429 and `Retry-After`. Both are defaults of `a2abinding.Config`, not yet environment settings.
  - Not built:
    - Card signing and the tampered-signature check.
    - Validation of the card against the 1.0 schema.
    - Canary candidates: only the stable release is served.
  - Rules that hold: a change of an agent's visibility or description takes effect only through a new release and its rollout (the release is reused only while the agent document it states is still the agent's own; the name never changes, so it is the stable address of the agent in A2A); withdrawing a card means such a release, or a revoke of the pointer. If two served releases of an account carry one name, the pointer that moved last answers, whatever its visibility: a newer internal agent of that name hides an older public one. The lookup needs PostgreSQL 16 or later (`pg_input_is_valid`).
- Acceptance: public agent served; `internal` and other-account agents give the same not-found; a tampered signature fails verification; card validates against the 1.0 schema.

### M2a: prompt contract at run time (engine, no A2A yet)
- Render a release's prompt arguments, refuse a missing required argument before the goal exists, and validate the answer against the output contract before `ACHIEVED`. A non-conforming answer is `FAILED` with a named reason; the retry policy is the engine's decision, recorded in the ledger.
- Acceptance: tests at the engine boundary for missing, blank and wrongly typed arguments; array and enum wrapping; strict and advisory contracts; a non-conforming answer never reaches `ACHIEVED`. Reuse the ported cases of `runtime/internal/promptcontract` and the saas `a2a-prompt-contract.test.ts` and `prompt-structured-output*.test.ts` as sources.

### M2: `SendMessage` and `GetTask` for one-shot structured tasks (non-streaming)
- `AgentExecutor` that: authenticates the principal, resolves the agent through the directory, creates the goal (and the D5 conversation), starts the run, waits or returns the task id, and projects state through the table in section 4.
- Result: `COMPLETED` with an artifact holding one `data` part that validates against the output schema; a result that does not validate is `FAILED`, never returned.
- Acceptance: same `messageId` twice gives one goal and one task (idempotency); cross-account `GetTask` is not found; a run that restarts or loses its worker still ends in one terminal state (fencing); invalid schema output is `FAILED`; an `UNKNOWN` effect surfaces in metadata and not as success.

### M3: streaming, interruption, cancel, list
- `SendStreamingMessage` and `SubscribeToTask` over the run's progress (ephemeral frames, ADR 0010). `INPUT_REQUIRED` and `AUTH_REQUIRED` from obligations. `CancelTask` through slice 6. `ListTasks` as a read over goals of the principal, paged by status timestamp.
- Depends on: slice 6 (not built). Without it `CancelTask` returns `TaskNotCancelableError`, stated in the card.
- Acceptance: a stream resumes through `SubscribeToTask` without losing a terminal event; cancel of a finished task returns `TaskNotCancelableError`; list never shows another account.

### M4: outbound A2A agent
- An execution provider that calls an external A2A agent through `a2aclient`. Keep from saas: the contextId as the only state, a 1 MiB cap on answers and cards, credentials only to the agent URL's origin, failures split into infrastructure (no connection, timeout, 5xx, 408, 429) and adapter (refusal, JSON-RPC error, wrong shape). A call whose outcome is not known is recorded `UNKNOWN`.
- Acceptance: a fake A2A server covers each failure class, timeout and context cancel; the same operation key does not call twice (ADR 0002).

### M5 (optional): gateway ingress
- Only if D2 changes: issuers, exposure bindings, inbound-mode switch, with platform-admin API and audit. See `admin-ui-plan.md`.

## 7. Verification

- Per milestone: `go test` for the changed packages, then `make check` (needs a container engine or `ROBOTELOS_TEST_DATABASE_URL`).
- Interop: run the official A2A client (a2a-go `a2aclient`, and the JS SDK once) against M2 and M3. The saas tests `a2a-router.e2e.test.ts` and `a2a-mastra-interop.test.ts` are sources for cases, not code to port.
- Do not claim exactly-once. Assert idempotency, fencing and `UNKNOWN` handling at the binding boundary.

## 8. Risks

- a2a-go is moving fast (v2.5.0 to v2.9.0 tagged, behaviour changes in minor releases, README out of date on `a2agrpc`). Pin an exact version, read each changelog, and keep it behind one package.
- D5 may be the largest change: a nullable conversation touches every query that joins goals to conversations.
- The spec page I read contradicts itself in three places (section 3); resolve from the schema files in the A2A repository before M1.
- Output validation costs a model retry loop if the schema is strict; decide where retries live (engine, not the binding).
