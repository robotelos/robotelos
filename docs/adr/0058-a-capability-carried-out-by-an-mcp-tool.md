# ADR 0058: A capability of the product catalog carried out by an MCP tool

- **Status:** Accepted, 2026-12-26. The owner confirmed the ADR as a whole.
- **Implemented:** no. Checked against the code on 2026-12-25 (read, not run).
- **Date:** 2026-12-25
- **Scope:** How a compiled-in capability of the `goal_task` strategy is carried out by an MCP tool of the release (robotelos/robotelos#954). Not personal credentials, not the `react` strategy, not a stored capability graph.
- **Depends on:** ADR 0002, ADR 0019 (stage 2), ADR 0020, ADR 0024, ADR 0027 (typed ports).

## In short

**Problem.** The planner works with capabilities that have a typed contract, while outside systems offer their functions as MCP tools. The two did not meet, and the data models of different providers must not spread into the planner.

**Decision.** The contract of a capability stays in the product catalog, and a release pins the MCP server and tool that carry it out. A mapping for each provider translates into one data model of Robotelos. A result that does not fit is unknown, never failed, because a write may have happened. A tool counts as reading only if the release owner and the server both say so; everything else needs an approval.

## Context

The planner works with capabilities that have a typed contract: inputs, outputs, and whether the capability reads or writes. Outside systems increasingly offer their functions as MCP tools. In `goal_task` the two do not meet. The product catalog is compiled in (`runtime/dataplane/capabilities`), and MCP calls serve the `react` path.

The owner wants the assistant to work against real systems (robotelos/robotelos#961). Providers of the same thing, mail for example, have slightly different data models. Those differences must not spread into the planner, the ledger or memory.

[ADR 0019](0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) stage 2 already names `mcp` as an implementation type. It first needs the capability list of stage 1 and a `Capability` resource. Neither is built.

## Decisions

1. **The contract stays in the product catalog; the release pins what carries it out.** A release names, per capability, the MCP server and tool. An end customer can use an outside system only if the release integrates it. A capability backed by MCP is offered only if the release pins it, and the pin is frozen together with planning. The mapping is its own entry in the release, not part of `tools[]` ([ADR 0020](0020-two-execution-strategies-goal-task-and-react.md) decisions 3 and 10).

2. **Tools are never discovered at run time.** Importing tools from an MCP server at configuration time, to produce the same kind of contract, comes later and is not in this slice.

3. **Robotelos owns a provider-neutral data model per domain.** This harmonization layer is comparable to an application-level model such as Matter. A provider's model never shapes planner, ledger or memory.
   - The model is derived from the APIs of the providers actually used: what two real providers share.
   - It grows only by need.
   - It is not derived from standards. A standard matters only where it is the API a provider offers. IMAP may be such a case (not verified).

4. **Outputs are typed for the capability graph.** A contract names what each output is (a message, an event, a document, a person, a place, a point in time) with a port type shared across providers, and says how outputs relate (a message has a sender; an event has a holder and a span). A result binds to the next step by type, and matching types give the capability graph its edges ([ADR 0027](0027-typed-ports-derivation-and-progressive-disclosure.md)). A test reports a type nothing produces and a type with more than one producer (robotelos/robotelos#954).

5. **A mapping per provider is the normal case.** It is declarative where possible and a small adapter otherwise. The system may propose it at configuration time. A person confirms it, and it is frozen in the release. Optional features that a provider lacks are declared, so that the planner does not offer them. Each provider passes a conformance test: the same plan runs against two unrelated servers.

6. **A result that does not fit ends the step as unreadable.** This covers a missing required field. The state is `UNKNOWN`, never `FAILED`, because a write may have been applied ([PRD](../PRD.md): an ambiguous outcome stays `UNKNOWN`). Nothing is guessed. The engine already treats a capability result it cannot read this way (`RESULT_UNREADABLE`).

7. **The implementation limits what the contract may claim.** These limits hold whatever the compiled-in contract says.
   - A tool reads only if the release owner declares it read-only **and** the server's `readOnlyHint` says so. Otherwise it is a write. The hint is frozen in the pin.
   - Compile refuses a read (`QUERY`) contract on a tool that does not read in this sense.
   - A write pin forces `RequiresApproval`. Approval follows that field, not `Kind`: `restaurant.reserve` is an `ACTION` without it. *(Since robotelos/robotelos#874 the field is `Approval`, every `ACTION` declares it, and `restaurant.reserve` is `ALWAYS`; a write pin forces `ALWAYS`.)*
   - The read or write class and the approval are applied before the plan is compiled.
   - The pin also sets `RetrySafe`: true only for a reading tool. Most compiled-in actions carry `RetrySafe` true (platform writes set it false, `runtime/dataplane/capabilities/platform`), and the engine dispatches those again ([ADR 0019](0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) decision 5: no property the technology does not have).
   - A read whose answer is lost is retried only if it is retry-safe, at most three attempts, then `FAILED` ([ADR 0024](0024-react-on-the-operation-ledger.md) decision 4). This is about a lost answer. A result that arrives and does not fit is decision 6: `UNKNOWN`, never `FAILED`.
   - A write is never dispatched again. An unclear outcome is `UNKNOWN` ([ADR 0002](0002-engine-owned-progression-and-operation-ledger.md)).
   - A capability backed by MCP never uses a shared answer (`SharedAnswer`). One account's reading must never serve another.

8. **Related work stays where it is.** Per-account policy stays with robotelos/robotelos#945. Personal credentials stay with the connection issues and the proposed ADR 0060 ([pull request 942](https://github.com/robotelos/robotelos/pull/942), not merged).

9. **This is a narrower path than ADR 0019 stage 2.** It needs no `Capability` resource and no stage 1. ADR 0019 is not changed, and the later import of decision 2 leaves stage 1 open.

## Consequences

- The planner, the behavior tree and the ledger see an ordinary capability. The engine maps inputs and outputs and calls the tool.
- Outputs keep the typed ports of the contract ([ADR 0027](0027-typed-ports-derivation-and-progressive-disclosure.md)), whichever provider answers.
- Each new provider costs a mapping and a conformance run. A new domain costs a data model.
- The release format and its compiler checks change. Class, approval, retry safety and shared answers must come from the pinned implementation, not only from the compiled-in contract.
- The engine bounds lost capability reads only for watch cycles today (`maxReadAttempts`, `isWatchCycle` in `runtime/dataplane/engine`). The bound of three attempts for other capability reads is an engine change.
- A feature only one provider has is not usable until the neutral model grows.
- Read-only rests on two statements, the release owner's and the server's, and nothing verifies either. If both are wrong, a write runs without approval and may be repeated.

## Alternatives considered

- **ADR 0019 stage 1 and 2 in full, now.** Customers could publish their own capabilities. It needs a resource with store, API, CLI kind and MCP tool before the first real connector works.
- **Discovery at run time.** Rejected, as in ADR 0019: a run would not be reproducible, and a changed tool could change what a pinned release does.
- **A data model taken from standards.** Rejected: the adapters must use the APIs the providers offer, so a standard none of them offers adds a second translation.

## Open questions

- Where exactly the mapping sits in the release, and which schema version carries it.
- How optional provider features are declared.
- How `goal_task` classifies an MCP result with the error flag. For `react`, [ADR 0024](0024-react-on-the-operation-ledger.md) decision 3 records it as `SUCCEEDED` with the flag, and the 2026-12-13 amendment to decision 4 does not cover it.
- MCP servers that need credentials: `runtime/dataplane/mcpconn` refuses them today (an auth type other than `none`, or a secret reference). They wait for a secret resolver (robotelos/robotelos#333, #443).
