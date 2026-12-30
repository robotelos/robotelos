# ADR 0024: ReAct on the Operation ledger: mapping, serving connections, secret resolver, lease handling

- **Status:** Accepted, 2026-11-25: decisions 1 to 4 and 6 to 8 by the project owner's answers Q2, Q5, Q6, Q8, Q9, Q10b, Q12 and Q13 to the ReAct plan; decisions 5 (design note D3) and 9 (design note D2) by the project owner in the fix round of the same day (they were recorded as Proposed until then); decision 10 (trace shape, D4-fix) by the project owner in the fix round.
- **Implemented:** no. Nothing of the `react` runtime exists. The tables it uses exist, except `serving_connections`. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): waiting runs no longer count toward a limit of five open runs, because that limit goes (decision 6).
- **Scope:** How a run of the `react` strategy is stored and recovered, where the address and the credential of an MCP server come from on the data plane, and how a run behaves under the engine's lease. Not who owns the loop (ADR 0021), not delegated user credentials (ADR 0025).
- **Depends on:** ADR 0002 (Operation ledger, fencing, `UNKNOWN`), ADR 0005 and ADR 0016 (secret references), ADR 0013 (data database, release store), ADR 0020, ADR 0021.
- **Supersedes:** the paragraph "Storage (decision of 2026-11-22)" of ADR-MA-005. See "What changed".
- **Evidence:** read on 2026-11-25, nothing executed: `db/migrations/20261113130000_goals_and_engine.sql`, `20261118120000_engine_waits.sql`, `20261118130000_engine_commands.sql`, `20261125100000_waits_per_run.sql`, `20261113120000_durable_dispatch.sql`; `db/data/migrations/` (seven files); `runtime/dataplane/engine/engine.go` (lease, `maxModelAttempts`, `insertOp`), `approvals.go` (`DefaultApprovalTTL`), `types.go` (`ErrRefused`); `fleet/types.go` (`Connection`, `Item.Connections`); `releasestore/releasestore.go`; `runtime/controlplane/internal/mcpservers/spec.go` (`authHeaders`); `protocol/server/approvals.go`. Facts cited as "plan fact n" were read by the planner of `REACT-STRATEGY-PLAN.md` section 2 and not re-read here. The reports cited as "report A" to "report E" and the final review are the historical records in [`consolidation-2026-11-25/`](../architecture/robotelos-agent/consolidation-2026-11-25/); their numbers were transcribed from extracted text and need a spot check before they are quoted elsewhere.

## In short

**Problem.** An earlier decision put ReAct on legacy scaffold tables, which have no fenced decisions and are marked not to be extended.

**Options.**

- The legacy tables
- New ReAct tables
- The engine's own tables

**Decision.** A `react` run is an ordinary engine run on the engine's tables; no table is added. Each harness message maps to an Operation in the ledger, which also covers serving connections, resolving secrets and lease handling.

## Context

ADR-MA-005 decided on 2026-11-22 that the ReAct runtime "uses the data-plane tables that are already deployed (`robotelos_executions`, `robotelos_dispatch_outbox`, `robotelos_engine_operations`, `robotelos_pending_approvals`, `robotelos_agent_turns`, `robotelos_conversation_events`) and adds no ReAct-specific table", and left open "which of them carries which step". Two of those tables, `robotelos_executions` and `robotelos_dispatch_outbox`, belong to the earlier execution scaffold (`20261113120000_durable_dispatch.sql`), which `docs/README.md` lists as legacy that must not be extended. The owner's answers of 2026-11-25 are the missing design, and they name different tables.

An MCP server's address and credential reach the fleet and stop there (VERIFIED): `fleet.Item.Connections` carries, per server, how the environment reaches it and a `SecretRef`; `releasestore.Writer.Activate` does not store them, no migration of the data chain has a table for them, and the data plane has no secret resolver. The control plane builds authentication headers in an unexported function.

The engine's lease is set at the claim only, 75 s by default, and is not extended while a run is processed. A re-claimed Operation found in `DISPATCHING` becomes `UNKNOWN` (plan fact 12).

## Decision

1. **A `react` run is a run of the engine on the engine's tables.** It uses `robotelos_engine_runs`, `robotelos_engine_operations`, `robotelos_engine_waits` and `robotelos_engine_commands`. No engine table is added. The legacy scaffold tables are not used.

2. **Mapping of the message set (ADR 0021) onto Operations.**

   | Request | Operation key | `kind` | `capability` | Notes |
   |---|---|---|---|---|
   | `Model` | `m<k>` | `model` | `model.step` | The input chains over the ledger (step number, release digest, the keys and result digests of what came before), so `requested_digest` is the replay match. The model request is rebuilt from the ledger at dispatch. Token usage is written to the Operation's `usage` column, never into `result` (see below) |
   | `Invoke` | `m<k>/t<i>` | `capability` | `mcp` | The input freezes the server and tool pins, `read_only`, the deadline, the arguments and the call id. Idempotency key `run_id/op_key`, as for every Operation |
   | `Invoke`, never sent | `m<k>/t<i>` | `capability` | `mcp` or `skill.fetch` | Inserted already settled: `FAILED` with a reason code from a closed set, or `SUCCEEDED` for `fetch_skill`. Attempt 0 shows that nothing was sent |
   | `Yield` | `r/approval/m<k>/t<i>` and a wait row with `node_key = m<k>/t<i>` | `capability` | `conversation.ask_approval` | The tool Operation is created only after the approval |
   | `Emit` | `r/say/m<k>` | `capability` | `conversation.say` | The final answer, once |

   The planner of the goal path also writes keys of the form `m<n>` with capability `planner`. A query over the ledger therefore filters on `capability`, never on the key prefix. Step numbers are compared as numbers.

   The five capability values of the table are the reserved keys of the `react` strategy in the engine's provider map; no capability of the goal path may take one (ADR 0020 decision 10).

   **Token usage lives in a column.** The usage a provider reports for a model call is stored in an additive, nullable column `usage` of `robotelos_engine_operations`, for the model Operations of both strategies, and one statement over that column gives the tokens of a run of either. It is not a member of `result`: the planner's result is handed on raw and decoded strictly (`runtime/dataplane/engine/planning.go`, `taskplanner/answer.go` with `DisallowUnknownFields`), so an extra member would break planning. The field names are fixed once in `docs/architecture/measurement-design.md`. Absent usage is recorded as absent, never as zero.

3. **A failed tool call is a tool result, not the end of the run.** A tool that is not in the release, is outside the active skill's permit list, has invalid arguments or was rejected by the person is settled as `FAILED` with its reason code, and the model is told. A result that the server marks as an error is `SUCCEEDED` with the error flag.

4. **`UNKNOWN` follows ADR 0002, without a lookup.** MCP has no lookup by idempotency key. A call that was sent and then timed out or lost its stream is `UNKNOWN`. If `read_only` is frozen in its input it is authorized again under the same key, at most three attempts, then `FAILED`. Otherwise the run stops, the person is told, and nothing is sent again. A writing call is never re-dispatched and exactly-once is never claimed. A call that was not sent (egress policy, no connection, no secret, connect failure) is `engine.ErrRefused` and `FAILED`.

   *Amendment of 2026-12-13 (owner decision, robotelos/robotelos#405):* the MCP client counts a tool call as refused only when the server answered that the tool did not run: HTTP 401 or 403 on the call itself, or a JSON-RPC error with the code -32700, -32600, -32601 or -32602. Every other failure after the call was sent, including -32603, server-defined codes and HTTP 5xx, is `UNKNOWN`. A tool result that carries the error flag is an answer of the server and is not covered by this rule. Known limit: a server can still answer -32602 after it applied an effect; such a call is recorded as refused.

5. **One external call per claim (D3, accepted by the owner on 2026-11-25).** Within the owner's answer Q9 ("startup check only; a heartbeat is later") the executor gives the claim back after every model or tool call, so one claim covers at most one external call. The engine role refuses to start with `react` enabled when the lease is shorter than the longest model timeout or tool deadline plus a margin. There is no heartbeat in round one; it is a precondition of the remote harness (ADR 0022).

6. **Serving connections.** A new table `serving_connections` in the data chain holds one row per (account, agent, environment, release, server), written by the fleet agent's release writer when it activates a release and removed when the release is unloaded. The table, the secret resolver of decision 7, the client library and the runner that performs one call are the connection layer that both strategies share (owner decision O14, ADR 0020 decision 9); a goal-path capability implemented by an MCP tool reads the same row (ADR 0019 decision 3a). Rows of a release stay while the release may be pinned by a conversation. It follows the rules of the release store: row level security on the account, and the writer role may do nothing else.

7. **Secret resolver.** The row holds a secret **reference**, never a value (ADR 0005, ADR 0016). The credential is resolved in the engine only, per call, through a resolver interface whose first implementation reads one file per reference under a mounted directory and reads it again on every call, so a rotated secret or a new connection is used without a restart (ADR 0023 decision 1). The header for the server's authentication type is built by the function the control plane uses today, moved to the shared client package.

8. **No MCP session cache and no discovery at run time.** One session per call. Tool definitions are pinned in the release; a server that has drifted answers with an error result. A cache is decided by a measurement (study benchmark B3).

9. **Approvals: one obligation per waiting tool call, no queue across runs (D2, accepted by the owner on 2026-11-25).** An approval is a `robotelos.obligation` plus a `robotelos.surface`, raised through an exported function of `protocol/server`; the engine's wait TTL is the authority for expiry and the obligation carries the same instant; the person answers the obligation by its digest, and no interpreter reads a yes or no. A new message while an approval is open is a new run, and the approval stays open. Within one run approvals are asked one at a time in the order of the tool requests. Several approval cards can therefore be open in one conversation, each run with its own card, and a waiting run counts toward the limit of five open runs. The labels of an approval surface are fixed English strings in `protocol/server/approvals.go` today, a known deviation from the rule against natural-language text in code; the owner decided codes with client-side localisation (O12-fix, ADR 0020 consequences).

10. **One trace per run, with links between attempts (D4-fix, owner, 2026-11-25).** Each run gets a run-level trace context, created when the run is submitted. The span of every claim is a child of it, and the span of every Operation under its claim. Each attempt of an Operation records its span context, so that a retry links to the attempt before it; this needs one additive, nullable column for the span context on `robotelos_engine_operations` (additive and forward-only, so within the standing rule for migrations). The run row's existing `traceparent` stays what it is: the link from the run to the trace of the request that started it. No tool, server, model or account name is a metric label. This replaces the built convention (VERIFIED in `runtime/dataplane/engine/telemetry.go`: each claim is a root span `robotelos.run.process` linked to the request trace) and the proposal of design note D4 to keep it. The change is in the engine's telemetry, which the runs of both strategies use.

## What changed against ADR-MA-005 of 2026-11-22

| 2026-11-22 | 2026-11-25 |
|---|---|
| Uses `robotelos_executions` and `robotelos_dispatch_outbox` | Not used: they are the legacy scaffold. The run is a row of `robotelos_engine_runs` |
| Uses `robotelos_pending_approvals` | Approvals are waits of the engine (`robotelos_engine_waits`, kind `APPROVAL`, one open per run and node since `20261125100000_waits_per_run.sql`) and obligations in the conversation |
| Uses `robotelos_engine_operations` | Unchanged, and now with the mapping of decision 2 |
| "Adds no ReAct-specific table" | Still true for the engine. One table is added to the release store, `serving_connections`; it is not ReAct-specific in content (it is the deployed connection of a release) but `react` is its first reader |
| "Which of them carries which step is still to be designed" | Designed: decision 2 |
| Nothing on credentials | Decisions 6 and 7 |

The rest of ADR-MA-005 stands and is carried by ADR 0021: Genkit for one model step with returned tool requests, no framework-owned continuation, skills explicit and pinned.

## Alternatives considered

- **The legacy tables of the 2026-11-22 decision.** Rejected by the answers of 2026-11-25: the scaffold is not the ADR 0002 engine, has no fenced decisions and is marked not to be extended.
- **New ReAct tables (a step table, a tool-call table).** Rejected (Q2): the ledger already holds intent before dispatch, the replay match, attempts and outcomes; a second store would need its own recovery rules.
- **Extend the lease in fenced commits while a run is processed.** Not chosen (D3, owner): it is a heartbeat by another name and touches the goal path. Its cost against decision 5 is not measured; decision 5 costs one more claim statement per external call.
- **Resolve credentials in the gateway or cache them in the engine.** Rejected: the engine is the Broker (ADR 0002 decision 5), and a cached credential would need a restart or an invalidation path after a rotation.
- **A queue of approvals per conversation, one card at a time.** Rejected (D2, owner): it needs a new wait state and a wake-up rule. Not built or measured.
- **Linked traces per claim, identified by run id and attempt number** (design note D4, the built convention). Rejected by the owner (D4-fix) for traceability: a run could not be opened as one trace, and nothing joined a retry to the attempt it repeats. It needed no column.

## Consequences

- The run of either strategy is inspected, purged and audited through the same tables (ADR 0026).
- The engine role needs the secrets directory and the egress policy as platform configuration, validated at start.
- A run that makes ten model calls is claimed at least ten times; the 256-step guard of one claim is never reached.
- The generic loop of the goal path stops a run on a `FAILED` capability Operation; the executor does not, so it has its own handling of `UNKNOWN` and does not call the goal path's reconcile, which reads the plan (plan facts 9, 10).
- `serving_connections` is the first data-chain table that is not a release or a pointer; the fleet agent's writer role gains insert and delete on it and nothing else.
- Two additive, nullable columns are added to `robotelos_engine_operations`: `usage` (decision 2) and the span context of the attempt (decision 10). Both are forward-only and delete nothing.
- A stopped run is reported by the narrator; when the narrator model cannot write, the code falls back to fixed sentences today (`runtime/dataplane/narrator/narrator.go`), which a `react` run inherits. The owner decided a fact code localised by the client in their place (O12-fix); until then this is a known deviation.

## Verification

To build with the slices of the ReAct plan (none exists): scenarios on PostgreSQL with a real MCP mock and a scripted model for one tool call (the tool Operation is committed `AUTHORIZED` before the call), a tool that is not in the release (attempt 0, zero calls at the mock), crash and restart around a writing call (`UNKNOWN`, the run stops, one call at the mock), the step limit, an approval answered by digest, and a rotated secret used without a restart. pgTAP for `serving_connections`: the writer role cannot read or write anything else, and an account cannot read another account's rows. Each slice ships a telemetry test that no argument, result, prompt or secret appears in a span, metric or log. For decision 10: a test that all spans of one run, across two claims and a restart, share one trace id and descend from the run-level context; that the second attempt of an Operation carries a link to the span of the first; and that the request trace is reachable through the run row's `traceparent`. For the usage column: one SQL statement over `usage` returns the scripted totals for a `react` run and for a goal run.

## Open points

1. ~~Decisions 5 and 9 await the owner's confirmation.~~ Confirmed on 2026-11-25.
2. A release that names a model provider or key the process did not configure: per-request provider selection depends on spike SP3 of the plan; until then such a release is `Blocked` (ADR 0023 decision 2).
3. Whether Genkit passes a tool's full JSON Schema to the provider unchanged (spike SP1). If not, tool schemas are reduced to a documented subset.
4. Where the run-level trace context of decision 10 is kept between claims: the owner's decision names the column on the Operation only. OPEN QUESTION; recommendation: one more additive, nullable column on `robotelos_engine_runs`, written at submit, beside the existing `traceparent`.
5. The retry bound of three for `UNKNOWN` read-only calls should be the same rule as the bounded retry of the goal path (report D, card D9); the two are not yet one constant.
