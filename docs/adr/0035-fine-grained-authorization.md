# ADR 0035: Fine-grained authorization: extend the native model, no relationship store now

- **Status:** Proposed, 2026-11-30. Not agreed by the owner, except the two decisions under "Agreed so far".
- **Implemented:** no.
- **Date:** 2026-11-30
- **Scope:** How Robotelos decides what a person, an agent and an execution may do; delegation and task-scoped rights; whether an authorization engine is added. Not authentication, not tenant isolation in storage (ADR 0013, 0023), not user credentials for third-party servers (ADR 0025).
- **Depends on:** ADR 0002, 0013, 0018 (decision 18), 0019, 0020 (decision 10), 0029.
- **Evidence:** the analysis, model, threat model, plan and test scenarios in [architecture/authorization/README.md](../architecture/authorization/README.md); the relationship model in [architecture/authorization/MODEL.md](../architecture/authorization/MODEL.md). Code was read, not run. External facts are from a research pass of 2026-11-30.

## Agreed so far (2026-11-30)

The owner decided:

1. OpenFGA is not introduced for now.
2. Robotelos needs a separate invoke right (proposed name `agents.invoke`, following the permission names in `runtime/internal/controlplane/core/core.go`).

Product requirement: a tenant (owners, maintainers, developers) defines and deploys agents which are then used by customers (persons and organizations that are not members; first called end users).

Nothing else in this ADR is agreed, including the default holders of the invoke right. The direction for customers was decided later that day in [ADR 0036](0036-customer-access-to-agents.md): `agents.invoke` is the permission for members; customers are admitted by an audience per deployed agent.

## Context

Authorization today is account roles in Postgres, ownership rules (personal resources, run owner, obligation responders), conversation membership and row level security. There are no groups, no resource hierarchy and no per-resource sharing between users.

What is missing is of another kind. The capability policy allows everything (PRD invariant 9 is not met), it is asked at plan admission and not at dispatch, and there is no right that is scoped to one task, delegated with attenuation and revocable while work waits or retries. Such a right has to agree with the Operation ledger and fencing at the moment of dispatch.

ADR 0007 (Proposed) and ADR 0018 decision 18 (Accepted) both say: a role table in Postgres until it is not enough.

## Decision (proposed)

1. **Do not introduce OpenFGA now.** There is no relationship graph to evaluate. The hard problem is transactional state next to the ledger, which a separate store cannot give: it offers no consistency token, and it would add a second source of truth and an availability dependency for a data plane that runs on its own.
2. **Extend the existing seams; add no third interface.** The account execution policy is an implementation of `taskplanner.Policy.Authorize(account, key)`. Control Plane permission checks stay behind the check ADR 0018 calls the `Authorizer` (today `core.Require`; no Go interface of that name exists yet). No provider interface for an external engine is added before a trigger fires.
3. **Postgres stays the source of truth.** The role table, ownership checks and row level security stay. Attribute conditions are typed Go predicates over trusted values; there is no policy language. [hybrid-control-plane-prd.md](../architecture/hybrid-control-plane-prd.md) section 15 says "RBAC/ABAC" and needs amending to say this.
4. **Delegation and task grants are native rows** in the data database: account, grant id, parent grant, the user on whose behalf, the actor chain (agent and release, execution, task), actions, resource selectors, expiry, revocation time and epoch, creator. A child is a subset of its parent.
5. **Effective right** = the release capability list (frozen with the planning Operation, ADR 0019 decision 2; an upper bound only) ∩ account execution policy ∩ the invoking user's current invoke right on that agent and their other permissions ∩ the task grant. Policy, grant and user permission are checked again at every dispatch, including resume and retry.
6. **Across the two planes.** The grant is checked in the engine's dispatch transaction. The data plane has no membership tables, so the user's permission is checked live by the Control API through the signed delegation (ADR 0029) for platform effects. For effects local to the data plane, recommended first: the same live check for consequential effects, fail closed. The alternative is a replicated snapshot with a stated staleness bound (ADR 0013 decision 6, open). A refusal before anything was sent is "not applied"; a refusal on any attempt after the first is `UNKNOWN` (ADR 0029 decision 4).
7. **The two strategies stay separate.** `goal_task` asks with capability ids; `react` asks with the key `mcp` (ADR 0020 decision 10), and one answer never serves the other.
8. **Triggers to revisit OpenFGA:** per-resource sharing between users; groups or teams; a resource hierarchy (projects, folders); cross-account sharing beyond what provided agents need (ADR 0034, on another branch); reverse queries that SQL cannot serve. Then it answers relationship questions only, never tenant isolation, fencing, approvals or task grants, under these conditions: server at least 1.23.0 (re-verify the advisories of 2026-11-23); private network; authentication on (the default is none); pinned model id; outbox sync with `ReadChanges` reconciliation; `HIGHER_CONSISTENCY` for revocation-sensitive checks; fail closed; `ListObjects` never treated as complete. Customer audiences store no row per customer and agent ([ADR 0036](0036-customer-access-to-agents.md) decision 3). If sharing or per-resource roles arrive, "no OpenFGA" is re-opened (ADR 0036 decision 11).
9. **No OPA** for application decisions (it stays a choice for infrastructure and admission control) and **no Cedar** now. Cedar (`cedar-go`) is the candidate if customers must write their own policies.

## Conflicts with accepted decisions

These need an amendment before the slice that depends on them; this ADR does not make them.

- **ADR 0013** says control plane downtime does not stop running or new executions of distributed releases. The live check of decision 6 stops consequential data-plane effects when the Control API is unreachable.
- **ADR 0020 decision 10** says no second field is added to the engine's policy and provider seams. `Authorize(account, key)` carries no subject, run or grant. The grant check needs no new seam (engine SQL in the dispatch transaction); the live user check for data-plane effects does.
- **ADR 0029 decision 8** gives stopping to the run owner only. An account-level stop or revocation would widen it.

## Alternatives considered

| | Gives | Costs | Verdict |
|---|---|---|---|
| A. Extend the native model | One database and transaction for rights, ledger and fencing; no new service; RLS stays | We build grants, attenuation and lists ourselves; no graph queries | **Chosen** |
| B. OpenFGA now | Relationship model, reverse queries, a known tool before sharing arrives | Tuple sync and drift; no atomic check with the ledger; extra service to secure and run; recent correctness advisories | Later, on a trigger |
| C. SpiceDB | ZedTokens give read-after-write; expiring relationships | Same duplication and dependency; no CNCF membership found | Compare again with B on a trigger |
| D. OPA | Mature, expressive, central policy | Data must be shipped to it; bundle distribution makes revocation eventual | Not for application decisions |
| E. Cedar | Analyzable policy language, in-process library | `cedar-go` lacks a stable validator, templates and stable partial evaluation; hosted Verified Permissions locks in | Candidate for customer-authored policy |
| F. Capability tokens (Biscuit, macaroons) instead of grant rows | Offline attenuation; verifiable without a database | Revocation needs a list that must be read anyway; a bearer secret in workers and sandboxes; harder audit | Rejected while every check is at the engine; revisit for effects verified outside Robotelos |

## Consequences

- Rights, ledger and fencing commit together; revocation of a grant is exact at dispatch.
- The user's permission is not exact for data-plane effects: a race between check and effect remains and is documented.
- Every consequential dispatch costs a local check (hypothesis: p99 at most 5 ms added, to be measured) and, with the recommendation, a Control API call.
- Moving to a relationship store later means projecting facts that stay owned by Postgres. The shared conformance cases keep the two comparable, not identical: consistency, list completeness, latency and failure modes differ.
- Users see new things (execution policy, grants, decisions), each on CLI, MCP and web.

## Open

The questions of [section 12 of the analysis](../architecture/authorization/README.md#12-open-questions-for-the-owner); several customer questions are answered by [ADR 0036](0036-customer-access-to-agents.md). The effective right of decision 5 is written for members; how it reads for a customer is open.

## Verification

None: nothing is built. The plan's slices carry the acceptance criteria; the test scenarios are AZ01 to AZ18 and AZP1 to AZP5.
