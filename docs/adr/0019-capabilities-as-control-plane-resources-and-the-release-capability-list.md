# ADR 0019: Capabilities as control-plane resources and the release capability list (goal_task only)

- **Status:** Accepted, 2026-11-25. The project owner accepted decision 1 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 ("make capabilities control-plane resources resolved into the release") and, in the consolidation of the same day, decision O8 (the release scope is a list of capability ids now, the resource later) and O2 (capabilities belong to the `goal_task` strategy only). **Amended in the fix round of 2026-11-25** by owner decision O14: stage 2 is planned work with an earlier priority, and its first implementation type is `mcp` (decision 3a); decision 8 is reworded so that it does not govern `react` tools.
- **Implemented:** no. Stage 1 and stage 2 below are both TARGET. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Where the capability catalog of the `goal_task` strategy comes from, how a release limits it, and what a capability resource is. Not the planner's use of the catalog (ADR 0027), not the `react` strategy's tools (ADR 0020, ADR 0024), not Wasm (ADR 0022).
- **Depends on:** ADR 0013 (compiled release), ADR 0018 (rollouts), ADR 0020 (two strategies).
- **Supersedes:** ADR-MA-004 ("Release-scoped typed capability catalog in PostgreSQL") and ADR-X2 of the study. It keeps their direction and drops two things: the "typed graph stored under PostgreSQL authority", and the provider and policy shared with ReAct.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/dataplane/capabilities/registry.go`, `runtime/dataplane/capabilities/platform/catalog.go`, `runtime/dataplane/engine_role.go` (`catalogAndProviders`, `allowAll`), `runtime/dataplane/engine/types.go` (`Config.Catalog`, `Config.Policy`, `Config.Providers`), `runtime/dataplane/planning/taskplanner/plan.go` (`CapabilityDef`, `PortType`, `Pins`), `runtime/controlplane/releases/compile.go`, `db/control/migrations/`; study sections 1.2 (F1, F8), 4.2 and 7; report D cards D2 and N1. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** The capability catalog was Go code, one per engine process, and every account could use every capability. That blocks scoping capabilities per release and customer-published capabilities.

**Options.**

- Keep the catalog in code
- Discover capabilities at run time
- A capability graph in PostgreSQL
- Capabilities as control-plane resources, listed in the release

**Decision.** Capabilities belong to the `goal_task` strategy only. A release of such an agent lists the capability ids it may use, and the engine checks against that list before planning. In the next stage, capabilities become versioned control-plane resources that customers can publish.

## Context

The capability catalog is Go code (VERIFIED): `capabilities.Registry()` builds it from three literals, the platform capabilities come from `platform/catalog.go`, and `catalogAndProviders` wires the providers from environment variables. There is one catalog per engine process. `engine.Config.Providers` is a map "by capability id". The policy is `allowAll{}`: every account may use every capability. No table in `db/control/migrations` describes a capability, no proto defines one, and the compiled release (`schemaVersion` 4) has the keys `agent`, `model`, `instructions`, `skills`, `tools`, `subAgents` and `settings`; the only `capabilities` key in it is the feature list of the model.

Two consequences follow. A goal agent of an account sees every capability of the process, so a narrow agent pays for a selection call over capabilities it should not have (report D, D2). And nobody can publish a capability without a change to the Robotelos core (study, headline 1).

`ROBOTELOS-AGENT-CURRENT-STATE.md` described "a semantic capability graph stored in PostgreSQL". No migration creates one. The typed-port graph is computed per planning call from the contracts (ADR 0027).

## Decision

1. **Capabilities are the `goal_task` strategy's vocabulary.** A release of a `react` agent carries no capability list and a `react` run never reads the capability catalog (ADR 0020).

2. **Stage 1 (now): the release names capability ids.** A release of a `goal_task` agent carries a list of capability ids. Before selection and planning the engine intersects the process catalog with that list; an id the process does not know is refused at admission with a named reason and reported as `Blocked` (requirement R-DYN, ADR 0023). The list in force is frozen with the planning Operation, as the catalog is frozen today, so a run does not change its scope when a rollout moves. The contracts stay in Go in this stage.

3. **Stage 2 (planned, next after stage 1): `Capability` is a control-plane resource.** It is versioned like every other dependency of an agent, applied through the same resource path as `Agent` and `AgentRollout` (ADR 0018), and an agent version pins capability **version ids**. The resource has two parts:
   - the **contract**: what `taskplanner.CapabilityDef` holds today (id, version, description, input schema in the planner profile, outputs, outcome, kind, retry safety, approval, typed ports);
   - the **implementation**: one of `native`, `mcp`, `http`, `agent`, and later `wasm`, with what that type needs. The study calls this part "binding"; the resource key is `implementation`, because "binding" already names the link between two plan steps (ADR 0027).

3a. **The first implementation type of stage 2 is `mcp`: a capability implemented by an MCP tool (O14).** The capability's implementation names a pinned MCP tool of a registered server. The MCP server is connected once: the MCP server resource and its deployment binding, the serving connection row, the secret resolver, the client library and the runner that performs the call are shared with the `react` strategy (ADR 0020 decision 9, ADR 0024 decisions 6 and 7). Nothing above that layer is shared: the capability is an entry of the goal path's catalog with its own contract (outcome and outputs declared by its owner), its own provider key and its own policy question (ADR 0020 decision 10). `react` addresses the same tool directly through `tools[]`. With this increment both strategies can act on the same MCP server and so on the same mock (ADR 0028 decision 8).

4. **Resolution happens at release compile, not at run time.** In stage 2 `releases.Compile` writes `capabilities[]` with contract and implementation into the release text, as it writes `tools[]` today. A run pins the release and so its catalog. Parts that differ per environment (address, secret reference) travel as deployment connections, outside the digest (ADR 0013 decision 4).

5. **The compiler checks what an implementation type can keep.** An author cannot declare a property the technology does not have: a `mcp` implementation is retry-safe only for a read-only tool; a pure `wasm` implementation is a query without credentials; a `native` id must exist in the engine build.

6. **No stored graph.** The catalog is a list of contracts. Adjacency over typed ports is derived from it when a plan is made. Nothing writes or reads a graph table.

7. **A capability's description is tenant-authored text once customers publish capabilities.** It goes into planner prompts, so it stays scoped to that tenant's releases and never enters a catalog another account reads (study F8).

8. **Per-account execution policy is data, not `allowAll`.** Which capabilities, and which implementation types and limits of capabilities, an account may use is a control-plane setting the engine enforces together with the per-capability limits. This policy answers questions of the goal path only. Whether an account may call MCP tools in a `react` run is a separate question with its own answer; allowing the implementation type `mcp` for capabilities does not allow `react` tools, and the reverse (ADR 0020 decision 10). Not designed here (open point 3).

## Alternatives considered

- **Catalog in code (today).** It works for the capabilities Robotelos ships. It blocks release scope and customer-published capabilities; that is the reason for the decision (study, headline 1; report D, D2).
- **Discovery at run time, per invocation.** Rejected in ADR-MA-004 and again in the study: a run would not be reproducible, and a rollout could change what a pinned conversation may do.
- **A capability graph or ontology stored in PostgreSQL now.** Rejected (report D, N1): adjacency is computed in two short loops per call over 31 capabilities; the benefit that matters is release scope, which needs a list. No measurement shows a cost that a stored graph would remove.
- **Wait for stage 2 and build no list.** Rejected by the owner (O8): the list gives release scope without the resource, its store and its API.
- **One provider and one policy check per implementation type, shared by `goal_task` and `react`** (study section 10, ReAct plan S-b). Superseded by ADR 0020: the two strategies stay separate so that they can be compared. What stays shared after owner decision O14 is the connection layer below the providers (decision 3a), not a registration, a catalog entry or a policy answer.

## Consequences

- Stage 1 is small: one field in the release settings and in `engine.Agent`, one filter before selection. It needs a release schema decision (open point 1).
- A `goal_task` agent with twenty or fewer capabilities in its release plans in one call instead of two (the selection threshold of ADR 0027). The effect on success with small models is not measured.
- Stage 2 changes the release schema, adds a resource with store, API, CLI kind and MCP tool, and changes how the engine finds a provider for a capability that is not compiled in. Until then no customer can publish a capability.
- Stage 2 is no longer "later": it has tasks (below) and comes before any Wasm work and before the comparison of the two strategies on an MCP server. Its `mcp` increment depends on the connection layer that the `react` slices build first (serving connections, secret resolver, the invoking runner).
- The same MCP tool can be described twice: as a tool of a `react` release and, in stage 2, as the implementation of a capability. That is intended (ADR 0020). The capability needs an owner-declared outcome and outputs, which an MCP tool definition does not carry (`taskplanner` refuses a capability without them).

## Verification

- Stage 1: an integration test that an agent whose release omits a capability group neither sees it in a planning prompt nor runs it ("an agent without the group never sees or runs its capabilities", `DESIGN-HTP-METHODS.md` H5); a test that a release naming an unknown id is `Blocked`; a test that a run keeps its frozen list across a rollout. Metric: selection calls per run by agent (ADR 0028).
- Stage 2, `mcp` increment: one scenario in which a `goal_task` capability and a `react` tool reach the same tool of the same MCP mock through one connection row and one secret reference, with two different Operation capability values in the ledger and two different policy questions asked; a test that refusing the one policy question does not refuse the other.
- Stage 2: the scenario "publish and use without a core change" (study 8.3, scenario 1): apply a `Capability`, publish an agent version, roll out, a plan uses it, the engine binary is unchanged; and "tenant isolation" (scenario 10).

## Stage 2 tasks to plan (for the plans to reference; not implemented here)

| Id | Task | Depends on |
|---|---|---|
| S2-1 | `Capability` resource: proto, store with row level security, Control API, CLI kind, MCP tool; an agent version pins capability version ids | Open point 1 (where the list lives), stage 1 |
| S2-2 | `releases.Compile` writes `capabilities[]` with contract and implementation; schema bump; the compile checks of decision 5 | S2-1 |
| S2-3 | The engine builds a run's catalog from the pinned release instead of the process registry; an unknown implementation type is `Blocked` | S2-2 |
| S2-4 | The mapping from an MCP tool definition to a capability contract (kind, retry safety, approval; owner-declared outcome and outputs) | Open point 4 |
| S2-5 | Goal-path provider for the implementation type `mcp` over the shared connection layer, under a goal-path provider key and with the goal path's policy question | S2-3, S2-4; the connection layer of ADR 0024 decisions 6 and 7 |
| S2-6 | The shared-mock scenario and the separation tests named under Verification | S2-5; the `react` tool path |
| S2-7 | Per-account execution policy as data (decision 8) | Open point 3 |

The order S2-1 to S2-6 is the `mcp` increment. Implementation types `http`, `agent` and `wasm` follow it and are not planned here.

## Open points

1. **Where the stage 1 list lives in the release** (a key of `settings`, or a top-level key and schema 5), and how an agent version states it in the Control API and the manifest. OPEN QUESTION; recommendation: a top-level key with a schema bump, so that stage 2 extends the same key from ids to full entries.
2. **Default when an agent names no capability.** OPEN QUESTION; recommendation: an empty list means no capabilities, and existing releases of an earlier schema keep the whole process catalog, as they run today.
3. Per-account execution policy (decision 8).
4. How an MCP tool becomes the implementation of a capability: the mapping of read-only to kind and retry safety, of `needsApproval` to the approval flag, and who declares the outcome (report D section 4, finding for T2). It is task S2-4 below and must be answered before the `mcp` increment is built.
5. Whether a developer sandbox release may allow the full catalog (`DESIGN-HTP-METHODS.md` question 5).
