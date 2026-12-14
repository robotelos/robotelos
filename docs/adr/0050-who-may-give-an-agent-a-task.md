# ADR 0050: Who may give an agent a task

- **Status:** Proposed, 2026-12-14. Decisions 1 to 3 were made by the owner in conversation; the ADR as a whole is not accepted. Decision 4 is an interpretation that awaits the owner's confirmation. The two entries under "Proposals, not decided" are not decisions. Being Proposed, this ADR amends no accepted ADR (see "Relations and conflicts").
- **Implemented:** no. Documentation only (issue robotelos/robotelos#389).
- **Date:** 2026-12-14
- **Scope:** Which principal may give a deployed agent a task (start a run), and who may act on a run once it exists. Not what a run may do once started (effective rights: [ADR 0035](0035-fine-grained-authorization.md), Proposed), not party access in detail ([ADR 0036](0036-party-access-to-agents.md)), not agent-to-agent calls (open question).
- **Depends on:** [ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md), [ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md).
- **Evidence:** the code on `main` at e5a8e1a7, read on 2026-12-14, nothing run. Every code claim below is "read, not run".

## Terminology

The word "owner" means four different things today. This ADR uses the qualified names.

- **Agent owner:** the member who created a personal agent (`agents.owner_user_id`, `OwnerUserID` in `runtime/controlplane/agents/agents.go`). A team agent has none.
- **Allowed subject:** the subject a deployment of a personal agent admits, `"par_" + owner_user_id` (`runtime/controlplane/deploy/deploy.go:292`). Empty for a team agent.
- **Conversation owner:** the principal that created a conversation, a participant with role `owner` (`protocol/server/commands.go:309-311`). It is not the agent owner.
- **Owner of an agent participant:** the `Owner` field of an agent's participant entry, set to the conversation's creator (`protocol/server/commands.go:317`).
- **Run starter:** the subject in a run's `Origin.Subject`, the sender of the message that started the run (`runtime/dataplane/goalagent/agent.go:89`). ADR 0029 decision 8 calls this person the run owner.
- **Team:** see decision 4.

## Current state (read, not run)

- **Allowed subject chain.** `agent_rollouts.allowed_subject` (`db/control/migrations/20261119170000_rollout_allowed_subject.sql`) is written at deploy (`deploy.go:408-410`), carried by fleet sync (`runtime/controlplane/fleetsync/fleetsync.go:207`, `allowed_subject` in the fleet v1 protocol, `api/robotelos/fleet/v1/fleet.pb.go:243-245`), stored in `serving_releases.allowed_subject` (`db/data/migrations/20261119180000_serving_allowed_subject.sql`, `releasestore/releasestore.go:176-180,381`) and checked in `configprovider.Provider.Admit` (`runtime/dataplane/internal/configprovider/provider.go:77`): a non-empty allowed subject that differs from the conversation's subject gives `ErrSubjectNotAllowed`.
- **Where `Admit` is called.** In production code only by `releaseagent.Agent.Reply` (`runtime/dataplane/internal/releaseagent/agent.go:111-114`), with the subject set to the sender of the last message; the refusal becomes the message "You are not allowed to talk to this agent." (`agent.go:62,183`). On that path a message from anyone but the agent owner is refused entirely: no reply, no run. The engine's adapter `Provider.ForEngine` (`configprovider/engine.go:22-28`, passing the run's `Origin.Subject`) exists but no non-test code calls it.
- **goalagent creates runs without an owner check.** `runtime/dataplane/goalagent` does not import `configprovider`. It sets the run's subject to the sender (`goalagent/agent.go:89`) and calls `engine.Submit` (`agent.go:397`) without comparing the sender with an agent owner or with team membership. `engine.submit` requires account, conversation, trigger event and text, not a subject (`runtime/dataplane/engine/submit.go:88-89`).
- **Directory.** `a2adirectory` resolves only releases with an empty allowed subject (`runtime/dataplane/internal/a2adirectory/directory.go:62`), so a personal agent is never found through A2A.
- **Conversation owner.** It gates adding agents and inviting or changing participants (`protocol/server/participants.go:103,127,158,174`). It does not gate questions or approvals: those are gated by the run starter and by a question's responders (both below).
- **Run starter.** `requireStarter` (`runtime/dataplane/engine/starter.go:20-31`) refuses a command from anyone but the starter, used for abandon, approval, change, replan and suspend (`abandon.go:104`, `approvals.go:188`, `changes.go:75`, `replan.go:120`, `suspend.go:122`). A run with an empty `Origin.Subject` accepts the command from anyone in the conversation.
- **Responders.** Answering a question is gated on its responders: `Obligation.admits` (`runtime/dataplane/engine/obligation.go:160-173`, also used by `KeepPartial`, `partial.go:175-180`), and `requireResponder` for `SubmitAnswer` and `CancelWait` (`waits.go:122,167,183-191`). Empty responders admit anyone, and a run without a starter yields none (`respondersOf`, `waits.go:195-200`).
- **Agent scope.** `team` (the default) or `personal`; a personal agent's `OwnerUserID` is its creator (`agents.go:90-92,137-138,246-247,303-320`). There is no team entity: the account is the team (ADR 0035 decision 8 lists "groups or teams" as a future trigger).

## Decision (proposed)

1. **(owner) Every participant has their own personal agent. A personal agent accepts tasks only from its agent owner.** The transport is the existing allowed subject.
2. **(owner) A team agent accepts tasks from all members of its team and from nobody else.**
3. **(owner) An action on a run without a starter is refused:** cancel, approve, change, pause. This reverses the current behaviour of `requireStarter` (`starter.go:20-31`), where such a run "can be commanded by the conversation".
4. **(interpretation, awaiting the owner's confirmation) "Team" means the Members of the account,** carried as the account of the caller's token. There is no team entity (ADR 0035 decision 8).

## Proposals, not decided

- **Talking is not tasking.** Others may talk to an agent (a restaurant on a call, a guest), but that never creates a task and never uses the agent's tools or secrets.
- **Interim state belongs to the starter.** A run's interim state (progress lines, work items, approvals) is visible only to its starter.

## Consequences

- **Code needed for decision 1 and 2:** the task-authority check must hold for every run that passes `engine.submit` (`runtime/dataplane/engine/submit.go:87`): the allowed subject for a personal agent, membership of the token's account for a team agent. Both `Submit` (`submit.go:82`) and `SubmitAnswer` (`waits.go:111`, a run as the answerer) call it. Outside tests it holds the only `INSERT INTO robotelos_engine_runs` in the Go code, and `goalagent` is the only caller of the two (`agent.go:368,397`). Where the check is placed is not decided: `submit` knows no agent scope, and `configprovider.ForEngine` is not called. Today only `releaseagent` checks, and only the allowed subject.
- **Code needed for decision 3:** `requireStarter` refuses when `Origin.Subject` is empty. Existing runs without a starter can then no longer be stopped by anyone in the conversation (open question 2). No migration is claimed; none was checked.
- **Code needed for the visibility proposal, if accepted:** a filter on progress, work items and approvals by starter. Not designed here.
- A personal agent stays unreachable through A2A (`directory.go:62`); this ADR does not change that.

## Relations and conflicts

- **[Design: cancel with approval](../architecture/design-cancel-with-approval.md)** section 3.5: a superseding step of a run without a starter is to be refused. Its section 5, item 7, records that this is not built, and `starter.go:20-31` still lets any member act. Decision 3 asks for the refusal for every run.
- **[Agents slice](../architecture/agents-slice.md)** says "a personal agent is not deployed". That is stale: `runtime/controlplane/deploy/deploy.go:289-292,359-360` deploys a personal agent, for its owner only. This ADR follows the code; the slice document is not changed here.
- **ADR 0023 decision 5** (Accepted): a team agent is reachable by "the members of the account that the rollout's selector admits". Decision 2 says all members; whether the selector may narrow that is open. Decision 1 matches its personal-agent rule.
- **ADR 0029 decision 8** (Accepted): only the run owner's approval, change or stop is taken. Decision 3 narrows it, it does not contradict it: it removes the starterless exception the code added. ADR 0035 (Proposed, "Conflicts with accepted decisions") already notes that an account-level stop would widen decision 8.
- **ADR 0034** ([provided agents](0034-provided-agents.md), Accepted as direction): an agent offered to every account has no team in this sense; who may task it is open.
- **ADR 0036 decisions 3, 5, 6, 10** (Accepted as direction): parties reach an agent by audience (3), tools are classified for them (5), they see only their own conversations (6), and they have limits on open background tasks (10), which implies parties start tasks. The "talking is not tasking" proposal would conflict with decision 10 and narrow 3 and 5 for parties; decision 6 is close to the visibility proposal.
- **ADR 0044 decision 4** (Proposed): "a person with access" may observe an A2A task through the conversation. The visibility proposal would limit that to the starter.
- **[Authorization README](../architecture/authorization/README.md) question 15** (which member roles hold the invoke right by default): answered by decision 2, all members, only when this ADR is accepted.

## Open questions

1. **Removal staleness.** How quickly a member removed from the account, or a changed agent owner, stops being able to task the agent: live check or snapshot with a bound (ADR 0035 decision 6).
2. **Starterless runs.** Who stops a run without a starter once decision 3 holds (an account administrator, a timeout, nobody), and whether `engine.Submit` should refuse an empty subject so that no such run is created.
3. **Agent-to-agent authority.** Whether an agent may give another agent a task, and as whose subject.
4. **Group addressing.** In a conversation with several agents, a message addressed to all of them: which agents may take it as a task.
5. **The two proposals** above and the team interpretation (decision 4) need the owner's answer.
6. **Answering.** Whether decision 3 also covers answering a question of a run without a starter. The owner's list (cancel, approve, change, pause) has no "answer". Today anyone in the conversation may answer, and an answer taken by `SubmitAnswer` makes a run as the answerer.

## Alternatives considered

- **Keep commands on starterless runs open to the conversation.** Simpler, but anyone who joins can stop or approve work done in another's name.
- **A team entity inside the account.** More precise, but it is a new resource and an ADR 0035 trigger; not needed for the owner's decisions.
