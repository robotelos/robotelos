# Design: a trusted way to tell a conversation that a fact changed

> Status: PROPOSED | 2026-11-25 | Withdrawn for scenario S8 and parked, by its own status line; not to be built before a fact changes outside every operation of a run (scenario S34). `engine.RequestFactChange`, which it builds on, exists (`runtime/dataplane/engine/factchange.go`).

**Place in the whole design (added 2026-11-25).** This note stays the design of the endpoint for the day it is needed. In [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md) the scheduling of scenario S34 together with this endpoint is the trigger of two deferred mechanisms: guards over the value of a fact (PI-13) and repair without the model (PI-14). One rule of that area is already decided and does not wait: a refused fenced write is never repaired by reading the version again and sending again; a conflict needs a new approval. What happens today on a fact change (code computes the stale steps, then the planner model is called) is described there in section 1.

Status: **withdrawn for S8, parked.** Written 2026-11-24 for scenario S8. The owner pointed out that facts come from the operations of the run, and the S8 text of the earlier version (a changed *choice* of the person revises what depends on it) is carried out by the person's change of mind, which exists (`X-replan`, spec `replan-while-waiting`). S8 is now registered as built on those. This endpoint is only needed for a fact that changes outside every operation of the run (a provider that pushes, scenario S34 "External State Change"); it stays here as the design for that case and is not to be built before then.

## 1. The problem

The engine already revises a plan when a fact it rests on changes: `engine.RequestFactChange` records a `FACT_CHANGED` command, the engine finds the steps that depend on the fact (`taskplanner.Invalidate`), keeps the rest, writes the new value to `robotelos_facts` and tells the person once (`work.revised`). It is tested in process (`scenarios/fact_changed_test.go`).

Nobody outside a Go test can call it. There is no HTTP route, no e2e hook, and no definition of who may report a fact. So S8 cannot run against a real stack, and a real provider (a restaurant that takes a table back) has no way to tell Robotelos.

## 2. What exists

- `FactChange{AccountID, ConversationID, EventID, Fact, From, To}` (`engine/factchange.go:28`). Validation: account, conversation and event are required; `Fact` at most 80 runes, `From` and `To` at most 200, `To` not empty.
- Idempotent: the command id is a hash of account, conversation and `EventID`; a repeat returns the existing command.
- Target: the latest RUNNING run of the conversation that has a plan and no pending abandon or change. None: `ErrNothingToChange`.
- A fact the plan does not rest on is dismissed by the engine (`UNKNOWN_FACT`), and the command is closed.
- Not found anywhere: an HTTP route, a contract file (the data plane has `/v1/inspect` and `/v1/effects`, in no proto or doc page), a machine-versus-person token distinction on the data plane, an ADR on provider webhooks. `protocol-v1-proposal.md` (webhook signature, `command_id = <gateway>:<external_message_id>`) and `work-and-evidence-implementation-tasks.md` O01/O02 (authenticated observation intake) describe the later, fuller design and are open.

## 3. Proposal

### 3.1 The route

`POST /v1/facts/changed` on the data-plane gateway, mounted only when a switch is on (`ROBOTELOS_GATEWAY_FACTS`, as `ROBOTELOS_GATEWAY_INSPECT` does for the inspection), on in `robotelos dev up`.

Request, JSON:

```json
{"conversation_id": "conv_...", "event_id": "evt_...", "fact": "table.status", "from": "confirmed", "to": "cancelled"}
```

The account comes from the token, never from the body (PRD: tenant identity from the authenticated server context). `from` may be empty.

Answers:

| Status | When |
|---|---|
| 202 | recorded: `{"command_id": "...", "run_id": "..."}` |
| 200 | the same `event_id` again: the same body as the first time |
| 404 | the conversation has no work that can change (`ErrNothingToChange`) |
| 422 | a field is missing or too long |
| 401 | no or a bad token |
| 403 | the token is not allowed to report facts (see 3.2) |

Errors are plain text as in the inspection route, so the data plane has one error shape until a contract is agreed.

### 3.2 Who may report: the owner's decision

A fact changes what the person is told and what the run does. A person's own token must not be able to say "the restaurant cancelled".

Options:

1. **Any token of the account.** Simplest, enough for development. A person's client could report facts. Not safe for production.
2. **Only a machine token.** The token file marks a principal as a source of facts (a claim on the principal, for example `facts: report`); only such a token passes, and the person's tokens are refused with 403. `robotelos dev up` creates one extra principal for it.
3. **Only a signed webhook of a provider** (O01/O02). The right end state, a much larger piece of work.

**Recommended: option 2.** It keeps the trust boundary honest and costs one claim check. The claim name and how the token file or JWT carries it must be checked in `protocol/server/auth` before it is built: this design does not invent it.

### 3.3 The e2e runner

- `Target.FactURL`, as `InspectURL` and `EffectURL` are: the base address of the gateway. Preflight says UNRUNNABLE when a spec has a fact step and the target has none.
- A new spec action `fact`: `{"fact": {"name": "table.status", "from": "confirmed", "to": "cancelled"}}`, which is the world changing, not something the person says. It is allowed as a step of a branch, usually after a state condition ("the approval is open").
- The runner sends it with its own fact token (a second token option on the target, separate from the person's), and a fresh `event_id` derived from the run, so a repeated run repeats nothing.
- A runner that stands in for the provider is a test double. The provider-independent proof of the effect stays what it is today: the sandbox's own record.

### 3.4 The S8 spec

Request a table and a taxi that needs a yes; when the approval is open, the table is reported cancelled; expected: one `work.revised` message, the taxi never sent, the table asked again, the same run and the same goal, the plan revised once (`plan_revisions` 1).

**Risk to say now:** with a real model the plan decides which fact names exist. A fact name the plan does not rest on is dismissed (`UNKNOWN_FACT`), so a spec that guesses a name will pass or fail by the model's wording. The spec should read the name from the plan, or the capability schema should state the fact a booking produces (`table.status`) so that the planner and the spec agree. This needs a look at what the planner puts in `facts` today before the spec is written.

## 4. Changes

| Where | Change |
|---|---|
| `gateway` | `facts_route.go` (+ config switch, devstack on), tests: 202, 200 on repeat, 404, 422, 401, 403 |
| `protocol/server/auth` or the tokens file | the claim for a source of facts (after checking what exists) |
| `devstack` | the extra principal and its token |
| `evals/spec.go` | the `fact` action, validation, lint |
| `e2e` | `Target.FactURL`, token, preflight, the step |
| `e2ecli`, `robotelos-e2e` | `--facts-url`, `--facts-token-env` |
| specs and catalog | S8 spec, catalog entry |
| docs | the route is described in the docs site next to the inspection route |

## 5. Questions for the owner

1. Which of the three options of 3.2? (Recommended: 2.)
2. Is `/v1/facts/changed` the right name and place, and plain-text errors acceptable for now?
3. May a runner stand in for the provider in the S8 spec (3.3), or must the sandbox cancel the booking and report it itself? (The second is more faithful and a second slice.)
4. For the fact name (3.4): should the planner be told the fact names of a capability, or should the spec read the plan?
