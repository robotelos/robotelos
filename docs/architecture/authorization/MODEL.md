# Authorization relationship model

> Status: PROPOSED | 2026-11-30 | Not used by the product; OpenFGA is not run. The model tests pass with `fga` v0.9.0 and its embedded server. Roles, personal scope and conversation rules were read from the code; nothing else was verified.

[model.fga](model.fga) states the target relationship semantics, and [model.fga.yaml](model.fga.yaml) holds the cases. The pair is meant
to be used if OpenFGA is adopted, and as conformance cases for the native provider until then. No harness runs the cases against Go code yet.

## How to run

From the repository root:

```
go run github.com/openfga/cli/cmd/fga@v0.9.0 model test --tests docs/architecture/authorization/model.fga.yaml
```

No server or database is needed. The command is not part of `make check`.

## Sources

| Rule | Source |
|---|---|
| Roles and permissions | `role_permissions` inserts in `db/control/migrations/`; `runtime/internal/controlplane/core/core.go`. `agents.delete` was removed (`20261119130000`). `invites.manage` exists in SQL only. |
| Invoke right `agents.invoke` | PROPOSED name and relation; no counterpart in the code. Decided on 2026-11-30 that a separate invoke right is needed ([ADR 0035](../../adr/0035-fine-grained-authorization.md)); who holds it by default is **not agreed**. |
| Personal agents | `20261118370000_agents.sql` (row level security). Visibility `public`/`internal`: ADR 0023, not enforced in code. |
| Conversations | `protocol/server`: `participants.go` (roles), `session.go` and `commands.go` (only joined participants), `commands.go` (observers may not speak), `approvals.go` (responders). |

## Types

Marked PROPOSED means the code has no such concept.

| Type | Meaning |
|---|---|
| `user` | A person. |
| `service_account` | PROPOSED. A non-human holder of an account role. |
| `agent` | A team or personal agent; also a conversation participant. PROPOSED `can_invoke`: the agent is in the user's scope and the user holds `agents_invoke` in its account. `can_address` is `can_invoke` and `public`. PROPOSED `itself` (`self` is a reserved word): the agent is the acting agent. |
| `task` | PROPOSED. One execution; the subject of memory and artifact scope. |
| `fleet` | PROPOSED. A workload related to its own fleet only. |
| `account` | The tenant: five roles and one relation per permission (`agents.read` is `agents_read`). `member`, `author` and `admin` are helpers. |
| `mcp_server`, `tool` | `can_manage` is `mcp.manage` (authors only). PROPOSED `can_run`: `agents_invoke` in the server's account; the code has no per-user permission for a tool call in a run. `can_run` alone does not allow a call. |
| `release_capability` | PROPOSED. Entry `<release>/<tool>` of a release's capability list, linked to the release's `agent`. `acts_as`: that agent is the acting agent. |
| `task_grant` | PROPOSED. Grant `<task>/<tool>`. The checked subject is the invoking user. |
| `conversation` | Roles `owner`, `member`, `guest`, `observer`; agents are `participant`. A tuple exists only while joined. |
| `obligation` | `can_answer` needs a named responder who is joined. As in the code, no role check: an observer who is a responder may answer. |
| `shared_memory`, `artifact` | PROPOSED. A user needs the conversation and account membership; a task needs the scope tuple and the same account. |

## Tool invocation

`can_invoke` on `task_grant` needs all of: a holder tuple that has not expired, a listed release capability, the user's current `can_invoke`
on the agent of that release, the user's current `can_run` on the tool, an `actor` tuple bound to the acting agent, the capability's
agent being the acting agent (`acts_as from capability`), and either `root` or a
parent grant that is itself `delegable`.

**Who this covers.** `from account` means account members (and the PROPOSED service account) only. Customers are not modelled yet
([ADR 0036](../../adr/0036-customer-access-to-agents.md), [customer-access.md](customer-access.md)). A customer path, if added to the
model, would be at `can_invoke`; `mcp_server#can_run` also asks
`agents_invoke from account`, so that design has to cover it as well.

**Default holders (not agreed).** All five roles hold `agents_invoke` in the model. This matches today's code, which has no per-user check,
but it includes reporter and operator.

A check has one subject. For the user's permission to be part of the same check, the subject is the user, and the task is part of the
object id. The application builds that id from the trusted task, and supplies `current_time` and `acting_agent` from trusted state.
Values stored in a tuple's condition context take precedence over request values.

Expiry and agent binding are two tuples (`holder`, `actor`) so that a child is checked against its parent's expiry and tool, but not
against the parent's agent. `acts_as` is likewise asked at `can_invoke` only.

`itself` and `actor` read the same request `acting_agent`, each with its own tuple context. `acts_as` takes the agent from the capability
entry, so there is no second copy of it on the grant. `actor` is now partly redundant; whether to keep it is **undecided**.

## What stays in Robotelos

OpenFGA cannot express these, or this model does not try to:

- atomic call counts and budgets;
- fencing of attempts;
- a one-time approval bound to the argument digest, its version and expiry;
- tenant isolation of stored rows (row level security);
- consistency of a decision with the dispatch it permits: the relationship store is not in the same transaction, and OpenFGA offers no consistency token;
- conversation command rules that depend on state (group only, the last owner, an invitee accepting, anyone leaving);
- rollout selectors that choose which members reach a team agent;
- the account execution policy, one of the four terms of the effective right ([README](README.md) section 5.3): it is not modelled.

## Invariants for whoever writes tuples

**Except where an item says otherwise, no test covers these.** The model accepts a violating tuple.

1. A `parent` link goes to a grant of the parent task, for the same tool, the same invoking user and the same account. A wrong tool or account widens the child; a wrong user only denies (tested).
2. A child grant never gets `root`.
3. A grant's `capability` belongs to the release pinned for the bound agent, and its tool belongs to the account of the task. The model checks that the capability's agent is the acting agent (tested), but not the release: an entry of another release of the same agent passes (not tested). It does not check the tool's account: the cross-tenant case denies only because the user has no role in the other account; **a user who holds `agents.invoke` in both accounts would pass**.
4. An agent has exactly one `account`, and exactly one of `team_scope` or `personal_owner`. Release, server, tool and obligation each have one parent link.
5. A release capability entry has one `tool` and one `agent` (the agent of its release); `listed` is written only while the release lists it.
6. Role tuples follow `accounts_memberships`, and are deleted when a membership ends. Conversation tuples are deleted on leave or role change.
7. The conversation, account and task of a memory or artifact belong to one account. Tests cover only a task of another account.
8. A `fleet` has `workload` tuples for itself only.
9. Conversation participants belong to the account that stores the conversation, or are admitted guests; the model does not check it.
10. An expired grant is still stored. Expiry needs `current_time` in every request; a request without it is an error and must be treated as a denial.
11. An `itself` tuple names its own object: its condition context holds `bound_agent` equal to that agent and no `acting_agent`. A tuple naming another agent lets that agent use this one's capabilities. An agent without the tuple has every grant on its capabilities denied.

## Test results (2026-11-30)

| Step | Tests | Checks | ListObjects |
|---|---|---|---|
| Invoke right, red 1: new cases, old model | not run: `relation 'release_capability#agent' not found` | | |
| Invoke right, red 2: new relations as direct relations only | 20/31 | 290/311 | 4/4 |
| Invoke right, green | 31/31 | 311/311 | 4/4 |
| Capability owner, red: new case, old model | 31/32 | 316/317 | 4/4 |
| Green | 32/32 | 317/317 | 4/4 |
| Mutation: `and acts_as from capability` removed (capability owner) | 31/32 | 316/317 | 4/4 |
| Mutation: `and can_invoke from agent` removed (invoke right on the agent) | 30/32 | 313/317 | 4/4 |
| Mutation: `runnable from capability` removed (agent and tool terms together) | 27/32 | 312/317 | 3/4 |
| Mutation: `(root or delegable from parent)` removed (attenuation) | 28/32 | 312/317 | 2/4 |
| Mutation: `and actor` removed (agent binding) | 31/32 | 317/317 | 3/4 |
| Restored | 32/32 | 317/317 | 4/4 |

The mutations were rerun on the current model. Other terms (`holder`, `listed`, `can_run from tool` alone, the conversation and other agent relations) were not mutated.
