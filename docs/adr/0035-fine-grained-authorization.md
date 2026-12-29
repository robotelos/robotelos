# ADR 0035: Fine-grained authorization: extend the native model, no relationship store now

- **Status:** Proposed, 2026-11-30. Not agreed by the owner, except the decisions under "Agreed so far". **Revised 2026-12-29** on the owner's decision that the data plane does not ask the control plane at run time (context, decisions 2, 5, 6 and 10, the conflicts, the consequences and the open points).
- **Implemented:** no.
- **Date:** 2026-11-30
- **Scope:** How Robotelos decides what a person, an agent and an execution may do; delegation and task-scoped rights; whether an authorization engine is added. Not authentication, not tenant isolation in storage (ADR 0013, 0023), not user credentials for third-party servers (ADR 0025).
- **Depends on:** ADR 0002, 0013, 0018 (decision 18), 0019, 0020 (decision 10), 0029.
- **Evidence:** for the revision of 2026-12-29: read on that day, nothing executed: `runtime/dataplane/engine/planning.go` (`allowedCatalog`), `fire.go` (`fireGate`), `runtime/dataplane/engine_role.go` (`allowAll`), `runtime/controlplane/internal/conversationaccess/issuer.go`, `protocol/server/auth/jwt.go`, `fleet/agent.go`, and the sources under "Practice elsewhere". For the rest: the analysis, model, threat model, plan and test scenarios in [architecture/authorization/README.md](../architecture/authorization/README.md); the relationship model in [architecture/authorization/MODEL.md](../architecture/authorization/MODEL.md). Code was read, not run. External facts are from a research pass of 2026-11-30.

## Agreed so far (2026-11-30)

The owner decided:

1. OpenFGA is not introduced for now.
2. Robotelos needs a separate invoke right (proposed name `agents.invoke`, following the permission names in `runtime/controlplane/core/core.go`).

Product requirement: a tenant (owners, maintainers, developers) defines and deploys agents which are then used by customers (persons and organizations that are not members; first called end users).

Decided on 2026-12-29:

3. The data plane does not have to ask the control plane at run time what a user or an agent may do. Every right the engine checks before it sends something is in the data plane already: stored there, or carried to it signed.

4. A goal that acts while its person is away (a standing goal, a scheduled round, a watch) keeps its right as long as its allowance lives. Only a delivered revocation takes it away earlier.
5. The right for an ordinary goal lives 24 hours without a word of its person, and a revocation reaches the data plane within 5 minutes. Both are settings; these are the defaults.
6. A read needs a valid right like every other step. Nothing is exempt.

Nothing else in this ADR is agreed, including the default holders of the invoke right. The direction for customers was decided later that day in [ADR 0036](0036-party-access-to-agents.md): `agents.invoke` is the permission for members; customers are admitted by an audience per deployed agent.

## Context

Authorization today is account roles in Postgres, ownership rules (personal resources, run owner, obligation responders), conversation membership and row level security. There are no groups, no resource hierarchy and no per-resource sharing between users.

What is missing is of another kind. The capability policy allows everything (`allowAll`; PRD invariant 9 is not met) and its question names the account and the capability only, not the person. Since this ADR was first written the engine asks it at three points: when the catalog is offered to the planner, when the plan is admitted and before every send of a capability, except the report and progress capabilities (`fireGate`, refusal code `NOT_ALLOWED`; today a refusal there is `FAILED` on any attempt). What is still missing: stored rules, the person in the question, and a right that is scoped to one task, delegated with attenuation and revocable while work waits or retries. Such a right has to agree with the Operation ledger and fencing at the moment of dispatch.

ADR 0007 (Proposed) and ADR 0018 decision 18 (Accepted) both say: a role table in Postgres until it is not enough.

## Decision (proposed)

1. **Do not introduce OpenFGA now.** There is no relationship graph to evaluate. The hard problem is transactional state next to the ledger, which a separate store cannot give: it offers no consistency token, and it would add a second source of truth and an availability dependency for a data plane that runs on its own.
2. **Extend the existing seams; add no third interface.** The account execution policy is an implementation of `taskplanner.Policy.Authorize(account, key)` (its question is widened by decision 10). Control Plane permission checks stay behind the check ADR 0018 calls the `Authorizer` (today `core.Require`; no Go interface of that name exists yet). No provider interface for an external engine is added before a trigger fires.
3. **Postgres stays the source of truth.** The role table, ownership checks and row level security stay. Attribute conditions are typed Go predicates over trusted values; there is no policy language. [hybrid-control-plane-prd.md](../architecture/hybrid-control-plane-prd.md) section 15 says "RBAC/ABAC" and needs amending to say this.
4. **Delegation and task grants are native rows** in the data database: account, grant id, parent grant, the user on whose behalf, the actor chain (agent and release, execution, task), actions, resource selectors, expiry, revocation time and epoch, creator. A child is a subset of its parent.
5. **Effective right** = the release capability list (frozen with the planning Operation, ADR 0019 decision 2; an upper bound only) ∩ account execution policy ∩ the invoking user's right as the data plane holds it (decision 6) ∩ the task grant. An agent never holds more than the person it acts for, and a right only gets narrower when it is passed on. Policy, grant and user right are checked again at every dispatch, including resume and retry, from data in the data database.
6. **Across the two planes: no question at run time (owner decision of 2026-12-29).** The engine's check is local and reads the data database only. The data plane has no membership tables and gets none. What it needs reaches it in two ways, both of which exist today for other data:
   - **Delivered.** Account execution policy and revocations are distributed like releases: the fleet agent pulls them and writes them into its fleet's data database (ADR 0013 decision 5). The engine reads rows. The delay between a change in the control plane and its row in the data plane is a stated and measured bound, as ADR 0013 decision 6 already asks for the revocation of a release. The snapshot of a fleet already carries one such set, the revoked secrets (`fleet.SecretRevocations`).
   - **Carried.** The user's right arrives with the person: the control plane signs it into the short-lived token the person's client presents to the gateway (the conversation token, issued to members only today). The gateway verifies the token (signature, expiry, issuer, audience) against the published keys and asks nobody. When a person starts or changes a goal, approves or answers, the right the token carries is written beside the run as a task grant with an expiry (decision 4). The engine checks the grant, not the token, so a goal that waits for hours does not depend on a token of five minutes. The engine never sees the token: the gateway hands the verified claims on with the message, and the grant is written in the transaction that takes the message in. A grant records the id or issue time of the token it came from and has its own upper bound, so a captured token cannot stretch a right beyond that bound.

   A grant is renewed whenever its person speaks to the agent again with a valid token; another person's message never renews it (ADR 0029 decision 8). A grant that runs out while the goal still needs it pauses the goal with a visible reason; the next message of the person renews it. A step with no valid grant, a read included, is refused before anything is sent, which is "not applied" (agreed item 6). A refusal on any attempt after the first is to be `UNKNOWN` (ADR 0029 decision 4).

   **Lifetimes (agreed items 4 and 5).** The grant of an ordinary goal lives 24 hours from the last message of its person. A standing goal, a scheduled round or a watch acts unattended; its grant lives as long as its allowance (up to 400 days today) and ends earlier only by a delivered revocation. A revocation is in the data database within 5 minutes of its change in the control plane. Both numbers are settings. Still open: a run with no person (an empty subject) has no user right to intersect; whether it is refused or judged by the account rules alone is not decided.

   Platform effects are unchanged: a call to the Control API is checked by the Control API in its own transaction through the signed delegation (ADR 0029). That is the Control API protecting itself, not the data plane asking for permission.

   When the control plane is down, running executions go on until their grants run out, and a person whose token is still valid can start new ones. No new token is issued in that time, which is so today as well. The price is stated under Consequences: a right that was taken away is used at most until the delivered revocation arrives or the grant expires, whichever is first.
7. **The two strategies stay separate.** `goal_task` asks with capability ids; `react` asks with the key `mcp` (ADR 0020 decision 10), and one answer never serves the other.
8. **Triggers to revisit OpenFGA:** per-resource sharing between users; groups or teams; a resource hierarchy (projects, folders); cross-account sharing beyond what provided agents need (ADR 0034, on another branch); reverse queries that SQL cannot serve. Then it answers relationship questions only, never tenant isolation, fencing, approvals or task grants, under these conditions: server at least 1.23.0 (re-verify the advisories of 2026-11-23); private network; authentication on (the default is none); pinned model id; outbox sync with `ReadChanges` reconciliation; `HIGHER_CONSISTENCY` for revocation-sensitive checks; fail closed; `ListObjects` never treated as complete. Customer audiences store no row per customer and agent ([ADR 0036](0036-party-access-to-agents.md) decision 3). If sharing or per-resource roles arrive, "no OpenFGA" is re-opened (ADR 0036 decision 11).
9. **No OPA** for application decisions (it stays a choice for infrastructure and admission control) and **no Cedar** now. Cedar (`cedar-go`) is the candidate if customers must write their own policies.

10. **What every check sees and leaves behind.** The check runs in the engine, outside the model, before every send; the model's text is never an input to it. The question names the account, the person the run acts for, the capability and its class (read or write). Predicates may read the arguments that are about to be sent (decision 3), so a rule can bound an amount or a recipient. A capability whose release pins an MCP tool (ADR 0058) is refused unless a rule allows it; a capability carried out by compiled-in code stays allowed until an account has rules, so nothing that works today stops. This decision is for `goal_task`; `react` keeps its one key `mcp` (decision 7), where class and arguments have no meaning. The Operation records the rule that admitted it.

11. **Rules from the security review of 2026-12-29 (proposed; none is agreed).** An independent review read this design as an attacker would. Its findings become these rules:
    1. *A revocation is a row with a key and a list of causes.* The control plane writes one when a member is removed, a role changes, the invoke right is withdrawn, an account is suspended, an agent's owner changes or a party's audience changes. Its key is account, person and a time: every grant of that person made before that time is dead. The set only grows; a row expires with the longest grant life.
    2. *Delivered data never goes back.* Account policy has a version per account that the engine stores and never accepts below, also across control epochs. The Operation records rule id, policy version and digest and the grant id, for a refusal as for an admission, and the writer role may not change or delete an older version.
    3. *Rule precedence.* A deny wins over an allow, the more specific rule over the general one, and no match is a refusal once an account has any rule. Before that the account has a visible default rule set, not an absence of rules. A compiled-in write is never without its approval rule ([#874](https://github.com/robotelos/robotelos/issues/874)).
    4. *A rule for a tool names the pin.* A rule that admits a capability whose release pins an MCP tool names the server and the tool. A predicate is judged on the canonical input that is hashed into the Operation; the mapping to the tool's arguments is a pure function frozen with the pin. An approval is bound to the digest of those arguments.
    5. *A grant is narrow and proves where it came from.* The conversation token gets an id (`jti`); the grant stores it with the token's signature, so a gateway cannot invent a right it never received and an audit can prove each grant against the published keys. Renewal extends a grant of the same person and never widens it. A grant for an unattended goal is made only with the person's yes to that goal. A principal authenticated by a shared secret or a token file gets no user right, in every environment that holds real accounts. Grants are inserted by a database role of their own, not by the application role, under row level security.
    6. *A run acts for a person or not at all.* A run started by a schedule acts for the person who set the goal up. A run with no person has an empty user right and every send is refused, until a service principal with a stored right of its own exists. A party's token (ADR 0036) carries no member right; until its audience is designed a party is refused.
    7. *Another person's words are data.* In a shared conversation a message of another participant never changes the plan of a run without its starter's yes.
    8. *Time is the database's.* Expiry of a grant and the age of a revocation are judged with the time of the dispatch transaction, and grant and revocation rows are read with a lock in that transaction.

    Two findings need the owner and are not written as rules: what the engine does when delivery stops (below, "Open"), and ADR 0060 decision 8.

## Conflicts with accepted decisions

These need an amendment before the slice that depends on them; this ADR does not make them.

- **ADR 0013** needs two amendments. Decision 5 limits the fleet agent's database role to releases and pointers; policy and revocation rows need a grant on new tables or a role of their own. Decision 6's promise that control plane downtime stops neither running nor new executions holds for a run only as long as its grant lives: with the control plane down no token is issued, so no grant is made or renewed, and a goal pauses when its grant runs out. Open point 2 (revocation latency target) now also covers policy and revocation rows.
- **ADR 0020 decision 10** says no second field is added to the engine's policy and provider seams. Its words are "No second field is added for the executor", and it names the interface `Authorize(account, key)`, which carries no person and no class. Decision 10 here widens the question of the one interface; it adds no second interface or field and keeps the disjoint keys of the two strategies. The amendment is needed before the first slice.
- **The conversation token** carries the account and the member's role today (`role` claim); the gateway does not use the role and does not hand it to the engine. Carrying the invoke right, and passing role and right on to the engine, changes what the gateway hands to the data plane (ADR 0029 open point 3 names scopes on conversation tokens as open). It is a bearer token of five minutes without an id; development still allows a shared secret, with which a gateway could forge a right, so the carried right counts only with the asymmetric key.
- **ADR 0036 and ADR 0050 depend on this ADR.** ADR 0050 open questions 1 and 10 ("live check or snapshot with a bound") are answered by decision 6; only the bound is open. ADR 0036 confirmed default 7 checks a party's audience again at dispatch, so the audience must be delivered or carried too. ADR 0036 decision 9 lets a broker in the control plane open a party's connection at call time; whether that falls under the owner's rule or is exempt like a platform effect is not decided.
- **ADR 0060 (Proposed, in review) decision 8** asks the Control API about membership "at every dispatch and at every release of an access token", with no cache, and fails closed. That is the question at run time which agreed item 3 rules out. One of the two has to give way: the broker's check is a named exception, or the broker uses the local grant and the revocation rows with a short limit on their age. Not decided.
- **ADR 0029 decision 8** gives stopping to the run owner only. An account-level stop or revocation would widen it.

## Alternatives considered

| | Gives | Costs | Verdict |
|---|---|---|---|
| A. Extend the native model | One database and transaction for rights, ledger and fencing; no new service; RLS stays | We build grants, attenuation and lists ourselves; no graph queries | **Chosen** |
| B. OpenFGA now | Relationship model, reverse queries, a known tool before sharing arrives | Tuple sync and drift; no atomic check with the ledger; extra service to secure and run; recent correctness advisories | Later, on a trigger |
| C. SpiceDB | ZedTokens give read-after-write; expiring relationships | Same duplication and dependency; no CNCF membership found | Compare again with B on a trigger |
| D. OPA | Mature, expressive, central policy | Data must be shipped to it; bundle distribution makes revocation eventual | Not for application decisions |
| E. Cedar | Analyzable policy language, in-process library | `cedar-go` lacks a stable validator, templates and stable partial evaluation; hosted Verified Permissions locks in | Candidate for customer-authored policy |
| F. Capability tokens (Biscuit, macaroons) instead of grant rows | Offline attenuation; verifiable without a database | Revocation needs a list that must be read anyway; a bearer secret in workers and sandboxes; harder audit | Rejected while every check is at the engine (the signed token of decision 6 is carried only to the gateway and is never what the engine checks); revisit for effects verified outside Robotelos |

## Consequences

- Rights, ledger and fencing commit together; revocation of a grant is exact at dispatch once its row is in the data database.
- The user's permission is not exact for data-plane effects. A member who is removed can still act through a running goal until the revocation row arrives or the grant expires. Both bounds are settings (defaults: 5 minutes and 24 hours; for an unattended goal the revocation is the only bound) and are measured.
- Every dispatch costs a local check (hypothesis: p99 at most 5 ms added, to be measured) and no call to another service.
- The data plane keeps working without the control plane until grants run out.
- Moving to a relationship store later means projecting facts that stay owned by Postgres. The shared conformance cases keep the two comparable, not identical: consistency, list completeness, latency and failure modes differ.
- Users see new things (execution policy, grants, decisions), each on CLI, MCP and web.

- `react` asks with the one key `mcp`: an account that allows it allows every tool of the release for every member. Class, arguments and tool rules do not reach it.
- A model that was talked into something by text it read can still use an allowed capability with arguments of its choosing, inside the person's right. Approval covers writes; a read that sends a query to an outside server is bounded only by the rule for that tool.

## Practice elsewhere (read 2026-12-29)

The revision follows what the current sources agree on. None of them is a standard yet; the IETF texts are drafts.

- The agent acts on behalf of the user and never as the user; every action names both ([Identity Management for Agentic AI](https://arxiv.org/pdf/2510.25819), OpenID Foundation, 2025-10; [draft-klrc-aiagent-auth-03](https://datatracker.ietf.org/doc/html/draft-klrc-aiagent-auth-03), replaced by the WIMSE draft `draft-ietf-wimse-aims`).
- Rights are short-lived, bound to a task and narrowed at every hand-over; short lifetimes are named as the alternative to revocation, and timely revocation across systems is called largely unsolved (same sources; [Transaction Tokens for Agents](https://datatracker.ietf.org/doc/html/draft-oauth-transaction-tokens-for-agents-06), an individual draft).
- The check is outside the model, before every tool call, denies by default and reads the call's arguments ([Cedar in Amazon Bedrock AgentCore Policy](https://aws.amazon.com/blogs/security/why-policy-in-amazon-bedrock-agentcore-chose-cedar-for-securing-agentic-workflows/), 2026-05).
- A consequential step needs the person's confirmation over a channel the agent cannot forge (draft-klrc-aiagent-auth-03). Robotelos has this as the approval rule of every capability ([#874](https://github.com/robotelos/robotelos/issues/874)).

## Open

**When delivery stops (security review, finding 1).** "A revocation arrives within 5 minutes" is a target for delivery, not something the engine enforces. If the fleet agent cannot pull, a removed member's unattended goal keeps its right until its allowance ends. The remedy is a mark "policy and revocations confirmed as of T" written on every pull, and an engine that refuses to send when the mark is older than a limit. That limit is how long the data plane may act without the control plane, so it narrows ADR 0013 decision 6 on purpose. Whether there is such a limit, and how long it is, is the owner's choice.

The questions of [section 12 of the analysis](../architecture/authorization/README.md#12-open-questions-for-the-owner); several customer questions are answered by [ADR 0036](0036-party-access-to-agents.md). The effective right of decision 5 is written for members; how it reads for a customer is open. A customer gets a conversation token by exchange (ADR 0036), so "carried" applies, with an audience in place of a role.

## Verification

None: nothing is built. The plan's slices carry the acceptance criteria; the test scenarios are AZ01 to AZ18 and AZP1 to AZP5.
