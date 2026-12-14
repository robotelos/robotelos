# ADR 0050: Who may give an agent a task

- **Status:** Proposed, 2026-12-14. Decisions 1 to 7 were made by the owner in conversation; the ADR as a whole is not accepted. Being Proposed, this ADR amends no accepted ADR (see "Relations and conflicts").
- **Implemented:** no. Documentation only (issue robotelos/robotelos#389).
- **Date:** 2026-12-14
- **Scope:** Which principal may give a deployed agent a task (start a run), who may talk to it without tasking it, who may see and act on a run once it exists. Not what a run may do once started (effective rights: [ADR 0035](0035-fine-grained-authorization.md), Proposed), not party access in detail ([ADR 0036](0036-party-access-to-agents.md)), not agent-to-agent calls (open question).
- **Depends on:** [ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md), [ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md).
- **Evidence:** the code on `main` at e5a8e1a7, read on 2026-12-14, nothing run. Every code claim below is "read, not run".

## Terminology

The word "owner" means four different things today. This ADR uses the qualified names.

- **Agent owner:** the member who created a personal agent (`agents.owner_user_id`, `OwnerUserID` in `runtime/controlplane/agents/agents.go`). A team agent has none.
- **Allowed subject:** the subject a deployment of a personal agent admits, `"par_" + owner_user_id` (`runtime/controlplane/deploy/deploy.go:292`). Empty for a team agent.
- **Conversation owner:** the principal that created a conversation, a participant with role `owner` (`protocol/server/commands.go:309-311`). It is not the agent owner.
- **Owner of an agent participant:** the `Owner` field of an agent's participant entry, set to the conversation's creator (`protocol/server/commands.go:317`).
- **Run starter:** the subject in a run's `Origin.Subject`, the sender of the message that started the run (`runtime/dataplane/goalagent/agent.go:89`). ADR 0029 decision 8 calls this person the run owner.
- **Team:** all members of the account (decision 4).
- **Account member:** a principal that is a Member of the account, carried as the account of the caller's token. This is not a conversation role: `guest` is a conversation role (`protocol/server/participants.go:21`), and a guest may or may not be an account member.

## Current state (read, not run)

- **Allowed subject chain.** `agent_rollouts.allowed_subject` (`db/control/migrations/20261119170000_rollout_allowed_subject.sql`) is written at deploy (`deploy.go:408-410`), carried by fleet sync (`runtime/controlplane/fleetsync/fleetsync.go:207`, `allowed_subject` in the fleet v1 protocol, `api/robotelos/fleet/v1/fleet.pb.go:243-245`), stored in `serving_releases.allowed_subject` (`db/data/migrations/20261119180000_serving_allowed_subject.sql`, `releasestore/releasestore.go:176-180,381`) and checked in `configprovider.Provider.Admit` (`runtime/dataplane/internal/configprovider/provider.go:77`): a non-empty allowed subject that differs from the conversation's subject gives `ErrSubjectNotAllowed`.
- **Where `Admit` is called.** In production code only by `releaseagent.Agent.Reply` (`runtime/dataplane/internal/releaseagent/agent.go:111-114`), with the subject set to the sender of the last message; the refusal becomes the message "You are not allowed to talk to this agent." (`agent.go:62,183`). On that path a message from anyone but the agent owner is refused entirely: no reply, no run. The engine's adapter `Provider.ForEngine` (`configprovider/engine.go:22-28`, passing the run's `Origin.Subject`) exists but no non-test code calls it.
- **goalagent creates runs without an owner check.** `runtime/dataplane/goalagent` does not import `configprovider`. It sets the run's subject to the sender (`goalagent/agent.go:89`) and calls `engine.Submit` (`agent.go:397`) without comparing the sender with an agent owner or with team membership. `engine.submit` requires account, conversation, trigger event and text, not a subject (`runtime/dataplane/engine/submit.go:88-89`).
- **Directory.** `a2adirectory` resolves only releases with an empty allowed subject (`runtime/dataplane/internal/a2adirectory/directory.go:62`), so a personal agent is never found through A2A.
- **Conversation owner.** It gates adding agents and inviting or changing participants (`protocol/server/participants.go:103,127,158,174`). It does not gate questions or approvals: those are gated by the run starter and by a question's responders (both below).
- **Run starter.** `requireStarter` (`runtime/dataplane/engine/starter.go:20-31`) refuses a command from anyone but the starter, used for abandon, approval, change, replan and suspend (`abandon.go:104`, `approvals.go:188`, `changes.go:75`, `replan.go:120`, `suspend.go:122`). A run with an empty `Origin.Subject` accepts the command from anyone in the conversation.
- **Responders.** Answering a question is gated on its responders: `Obligation.admits` (`runtime/dataplane/engine/obligation.go:160-173`, also used by `KeepPartial`, `partial.go:175-180`), and `requireResponder` for `SubmitAnswer` and `CancelWait` (`waits.go:122,167,183-191`). A question of a run with a starter admits only the starter. Empty responders admit anyone, and a run without a starter yields none (`respondersOf`, `waits.go:195-200`). `SubmitAnswer` starts a run whose subject is the answerer (ADR 0029 decision 8).
- **Who receives run state in a conversation.** Ephemeral frames go to every joined member of the conversation (`protocol/server/ephemeral.go:163-167`, membership `join` read from the journal). Durable events go to every live subscription whose participant is joined (`protocol/server/feed.go:256-294`); `session.deliver` (`protocol/server/session.go:474-480`) only sets the command id and turns widgets into text, it filters nothing by run or starter. Which of progress lines, work items and approvals travel as ephemeral frames and which as durable events was not traced.
- **Agent scope.** `team` (the default) or `personal`; a personal agent's `OwnerUserID` is its creator (`agents.go:90-92,137-138,246-247,303-320`). There is no team entity: the account is the team (ADR 0035 decision 8 lists "groups or teams" as a future trigger).

## Decision (proposed; each made by the owner in conversation)

1. **Every participant has their own personal agent. A personal agent accepts tasks only from its agent owner.** The transport is the existing allowed subject.
2. **A team agent accepts tasks from all members of its team and from nobody else.**
3. **An action on a run without a starter is refused:** cancel, approve, change, pause. This reverses the current behaviour of `requireStarter` (`starter.go:20-31`), where such a run "can be commanded by the conversation".
4. **"Team" means all members of the account,** carried as the account of the caller's token. There is no team entity (ADR 0035 decision 8).
5. **Talking is not tasking.** Someone who may not task an agent (a restaurant on a call, a guest) may still talk to it. Their words never become a new task, never start a run under their own authority, and never extend what the current task was given to do. The starter's run keeps its own tools for that task; the other speaker adds none. This is the target rule. Gaps it does not solve:
   - A question of a run admits only its starter, and `SubmitAnswer` starts a run as the answerer (ADR 0029 decision 8). So a third party's reply cannot feed the starter's task today (open question 7).
   - `releaseagent` refuses a non-owner of a personal agent entirely today (`releaseagent/agent.go:111-114`): no talking either.
   - It conflicts with ADR 0023 decisions 5 and 6, where a personal agent is reachable by its owner only (see "Relations and conflicts").
6. **Interim run state** (progress lines, work items, approvals):
   - team agent: account members who are joined participants of that conversation may see it;
   - personal agent: only the agent owner.
   The check keys on account membership, not on the conversation role. Nothing new is shown to non-participants. Acting on a run stays with the starter (decision 3, ADR 0029 decision 8). Consequence: data a run fetched under the starter's rights (ADR 0029 decision 3, ADR 0036 decision 6) becomes visible to the team members in that conversation.
7. **On a run without a starter, answering its questions is refused too:** `SubmitAnswer`, `CancelWait` and `KeepPartial` (through `Obligation.admits`). Today empty responders admit anyone.

## Consequences

- **Code needed for decisions 1, 2 and 4:** the task-authority check must hold for every run that passes `engine.submit` (`runtime/dataplane/engine/submit.go:87`): the allowed subject for a personal agent, membership of the token's account for a team agent. Both `Submit` (`submit.go:82`) and `SubmitAnswer` (`waits.go:111`, a run as the answerer) call it. Outside tests it holds the only `INSERT INTO robotelos_engine_runs` in the Go code, and `goalagent` is the only caller of the two (`agent.go:368,397`). Where the check is placed is not decided: `submit` knows no agent scope, and `configprovider.ForEngine` is not called. Today only `releaseagent` checks, and only the allowed subject.
- **Code needed for decision 3:** `requireStarter` refuses when `Origin.Subject` is empty. Existing runs without a starter can then no longer be stopped by anyone in the conversation (open question 2). No migration is claimed; none was checked.
- **Code needed for decision 5:** a message from someone who may not task the agent must reach the agent as talk, not as a task: no `Submit`, no `SubmitAnswer` run under that sender, no tool added to the starter's run. `releaseagent` must stop refusing such a sender outright. How a reply of theirs reaches the starter's run is open (open question 7). Not designed here.
- **Code needed for decision 6:** a filter on progress lines, work items and approvals: for a team agent, joined participants who are account members; for a personal agent, the agent owner. Today every joined member gets them (see "Current state"). Not designed here.
- **Code needed for decision 7:** `respondersOf` or `requireResponder` and `Obligation.admits` refuse when the run has no starter, instead of admitting anyone.
- A personal agent stays unreachable through A2A (`directory.go:62`); this ADR does not change that.

## Relations and conflicts

- **[Design: cancel with approval](../architecture/design-cancel-with-approval.md)** section 3.5: a superseding step of a run without a starter is to be refused. Its section 5, item 7, records that this is not built, and `starter.go:20-31` still lets any member act. Decision 3 asks for the refusal for every run.
- **[Agents slice](../architecture/agents-slice.md)** says "a personal agent is not deployed". That is stale: `runtime/controlplane/deploy/deploy.go:289-292,359-360` deploys a personal agent, for its owner only. This ADR follows the code; the slice document is not changed here.
- **ADR 0023 decisions 5 and 6** (Accepted): a personal agent is reachable only by its owner, and the directory answers "known" only where the subject rule admits the principal. Decision 5 here lets others talk to an agent they may not task, so it conflicts with the personal-agent rule; an accepted change of ADR 0023 is needed before it is built. Decision 5 of ADR 0023 also says a team agent is reachable by "the members of the account that the rollout's selector admits"; decision 2 here says all members; whether the selector may narrow that is open.
- **ADR 0029 decision 8** (Accepted): only the run owner's approval, change or stop is taken, and an answer starts a run as the answerer. Decisions 3 and 7 narrow it, they do not contradict it: they remove the starterless exception the code added. Decision 5 leaves open how a third party's reply feeds the starter's run (open question 7). ADR 0035 (Proposed, "Conflicts with accepted decisions") already notes that an account-level stop would widen decision 8.
- **ADR 0034** ([provided agents](0034-provided-agents.md), Accepted as direction): an agent offered to every account has no team in this sense; who may task it is open.
- **ADR 0036 decisions 3, 4, 5, 9, 10** (Accepted as direction): parties reach an agent by audience (3), have their own integrations (4) and connections (9), tools are classified for them (5), and they have limits on open background tasks (10), which implies parties start tasks. Decision 2 here ("nobody else") read literally forbids that (open question 8). ADR 0036 decision 6 (a party sees only its own conversations; members see operational data) is close to decision 6 here.
- **ADR 0044 decision 4** (Proposed): "a person with access" may observe an A2A task through the conversation. Decision 6 narrows that to account members who are joined participants (team agent) or the agent owner (personal agent).
- **[Authorization README](../architecture/authorization/README.md) question 15** (which member roles hold the invoke right by default): answered by decisions 2 and 4, all members, only when this ADR is accepted.

## Open questions

1. **Removal staleness.** How quickly a member removed from the account, or a changed agent owner, stops being able to task the agent: live check or snapshot with a bound (ADR 0035 decision 6).
2. **Starterless runs.** Who stops a run without a starter once decision 3 holds (an account administrator, a timeout, nobody), and whether `engine.Submit` should refuse an empty subject so that no such run is created.
3. **Agent-to-agent authority.** Whether an agent may give another agent a task, and as whose subject.
4. **Group addressing.** In a conversation with several agents, a message addressed to all of them: which agents may take it as a task.
5. **Who is an account member in a conversation.** Whether a principal outside the account can join a conversation today (for example as `guest`) was not verified. Decision 6 assumes the check can tell account members from other participants.
6. (Closed by decision 7: answering a question of a run without a starter is refused.)
7. **A third party's reply.** How the words of someone who may not task the agent (decision 5) can feed the starter's task, given that a question admits only the starter and `SubmitAnswer` starts a run as the answerer.
8. **Represented parties.** May a party represented under ADR 0036 (decisions 3, 4, 5, 9, 10) give tasks in their own conversation? Decision 2 ("nobody else") read literally forbids it. Whatever the answer, a party token must not be treated as an account member.

## Alternatives considered

- **Keep commands on starterless runs open to the conversation.** Simpler, but anyone who joins can stop or approve work done in another's name.
- **A team entity inside the account.** More precise, but it is a new resource and an ADR 0035 trigger; not needed for the owner's decisions.
- **Interim state for the starter only.** Considered before decision 6; the owner chose team visibility within the conversation.
