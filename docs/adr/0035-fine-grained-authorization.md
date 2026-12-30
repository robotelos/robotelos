# ADR 0035: Fine-grained authorization: extend the native model, no relationship store now

- **Status:** Accepted by the project owner on 2026-12-29, as revised that day. Proposed 2026-11-30. What the text names as open or not decided stays open. The revision of 2026-12-29 followed the owner's decision that the data plane does not ask the control plane at run time (context, decisions 2, 5, 6, 10 and 11, the conflicts, the consequences and the open points).
- **Implemented:** no.
- **Date:** 2026-11-30
- **Scope:** How Robotelos decides what a person, an agent and an execution may do; delegation and task-scoped rights; whether an authorization engine is added. Not authentication, not tenant isolation in storage (ADR 0013, 0023), not user credentials for third-party servers (ADR 0025).
- **Depends on:** ADR 0002, 0013, 0018 (decision 18), 0019, 0020 (decision 10), 0029.
- **Evidence:** for the revision of 2026-12-29: read on that day, nothing executed: `runtime/dataplane/engine/planning.go` (`allowedCatalog`), `fire.go` (`fireGate`), `runtime/dataplane/engine_role.go` (`allowAll`), `runtime/controlplane/internal/conversationaccess/issuer.go`, `protocol/server/auth/jwt.go`, `fleet/agent.go`, and the sources under "Practice elsewhere". For the rest: the analysis, model, threat model, plan and test scenarios in [architecture/authorization/README.md](../architecture/authorization/README.md); the relationship model in [architecture/authorization/MODEL.md](../architecture/authorization/MODEL.md). Code was read, not run. External facts are from a research pass of 2026-11-30.

## In short

**Problem.** Robotelos has roles, ownership rules and row-level security, but no rule for what an agent may do for a person. The policy allows every capability, and nothing ties a right to one person and one task.

**Options.**

- Extend the native model in PostgreSQL (chosen)
- Introduce OpenFGA now
- Introduce another relationship store

**Decision.** Rights stay in PostgreSQL, next to the ledger, and the engine checks them before every step it sends. An agent never holds more rights than the person it acts for. The data plane does not ask the control plane at run time: the person's right arrives signed, lives one hour and is renewed while the goal runs. If the control plane is down, a right lasts at most 24 hours. After that the goal pauses until it is renewed.

## Owner decisions behind this ADR

Decided on 2026-11-30:

1. OpenFGA is not introduced for now.
2. Robotelos needs a separate invoke right (proposed name `agents.invoke`, following the permission names in `runtime/controlplane/core/core.go`).

Product requirement: a tenant (owners, maintainers, developers) defines and deploys agents which are then used by customers (persons and organizations that are not members; first called end users).

Decided on 2026-12-29:

3. The data plane does not have to ask the control plane at run time what a user or an agent may do. Every right the engine checks before it sends something is in the data plane already: stored there, or carried to it signed.
4. The user's right is a short-lived signed token that the data plane validates itself. That a person who was locked out keeps acting until the token runs out is accepted. Default lifetime: 1 hour, a setting.
5. A goal that outlives its token gets a new one in the background, never by a question at dispatch. A goal that acts while its person is away (a standing goal, a scheduled round, a watch) is renewed as long as its allowance lives; an ordinary goal for 24 hours after the last word of its person.
6. A read needs a valid right like every other step. Nothing is exempt.
7. The assistant keeps working when the control plane is down. How long is a setting, 24 hours by default (decision 6).

Still open: the default holders of the invoke right. The direction for customers was decided later that day in [ADR 0036](0036-party-access-to-agents.md): `agents.invoke` is the permission for members; customers are admitted by an audience per deployed agent.

## Context

Authorization today is account roles in Postgres, ownership rules (personal resources, run owner, obligation responders), conversation membership and row level security. There are no groups, no resource hierarchy and no per-resource sharing between users.

What is missing is of another kind. The capability policy allows everything (`allowAll`; PRD invariant 9 is not met) and its question names the account and the capability only, not the person. Since this ADR was first written the engine asks it at three points: when the catalog is offered to the planner, when the plan is admitted and before every send of a capability, except the report and progress capabilities (`fireGate`, refusal code `NOT_ALLOWED`; today a refusal there is `FAILED` on any attempt). What is still missing: stored rules, the person in the question, and a right that is scoped to one task, delegated with attenuation and revocable while work waits or retries. Such a right has to agree with the Operation ledger and fencing at the moment of dispatch.

ADR 0007 (Proposed) and ADR 0018 decision 18 (Accepted) both say: a role table in Postgres until it is not enough.

## Decision

1. **Do not introduce OpenFGA now.** There is no relationship graph to evaluate. The hard problem is transactional state next to the ledger, which a separate store cannot give: it offers no consistency token, and it would add a second source of truth and an availability dependency for a data plane that runs on its own.
2. **Extend the existing seams; add no third interface.** The account execution policy is an implementation of `taskplanner.Policy.Authorize(account, key)` (its question is widened by decision 10). Control Plane permission checks stay behind the check ADR 0018 calls the `Authorizer` (today `core.Require`; no Go interface of that name exists yet). No provider interface for an external engine is added before a trigger fires.
3. **Postgres stays the source of truth.** The role table, ownership checks and row level security stay. Attribute conditions are typed Go predicates over trusted values; there is no policy language. [hybrid-control-plane-prd.md](../architecture/hybrid-control-plane-prd.md) section 15 says "RBAC/ABAC" and needs amending to say this.
4. **Delegation and task grants are native rows** in the data database: account, grant id, parent grant, the user on whose behalf, the actor chain (agent and release, execution, task), actions, resource selectors, expiry, revocation time and epoch, creator. A child is a subset of its parent.
5. **Effective right** = the release capability list (frozen with the planning Operation, ADR 0019 decision 2; an upper bound only) ∩ account execution policy ∩ the invoking user's right as the data plane holds it (decision 6) ∩ the task grant. An agent never holds more than the person it acts for, and a right only gets narrower when it is passed on. Policy, grant and user right are checked again at every dispatch, including resume and retry, from data in the data database.
6. **Across the two planes: no question at run time (owner decision of 2026-12-29).** The engine's check is local and reads the data database only. The data plane has no membership tables and gets none. What it needs reaches it in three ways, none of which is a question at dispatch:
   - **Delivered.** Account execution policy is distributed like releases: the fleet agent pulls it and writes it into its fleet's data database (ADR 0013 decision 5). The engine reads rows.
   - **Carried.** The user's right arrives with the person: the control plane signs it into the short-lived token the person's client presents to the gateway (the conversation token, issued to members only today). The gateway verifies the token (signature, expiry, issuer, audience) against the published keys and asks nobody. When a person starts or changes a goal, approves or answers, the gateway hands the verified token on with the message, and a task grant (decision 4) is written beside the run in the transaction that takes the message in. The grant holds the signed right itself and ends when that right ends.
   - **Renewed.** A goal usually outlives a token. The fleet agent, in the pull it makes anyway, names the grants of its fleet that are still needed and receives a newly signed right for each. The control plane decides every renewal afresh: is the person still a member, with which role, does the invoke right still hold, what does the account policy say now. A refused renewal is the revocation; there is no revocation list in the data plane. This follows the delegated refresh token of the IETF draft named under "Practice elsewhere".

   **One chain of renewals per goal (owner decisions 4 and 5).** A renewed right lives 1 hour. A chain belongs to one goal, never to a person as a whole; it never widens, and it ends with the goal. Its longest life is fixed when it starts: 24 hours after the last word of its person for an ordinary goal, the life of the allowance (up to 400 days today) for a standing goal, a scheduled round or a watch. Another person's message never renews it (ADR 0029 decision 8). A chain for an unattended goal starts only with the person's yes to that goal.

   **What the engine checks.** Before every send, a read included, it reads the grant in the dispatch transaction: the signed right is not expired by the database's time, belongs to this run's person and goal, and covers the capability. A step with no valid right is refused before anything is sent, which is "not applied", and the goal pauses with a visible reason until a renewal or the person's next message brings a right. A refusal on any attempt after the first is to be `UNKNOWN` (ADR 0029 decision 4). A run started by a schedule acts for the person who set the goal up; a run with no person has no right and sends nothing.

   Platform effects are unchanged: a call to the Control API is checked by the Control API in its own transaction through the signed delegation (ADR 0029). That is the Control API protecting itself, not the data plane asking for permission.

   **When the control plane is down (owner decision 7).** A refusal and a silence are different answers. Every signed right carries two times: *renew from* (1 hour) and *ends at the latest* (24 hours, a setting).
   - The control plane answers and refuses: the fleet agent ends the grant at once. In normal operation a locked-out person therefore acts for at most about 1 hour.
   - The control plane does not answer: the right stays valid until its latest end, and the fleet agent keeps trying. Goals run on, reads and writes alike.
   - After the latest end the goal pauses with a visible reason and goes on by itself once a renewal arrives.

   Both times are signed, so nobody in the data plane can stretch them. Whoever can block the fleet agent's pull gains at most the latest end. A person locked out during an outage keeps acting until then, or until the control plane is back.

   **The chat depends on the control plane today, apart from this ADR.** The conversation token lives 5 minutes and only the control plane issues it, and the gateway drops the published signing keys 10 minutes after it last fetched them (`jwksTTL` in `protocol/server/auth/jwt.go`). Without a change a person can no longer talk to the assistant a few minutes into an outage, although the goals run on. Proposed: the conversation token carries the same two times; the gateway keeps the last fetched keys as long as the key endpoint does not answer, up to the same 24 hours; and it accepts a token past its first time only while the control plane does not answer. A person who is not signed in yet cannot sign in during an outage.
7. **The two strategies stay separate.** `goal_task` asks with capability ids; `react` asks with the key `mcp` (ADR 0020 decision 10), and one answer never serves the other.
8. **Triggers to revisit OpenFGA:** per-resource sharing between users; groups or teams; a resource hierarchy (projects, folders); cross-account sharing beyond what provided agents need (ADR 0034, on another branch); reverse queries that SQL cannot serve. Then it answers relationship questions only, never tenant isolation, fencing, approvals or task grants, under these conditions: server at least 1.23.0 (re-verify the advisories of 2026-11-23); private network; authentication on (the default is none); pinned model id; outbox sync with `ReadChanges` reconciliation; `HIGHER_CONSISTENCY` for revocation-sensitive checks; fail closed; `ListObjects` never treated as complete. Customer audiences store no row per customer and agent ([ADR 0036](0036-party-access-to-agents.md) decision 3). If sharing or per-resource roles arrive, "no OpenFGA" is re-opened (ADR 0036 decision 11).
9. **No OPA** for application decisions (it stays a choice for infrastructure and admission control) and **no Cedar** now. Cedar (`cedar-go`) is the candidate if customers must write their own policies.

10. **What every check sees and leaves behind.** The check runs in the engine, outside the model, before every send; the model's text is never an input to it. The question names the account, the person the run acts for, the capability and its class (read or write). Predicates may read the arguments that are about to be sent (decision 3), so a rule can bound an amount or a recipient. A capability whose release pins an MCP tool (ADR 0058) is refused unless a rule allows it; a capability carried out by compiled-in code stays allowed until an account has rules, so nothing that works today stops. This decision is for `goal_task`; `react` keeps its one key `mcp` (decision 7), where class and arguments have no meaning. The Operation records the rule that admitted it.

11. **Rules from the security review of 2026-12-29.** An independent review read this design as an attacker would. Its findings become these rules:
    1. *What ends a right.* The control plane refuses a renewal when a member was removed, a role changed so that the right no longer follows from it, the invoke right was withdrawn, the account was suspended, the agent's owner changed or a party's audience changed. The renewed right is computed from the state at that moment, so a downgrade takes effect within one lifetime.
    2. *Delivered data never goes back.* Account policy has a version per account that the engine stores and never accepts below, also across control epochs. The Operation records rule id, policy version and digest and the grant id, for a refusal as for an admission, and the writer role may not change or delete an older version.
    3. *Rule precedence.* A deny wins over an allow, the more specific rule over the general one, and no match is a refusal once an account has any rule. Before that the account has a visible default rule set, not an absence of rules. A compiled-in write is never without its approval rule ([#874](https://github.com/robotelos/robotelos/issues/874)).
    4. *A rule for a tool names the pin.* A rule that admits a capability whose release pins an MCP tool names the server and the tool. A predicate is judged on the canonical input that is hashed into the Operation; the mapping to the tool's arguments is a pure function frozen with the pin. An approval is bound to the digest of those arguments.
    5. *A grant proves where it came from.* Every right has an id (`jti`) and is stored signed, so neither a gateway nor the fleet agent can invent one, and the engine or an audit can prove each grant against the published keys. A renewal replaces the right it renews; a right used after its replacement ends the chain. A principal authenticated by a shared secret or a token file gets no user right, in every environment that holds real accounts. Grants are inserted by a database role of their own, not by the application role, under row level security.
    6. *A run acts for a person or not at all.* A run with no person sends nothing (decision 6), until a service principal with a stored right of its own exists. A party's token (ADR 0036) carries no member right; until its audience is designed a party is refused.
    7. *Another person's words are data.* In a shared conversation a message of another participant never changes the plan of a run without its starter's yes.
    8. *Time is the database's.* Expiry of a right is judged with the time of the dispatch transaction, and the grant row is read with a lock in that transaction.

    The review's first finding, that a revocation which does not arrive fails open, is answered by decision 6: there is nothing to arrive, a right that is not renewed ends. One finding needs the owner and is not written as a rule: ADR 0060 decision 8.

## Conflicts with accepted decisions

These need an amendment before the slice that depends on them; this ADR does not make them.

- **ADR 0013** needs two amendments. Decision 5 limits the fleet agent's database role to releases and pointers; policy rows and renewed rights need a grant on new tables or a role of their own. Decision 6 promises that control plane downtime stops neither running nor new executions. With this ADR that holds up to the latest end of a right, 24 hours by default: after it goals pause until the control plane renews again.
- **ADR 0020 decision 10** says no second field is added to the engine's policy and provider seams. Its words are "No second field is added for the executor", and it names the interface `Authorize(account, key)`, which carries no person and no class. Decision 10 here widens the question of the one interface; it adds no second interface or field and keeps the disjoint keys of the two strategies. ADR 0020 is amended together with this acceptance.
- **The conversation token** carries the account and the member's role today (`role` claim); the gateway does not use the role and does not hand it to the engine. Carrying the invoke right, and passing role and right on to the engine, changes what the gateway hands to the data plane (ADR 0029 open point 3 names scopes on conversation tokens as open). It is a bearer token of five minutes without an id; development still allows a shared secret, with which a gateway could forge a right, so the carried right counts only with the asymmetric key.
- **ADR 0036 and ADR 0050 depend on this ADR.** ADR 0050 open questions 1 and 10 ("live check or snapshot with a bound") are answered by decision 6; only the bound is open. ADR 0036 confirmed default 7 checks a party's audience again at dispatch, so the audience must be delivered or carried too. ADR 0036 decision 9 lets a broker in the control plane open a party's connection at call time; whether that falls under the owner's rule or is exempt like a platform effect is not decided.
- **ADR 0060 decision 8**, as it stood on 2026-12-29, asked the Control API about membership "at every dispatch and at every release of an access token", with no cache, and failed closed. That is the question at run time which owner decision 3 rules out. The owner's rule wins: the broker checks the same local right as the engine. ADR 0060 was reworded so before it was accepted on 2026-12-30.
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

- Rights, ledger and fencing commit together; a right that ended is refused exactly at dispatch.
- The user's permission is not exact for data-plane effects. A member who is removed or downgraded can still act through a running goal until the right in the data plane runs out, at most one lifetime (1 hour by default), and during an outage of the control plane until the latest end (24 hours by default). The owner accepted that a locked-out person acts until the token runs out.
- Every dispatch costs a local check (hypothesis: p99 at most 5 ms added, to be measured) and no call to another service.
- The data plane works without the control plane until the latest end of its rights. The two times separate two wishes that one lifetime would mix: a fast lock-out in normal operation and a long tolerance for an outage.
- Renewal is load on the control plane that grows with the number of running goals: one decision per goal and lifetime, batched in the fleet agent's pull. To be measured.
- Moving to a relationship store later means projecting facts that stay owned by Postgres. The shared conformance cases keep the two comparable, not identical: consistency, list completeness, latency and failure modes differ.
- Users see new things (execution policy, grants, decisions), each on CLI, MCP and web.

- `react` asks with the one key `mcp`: an account that allows it allows every tool of the release for every member. Class, arguments and tool rules do not reach it.
- A model that was talked into something by text it read can still use an allowed capability with arguments of its choosing, inside the person's right. Approval covers writes; a read that sends a query to an outside server is bounded only by the rule for that tool.

## Practice elsewhere (read 2026-12-29)

The revision follows what the current sources agree on. None of them is a standard yet; the IETF texts are drafts.

- The agent acts on behalf of the user and never as the user; every action names both ([Identity Management for Agentic AI](https://arxiv.org/pdf/2510.25819), OpenID Foundation, 2025-10; [draft-klrc-aiagent-auth-03](https://datatracker.ietf.org/doc/html/draft-klrc-aiagent-auth-03), replaced by the WIMSE draft `draft-ietf-wimse-aims`).
- Rights are short-lived, bound to a task and narrowed at every hand-over; short lifetimes are named as the alternative to revocation, and timely revocation across systems is called largely unsolved (same sources; [Transaction Tokens for Agents](https://datatracker.ietf.org/doc/html/draft-oauth-transaction-tokens-for-agents-06), an individual draft).
- A task that runs while its user is away keeps a short access token and renews it; every renewal decides policy and subject again, the chain belongs to one task, has a longest life fixed at its start and ends with the task ([Delegated Refresh Tokens](https://www.ietf.org/archive/id/draft-zhu-oauth-async-delegation-05.html), an OAuth working group draft of 2026-08). Tokens that outlive their purpose are the named cause of the Salesloft incident of 2025 ([Okta, 2025-11](https://okta.com/blog/ai/ai-agent-security-when-authorization-outlives-intent)).
- Meta's Muse and OpenAI's dots check every action outside the agent, bind an approval to the operation with a named duration, and keep credentials from the model ([a summary of Meta's posts](https://withwillow.ai/blog/meta-muse-ai-agent-security), not Meta's own page; [Introducing dots](https://openai.com/index/introducing-dots/)). Neither publishes how long a right lives or what happens to running work when a person is locked out.
- The check is outside the model, before every tool call, denies by default and reads the call's arguments ([Cedar in Amazon Bedrock AgentCore Policy](https://aws.amazon.com/blogs/security/why-policy-in-amazon-bedrock-agentcore-chose-cedar-for-securing-agentic-workflows/), 2026-05).
- A consequential step needs the person's confirmation over a channel the agent cannot forge (draft-klrc-aiagent-auth-03). Robotelos has this as the approval rule of every capability ([#874](https://github.com/robotelos/robotelos/issues/874)).

## Open

The questions of [section 12 of the analysis](../architecture/authorization/README.md#12-open-questions-for-the-owner); several customer questions are answered by [ADR 0036](0036-party-access-to-agents.md). The effective right of decision 5 is written for members; how it reads for a customer is open. A customer gets a conversation token by exchange (ADR 0036), so "carried" applies, with an audience in place of a role.

## Verification

None: nothing is built. The plan's slices carry the acceptance criteria; the test scenarios are AZ01 to AZ18 and AZP1 to AZP5.
