# ADR 0046: Workload-specific isolation profiles

- **Status:** Proposed, 2026-12-11. Not accepted by the owner. The four entries under "Agreed so far" are owner choices made in conversation on 2026-12-11; decisions 6 and 7 are proposed defaults that the owner confirms or changes at acceptance. Being Proposed, this ADR supersedes nothing: ADR 0001, 0014 and 0022 stay in force as written until it is accepted (see "Conflicts with accepted decisions").
- **Implemented:** no. Nothing of it is built. Documentation only (issue robotelos/robotelos#409, parent #389).
- **Date:** 2026-12-11
- **Scope:** Which minimum isolation each workload class needs, where it is placed (shared pool, on-demand sandbox, dedicated pool), how a level maps to a provider backend, and what admission does when no provider meets the minimum. Not what isolated code may do once placed (authorization: [ADR 0035](0035-fine-grained-authorization.md), Proposed; [ADR 0036](0036-party-access-to-agents.md), Accepted as direction; neither is built). Not the sandbox provider contract, the Substrate measurements or mid-run acquire failures (issue #413). Not the workspace-agent design (ADR 0022 decision 8).
- **Depends on:** ADR 0001, 0002, 0014, 0022, 0023.
- **Evidence:** read on 2026-12-11 on `main` at 6beafe65, nothing run: `docs/adr/0001-runtime-harness-host-and-durability.md:92`, `docs/adr/0014-shared-runtime-pools-no-workload-per-agent.md:17-19,25-26,37,39`, `docs/adr/0022-execution-providers-sandboxes-and-webassembly.md:17,19,21,29,31,35,49,53,69,70`, `docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md:22`, `docs/PRD.md:91,101,300`, and the PROPOSED inventory of issue #408, [trust-zones-and-principal-scope.md](../architecture/trust-zones-and-principal-scope.md) (`:18`, `:27`, `:33`, `:157`). The workload table of #389 section 2 is the input.

## In short

**Problem.** Agents run on shared pools ([ADR 0014](0014-shared-runtime-pools-no-workload-per-agent.md)), but how workloads inside a pool are kept apart was left open. A browser or code written by a model needs a stronger boundary than a trusted call to an interface.

**Options.**

- A sandbox for every execution
- All customer code in the shared process
- A level chosen by where the code comes from
- A minimum level for each class of workload (chosen)

**Decision.** There is a ladder of levels: `shared`, `process`, `gVisor`, `microVM`, and `dedicated` for tenants who need pools of their own. Each class of workload has a minimum level, and admission never uses a lower one. A sandbox is started only for work that needs a shell, a network or native code.

## Context

ADR 0014 accepted shared runtime pools and left the isolation inside a pool open: "Isolation inside a shared pool must be defined (process, sandbox or actor) and tested; this ADR does not define it" (`0014:25`), and the pool backend "must reconcile with ADR 0001's one actor per run default" (`0014:26`, still open at `0014:39`). This ADR fills that gap.

ADR 0022 then placed the stateful sandbox behind `agent.run` only (decision 1, `0022:17`; decision 7, `0022:29`), split customer code by **origin** (customer Wasm in a wasm worker role, agent-generated or hostile code in a Substrate actor, `0022:21`), and left workspace agents, coding and browser, to their own ADR (decision 8, `0022:31`; open point 3, `0022:69`).

Issue #389 asks for one placement per workload class (its section 2 table) and for admission that never silently downgrades isolation. The PRD asks for an execution-provider seam with shared workers and isolated sandbox or actor execution (`docs/PRD.md:91`), excludes a dedicated process or Pod per AgentExecution by default (`docs/PRD.md:101`), and offers isolation tiers for stronger tenant needs (`docs/PRD.md:300`). The #408 inventory finds no run workspace in the code (`trust-zones-and-principal-scope.md:157`), treats isolation between Substrate actors as an assumption (`:18`, `:33`), and shows the shared engine claiming runs across accounts (`:27`).

## Agreed so far (2026-12-11)

The owner chose in conversation on 2026-12-11:

1. **(2026-12-11) A named ladder of minimum isolation levels:** `shared`, `process`, `gVisor`, `microVM`, `dedicated`. The minimum is fixed per workload class, each level maps to provider backends, and admission never substitutes a lower level.
2. **(2026-12-11) Customer Wasm and untrusted extensions are split by capability.** Pure-function Wasm stays in the wasm worker role (ADR 0022 decision 3). Anything that needs a shell, network or native code runs in an on-demand sandbox.
3. **(2026-12-11) Browser automation is placed now** as a browser sandbox profile with protected profiles and credentials, marked TARGET and unverified. Building it still needs the workspace-agent ADR (ADR 0022 decision 8, open point 3). Decision 5 states how the two fit.
4. **(2026-12-11) `AgentRuntimePool` is the placement unit.** A Substrate atespace is only a backend mapping. An actor per execution is used only for sandboxed work. This revisits ADR 0001 line 92.

Nothing else here is agreed. Decisions 6 and 7 are proposed defaults, labelled so.

## Conflicts with accepted decisions

These need an amendment of the accepted ADR when this ADR is accepted; this Proposed ADR makes none of them.

- **ADR 0001 line 92** defaults the Substrate proof to one actor per active AgentRun. Under agreed choice 4 and decision 3 an AgentRun of a shared-level workload runs in a shared pool with no actor; an actor is acquired only for sandboxed work.
- **ADR 0022 decision 1 (`0022:17`) and decision 7 (`0022:29`)** put `hosts.ExecutionHost` behind exactly one provider family, agent runs behind `agent.run`. Sandboxing a shell command, a native extension or a browser session that is not an `agent.run` child run widens that family. Whether such work is modelled as an `agent.run` child (no conflict) or as a second family (conflict) is open point 1.
- **ADR 0022 decision 3 (`0022:21`)** splits customer code by **origin**: customer Wasm to the wasm worker role, "agent-generated or hostile code" to a Substrate actor. Agreed choice 2 splits by **capability**. The two disagree on agent-generated pure-function Wasm: by origin it goes to a Substrate actor, by capability to the wasm worker role. This ADR proposes the capability rule (decision 4). Row 2 of the #389 table ("generated code, shell, untrusted extensions" to an on-demand sandbox) against `0022:21` is resolved by the same choice.
- **ADR 0014 decisions 4 and 5 (`0014:18-19`)** let a dedicated pool run a customer-supplied image that a release pins. Row 2 forbids that: a customer-supplied image is untrusted native code and needs a sandbox level, so a dedicated pool alone no longer suffices for it (decision 2). This is a real conflict, not a clarification, and accepting this ADR amends ADR 0014 decisions 4 and 5 for that case.
- **Kept, not in conflict:** the rest of ADR 0014 decision 4 (`0014:18`, a dedicated pool is a placement profile on the same `AgentRuntimePool`) and ADR 0022 decision 10 (`0022:35`, a shared atespace and one per dedicated-pool account).

## Decision (proposed)

1. **Ladder of minimum isolation levels.** A minimum names the boundary that must stand between a workload and code or data of other principals:

   | Level | Boundary | Backend mapping (provider-specific, unverified) |
   |---|---|---|
   | `shared` | Goroutines in a shared trusted process of a shared pool. Logical isolation only: authorization, RLS, scope checks | A replica of a shared `AgentRuntimePool` |
   | `process` | A separate OS process with no database role, no secrets and no egress except its reply (`0022:21`) | The wasm worker role of the data-plane binary (TARGET, not built) |
   | `gVisor` | A userspace kernel between the workload and the host kernel | A Substrate actor of the gVisor (`runsc`) sandbox class, through `hosts.ExecutionHost` |
   | `microVM` | Hardware virtualization | A Substrate actor of a hardware-virtualized class (Kata or Cloud Hypervisor), on nodes with virtualization |
   | `dedicated` | Pool tenancy: replicas serve named accounts or agents only | An `AgentRuntimePool` restricted to named accounts or agents (ADR 0014 decision 4) with an atespace of its own (ADR 0022 decision 10) |

   `shared` < `process` < `gVisor` < `microVM` is an order on the boundary around code: a higher level satisfies a lower minimum. `dedicated` is a tenancy level, not a code boundary: **a dedicated pool never satisfies a `process`, `gVisor` or `microVM` minimum** (it holds the same trusted process with every credential the engine holds, `0022:21`), and a sandbox never satisfies a `dedicated` minimum. A class may need both (for example generated code of a regulated account: `gVisor` inside the account's own atespace).

2. **The minimum per workload class** (the table of #389 section 2; one placement and one recommended minimum per row):

   | # | Workload class (#389) | Placement | Recommended minimum | ADR that sets it |
   |---|---|---|---|---|
   | 1 | Customer service, RAG, deterministic planning, trusted API calls | Shared `AgentRuntimePool`; effects through trusted adapters in the engine trust zone | `shared` | ADR 0014 decision 1 (placement); this ADR (minimum) |
   | 2 | Generated code, shell, untrusted extensions (including customer-supplied images and native plugins) | On-demand sandbox: a Substrate actor through `hosts.ExecutionHost`, acquired per bounded execution, enforced resource and network limits | `gVisor` | This ADR (decision 4); ADR 0022 decision 7 for the actor behind `agent.run` |
   | 3 | Browser automation | Browser sandbox profile: an on-demand sandbox per session with protected browser profiles and credentials (TARGET, unverified) | `gVisor` | This ADR (decision 5); building waits for the workspace-agent ADR of ADR 0022 decision 8 |
   | 4 | Regulated enterprise or stronger tenant isolation | Dedicated `AgentRuntimePool` restricted to the account, with its own atespace | `dedicated` | ADR 0014 decision 4 and ADR 0022 decision 10 (placement); this ADR (minimum) |

   Carve-out from row 2 by agreed choice 2: a **pure-function** Wasm module (no shell, no network, no native code; `0022:19`) is placed in the wasm worker role at minimum `process`, set by ADR 0022 decision 3 (`0022:21`) for customer Wasm and by this ADR's decision 4 for agent-generated Wasm. Wasm gets no network there (`0022:19`, `0022:49`); a module that needs network or effects is row 2. A class combining rows 2 or 3 with row 4 needs both minimums (decision 1).

   **Work that needs a sandbox is never placed in the shared pool by default.** No configuration default, fallback or capacity rule puts row 2 or row 3 work, or a customer Wasm module, into a `shared` process.

3. **`AgentRuntimePool` is the placement unit (agreed choice 4).** Admission selects a pool; a Substrate atespace, a sandbox class or a node pool is the backend mapping of that pool and never a Robotelos placement or identity. An actor is acquired per execution only for work whose minimum is `gVisor` or `microVM`; a `shared`, `process` or `dedicated` workload gets no actor. The actor ID stays a provider reference, never an AgentExecution or effect identity (AGENTS.md, ADR 0001).

4. **Customer code is split by capability (agreed choice 2).** The class is decided by what the code can do, not by who wrote it: pure function (Wasm, `wasip1`, JSON in and out, no host functions) goes to `process`; shell, network, native code, or any host interface beyond the harness message set goes to row 2. Credentials and database roles never enter either place; an untrusted workload that needs a third-party API reaches it through a mediated capability, not a token (#389 section 3; not designed here).

5. **Browser automation (agreed choice 3).** The browser sandbox profile is placed now so that admission can refuse a release that asks for it where no provider offers it. It stays TARGET and unverified. Reconciliation with ADR 0022 decision 8: this ADR sets only the profile's placement and minimum; the session lifecycle, workspace persistence, the checkpoint Operation and profile storage stay with the workspace-agent ADR that ADR 0022 decision 8 requires, and nothing of the browser path is built before that ADR is accepted.

6. **Static admission refuses, never downgrades, never queues (proposed, owner to confirm at acceptance).** When no provider registered with the data plane offers the minimum of a release's class, the release is refused at admission with a named reason and reported as `Blocked` through fleet sync (ADR 0023 decision 2, `0023:22`). Admission never selects a lower level and never parks the work to wait for a provider that may appear. A failed acquire in the middle of a run (capacity, provider outage) is ledger work: the acquire intent is recorded before the call (ADR 0002), an ambiguous outcome is `UNKNOWN`, and the design is left to issue #413.

7. **Regulated tier is a placement profile now (proposed, owner to confirm at acceptance).** Row 4 is met by a dedicated `AgentRuntimePool` and atespace (ADR 0014 decision 4, ADR 0022 decision 10). A separate tenant deployment (own data database or PostgreSQL cluster, `docs/PRD.md:300`) is deferred to its own decision.

8. **Residual risk is stated, not hidden.** Row 1 shares a trusted process across principals. A compromised shared trusted process has a larger blast radius than a dedicated boundary: it reaches every account the process serves (the engine claims runs across accounts, #408 inventory `:27`). Row 4 exists for threat models that do not accept that risk.

## Alternatives considered

- **A sandbox for every execution (actor per run, ADR 0001 line 92).** Rejected for rows 1 and 4: it couples execution identity to compute, which `docs/PRD.md:101` excludes by default, and Substrate gives no density benefit for an idle actor without suspend (`0022:53`; idle and suspend behaviour is an unverified assumption, issue #413).
- **All customer code in the shared engine process.** Rejected: the engine holds every account's credentials (`0022:21`).
- **Split customer code by origin (ADR 0022 decision 3 as written).** Not chosen: origin is not observable at admission for an uploaded module, and a generated pure function has no more reach in the wasm worker role than a customer one. Kept as the rule until this ADR is accepted.
- **A dedicated pool as the answer to untrusted code.** Rejected: tenancy separates accounts, not code from the credentials of its own process (decision 1).
- **Downgrade or queue when no provider meets the minimum.** Rejected: a silent downgrade breaks the guarantee, and a queue hides a configuration error that ADR 0023 decision 2 wants reported at admission.
- **A per-tenant deployment for the regulated tier now.** Deferred (decision 7): more infrastructure than the slice needs.

## Consequences

- Each workload class has one placement and one minimum a reviewer can check against the table in decision 2.
- A release, capability or agent must carry its workload class or minimum. Where it is declared (capability metadata, release, rollout) is not designed (open point 2).
- Fleets advertise which levels their providers offer; admission compares. Advertising is not designed.
- An API-only workload needs no sandbox and no Kubernetes beyond the pool; Substrate stays optional.
- Accepting this ADR requires amending ADR 0001 line 92, ADR 0014 decisions 4 and 5 (customer-supplied images) and ADR 0022 decisions 1, 3 and 7 as listed above.

## Not verified

- Every backend mapping in decision 1. Substrate's sandbox classes, their isolation and its idle release (suspend and resume, worker release of an idle actor) are an **unverified assumption** until issue [#413](https://github.com/robotelos/robotelos/issues/413) measures them (ADR 0022 open point 4, `0022:70`; `0022:53`; the #408 inventory `:18`).
- Whether a browser runs under gVisor in a Substrate actor with acceptable behaviour.
- The wasm worker role, the on-demand sandbox for non-`agent.run` work and admission by level do not exist.
- Authorization of what placed code may do rests on ADR 0035 (Accepted) and ADR 0036 (Accepted as direction); neither is built, and the engine's capability policy allows everything today (#408 inventory `:27`).

## Open points

1. Is sandboxed non-agent work (a shell command, a native extension) an `agent.run` child run, keeping ADR 0022 decision 1, or a second sandbox provider family, amending it?
2. Where the workload class or minimum is declared, and who may set it (a customer must not lower it).
3. Should browser automation (row 3) need `microVM` instead of `gVisor`, given it renders hostile content next to session credentials?
4. Decisions 6 and 7: the owner confirms or changes the proposed defaults at acceptance.
5. Whether "dedicated" stays a rung of one ladder (agreed choice 1) or is written as a separate tenancy axis, as decision 1 reads it.
