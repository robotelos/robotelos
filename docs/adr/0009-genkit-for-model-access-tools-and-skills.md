# ADR 0009: Genkit Go provides model access, tool calling, MCP and skills, under the engine

- **Status:** Accepted for model access, 2026-11-16 (adapter built in `runtime/dataplane/models`, Ollama first). The project owner decided not to re-implement model access, multiple providers, tool calling or skills, and asked for a spike; the spike passed (below). Tools, MCP and skills are still not built.
- **Implemented:** partly (2026-11-25). Built: model access (`runtime/dataplane/models`). Not built: tools, MCP and skills through Genkit. How the `react` strategy uses this ADR (the engine owns the loop; MCP calls and skills) is decided in ADR 0020 and ADR 0024; read them before building on decisions 1 and 6.
- **Date:** 2026-11-14
- **Scope:** How Robotelos calls language models and how agent steps use tools, MCP servers and skills. It does not change ADR 0002.

## In short

**Problem.** Robotelos calls models for interpretation, planning and agent steps, and does not want to write provider clients or a tool-calling loop. A framework that owns the agent loop or its own durable sessions would compete with the engine.

**Options.**

- Write own provider clients
- Google ADK
- Other agent frameworks
- Genkit Go, used for one model step at a time

**Decision.** Genkit Go provides model access, tool calling, MCP and skills. It is used only for one model step at a time; its flows, agents and sessions are not used. The engine keeps progression, authorization, approvals and the Operation ledger, and tool calls run as engine Operations.

## Context

Robotelos calls models in several places: the interaction interpreter, the task planner, and agent steps that may use tools and skills. The project does not want to write provider clients, a multi-provider abstraction, a tool-calling loop or skill loading.

ADR 0002 stays authoritative: the engine owns progression, fencing, authorization, approvals and the operation ledger, and a model only proposes. A framework that owns the agent loop or its own durable session would compete with that. An earlier review (not published) found that Genkit, ADK and the other frameworks approve a tool call and resume at least once, and none binds an approval to an effect digest or models an `UNKNOWN` outcome. Those stay ours.

Two Go options were compared (search summaries, 2026-11-14):

| | Genkit Go | ADK Go |
|---|---|---|
| Models | Anthropic, Google, Vertex, OpenAI, Bedrock, Ollama, OpenAI-compatible plugins | Gemini-first; no Anthropic adapter found |
| Tools, MCP | Typed tools, interrupts, MCP client and server | Tools, workflow and A2A agents |
| Skills | `SKILL.md` middleware | `SkillToolset`, experimental |
| State | Usable as a library without its sessions | Runner and sessions assume they own the loop; the Go session store found was in-memory |

## Spike

A scratch module (outside the repository) used Genkit Go v1.14.0 against a fake Anthropic API. Ten tests passed:

- Structured output: a native `output_config` JSON schema is sent from a Go type; schema violations and non-JSON text are errors.
- With `WithReturnToolRequests(true)` Genkit returns tool requests without running the tool; a result handed back appears as a `tool_result`.
- The skills middleware puts a catalog and a `use_skill` tool into the request.
- A `WrapModel` middleware sees each request, response and token usage.
- Claude parameters pass through as the Anthropic SDK's own struct.
- `otelgenai` emits `chat <model>` spans with `gen_ai.*` attributes to our tracer provider.
- Parallel calls work; provider errors can be classified with `errors.As` (SDK error with HTTP status, Genkit status).
- The production import set is 36 modules, no gRPC or cloud SDKs; all licenses read as Apache-2.0, MIT, BSD-3-Clause or ISC. It builds for linux/amd64, linux/arm64 and wasip1.

Not tested: real Claude behaviour, a `use_skill` round trip, the MCP client, interrupt resume, and the repository's `scripts/dependency-licenses.ps1` (the tool failed in the scratch directory).

## Decision

1. **Genkit Go is the model, tool, MCP and skills layer.** Pin the version. The module is `github.com/firebase/genkit/go`, Apache-2.0.
2. **The engine stays in charge.** Genkit is used for one model step at a time (`Generate`). Robotelos does not use Genkit flows, its Agents API or its sessions for durability or progression.
3. **Tool calls run on our side.** Tools are declared to the model and `WithReturnToolRequests(true)` returns the requests. The engine authorizes each call, records the Operation before dispatch, dispatches it with a stable idempotency key, and resumes the model with the recorded result. A model never executes a tool.
4. **One adapter package** in `runtime/internal` implements the consumer-defined seams (`engine.Model`, `interaction.Model`) and keeps Genkit types out of domain and application packages. It returns the raw JSON and a call record (prompt version, model id, parameters, usage, latency) for the decision record.
5. **The interpreter gets no tools, MCP or skills.** Only agent steps do.
6. **Skills are tenant-registered and authorized.** The adapter always sets `SkillPaths` or `SkillFS` explicitly; the default scan of `skills` and `.agents/skills` in the working directory is never used. Skill text is instruction text and is treated as untrusted configuration.
7. **Retries are owned once.** The SDK retries (3 attempts observed for a 529); the adapter sets the SDK's retries to zero or accounts for them, so the engine's retry policy is the only one.
8. **Process-wide setup lives in `main`.** `genkit.Init` installs a signal handler and `tracing.SetInstrumentation` is global; both are done once per process in the command entry point, and the OpenTelemetry SDK stays in `runtime/internal/telemetry` (ADR 0006).
9. **ADK is not adopted.** An agent author may use ADK or Genkit inside their own agent; the platform hosts it behind the protocol and keeps durability and approvals around its tool calls.

## Consequences

- No provider clients, tool loop or skill loader to write or maintain. Provider breadth (Vertex, Bedrock, OpenAI, Ollama) is a plugin away.
- Claude has no token probabilities in the Anthropic SDK, so the reliability design (`docs/architecture/interaction-reliability.md`) relies on agreement across samples, not probabilities.
- Genkit's release pace (v1.14 within about a year of 1.0, some APIs deprecated) is a risk: pin the version, keep a conformance test on the adapter, and review upgrades.
- A new third-party dependency tree enters `runtime`. `scripts/dependency-licenses.ps1` must pass before merge, and any license outside the allowed list is a decision recorded there.

## Before building

1. Run the license script with the adapter in the repository.
2. One real Claude run (key provided by the owner, never committed): structured output, a tool exchange, and one skill round trip.
3. Try the MCP client and the interrupt resume only if a scenario needs them.
4. Add the adapter conformance test and a scenario that drives the engine through a tool request and its recorded result.

## Findings while building the adapter (2026-11-16)

- **The license script passes** with Genkit v1.14.0 and its Ollama plugin in the module (all Apache-2.0, MIT, BSD or ISC).
- **Genkit v1.14.0 cannot constrain an answer to a JSON schema on Ollama.** The Ollama plugin sends `format: "json"` only, and the OpenAI-compatible plugin pointed at Ollama sends `response_format: json_object` plus the schema as text in the prompt. On `qwen3:8b` that cost a lot: the interpreter went from 28 of 28 exact with no unusable answer (schema enforced by Ollama) to 20 to 22 of 28 with five to six unusable answers, and the held-out set from 25 to 16 of 27 with nine unusable. The adapter therefore puts the schema into the chat request in its HTTP transport (`schemaTransport`, tested against a fake server) and leaves everything else to Genkit. Through this path the measurement equals the one with a hand-written client (dev 84 of 84, held 69 of 81, `robotelos-eval` against the baseline reports no regression); a call takes about 100 ms longer. When the plugin can pass a schema itself, the transport goes.
- Thinking is switched off per call (`think: false`), temperature is set per model, and the adapter makes one attempt per call: the SDK's own retries are not in play for the local plugin, and the caller owns the retry policy (decision 7).
- `genkit.Init` installs a handler for interrupt signals, so `models.Open` is called once, in an entry point.
- Not yet done from the list above: a real Claude run (needs the owner's key), tools, skills, the planner model (it needs its prompt and proposal schema first).
