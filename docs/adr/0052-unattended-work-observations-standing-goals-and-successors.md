# ADR 0052: Unattended work: observations, standing goals and successors of achieved goals

- **Status:** Accepted, 2026-12-21. The owner took every recommendation of decisions 1 to 9 and decided decision 10.
- **Implemented:** in part. Epic robotelos/robotelos#592, milestones M3 to M8 (PR robotelos/robotelos#810), built the engine side: standing goals, watch steps, observations as wake hints, allowances, delivery gates, quarantine and compaction. Issues #771, #772 and PR #816 added the budget of model calls and background claim order. Slices 1 to 5 are built: the planner sets up what repeats (plan 3.21 and 3.24), the gateway takes signed observations (robotelos/robotelos#834, plan 3.25), an undone effect starts a successor (robotelos/robotelos#835, plan 3.26), events start a round within a firing limit (robotelos/robotelos#836, plan 3.27), and an allowance can name a standing goal (robotelos/robotelos#837, plan 3.28). Not built: slice 6; nothing outside tests calls `engine.Allow`.
- **Date:** 2026-12-21
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29), decision 6: the open question on the cap is answered; there is no limit of open goals, and the limit of standing goals per owner stays until a budget per owner exists.
- **Scope:** How work starts and continues without a person's message: schedules, events from outside, and what happens to a goal that was achieved when the world changes later. Not the user-facing contract for responsibilities (robotelos/robotelos#597), not notification channels (#595), not the ReAct strategy (#775).
- **Answers:** robotelos/robotelos#294 (scenario S34).
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (with its compaction amendment), [ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md), [ADR 0050](0050-who-may-give-an-agent-a-task.md) (Proposed).
- **Evidence:** the code on `main` at the merge of PR #816, read on 2026-12-21. The plan and its review notes are in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md`, part 3.

## In short

**Problem.** The assistant should keep working while the person is away: watch a price, repeat a briefing, react when something changes. Issue #294 proposed one shape for this; most of the engine side was built for epic #592, partly differently. The open question was what unattended work may do and how events reach it.

**Options.**

- A separate goal manager service with its own priorities
- An event decides a watch from its own value
- An event only wakes a run, and an authorised reading decides (chosen)
- A continuous model loop or a judge model for completion

**Decision.** The engine stays the only authority of progression. An observation arrives signed per source and account, and only wakes runs; the next authorised reading decides. Repeated work is a standing goal (a period or observation keys), each slot is decided once, with a firing limit (default 4 per day). An achieved goal whose effect is undone gets a successor that asks the person and does only what was undone again, taken by code from the stored plan; it is never reopened. Unattended work is read-only unless the person gave an allowance in advance.

## Context

Issue #294 proposed one shape for unattended work: no model loop that watches, observations as authenticated events, deterministic matching, and a model only when a goal is planned or revised. Most of the engine side of that shape was built for epic #592, and some of it deviates from the proposal. This ADR records what exists, and asks the owner to decide what is still open.

### What exists (read, not run, except where a test is named)

- **Watch step** (`engine/observe.go`, plan field `watch`). A plan step reads a source every period until a typed condition holds or its horizon passes. The run sleeps on a durable `TIMER` wait between two readings. Readings are spread (`engine/spread.go`), may be shared between runs (`engine/share.go`), and are compacted (`engine/compact.go`, ADR 0002 amendment).
- **Standing goal** (`engine/standing.go`, tables `robotelos_standing_goals` and `robotelos_standing_slots`). A goal that is kept, not achieved once. Every period one slot falls due and starts one finite run (`SpawnDue`). Each slot is decided once, across any number of engines (`TestSG2_ManyEnginesMakeExactlyOneRunPerSlot`). A standing goal has a budget of slots (`max_slots`), a horizon (`until_at`) and policies for catch-up and overlap. A skipped slot is told once per streak. Since PR #816, slot runs are background work in the claim.
- **Observation** (`engine.Observe`, table `robotelos_observations`). It is a versioned record of what a source said about a key. It is a **wake hint only**: it wakes the runs whose watch set holds the key, and the next authorised reading decides (plan 3.15, "Deviation from the M4 row"). A stale version, a duplicate, or an event of another account changes nothing (tests `TestE1` to `TestE6`).
- **Fire gate and allowance** (`engine/fire.go`, `engine/allowance.go`). Before a step is sent, the policy is asked again, the capability version is checked, and an approval given by an allowance must still hold. An allowance is a yes given in advance: one capability, conditions on the input, an end, and a number of uses. Runs of a standing goal never use an allowance: they ask (plan 3.16).
- **Budgets.**
  - Slots per standing goal: `max_slots`.
  - Model calls per run: `ROBOTELOS_ENGINE_MAX_MODEL_CALLS`, default 64 (#771). A run that has spent them ends with `BUDGET_SPENT`.
  - Wall-clock time is not budgeted, on purpose (#771).
- **Delivery gates** (`notify/gate.go`). The person's own rules decide whether the agent may speak now, on which channel, and how often (plan 3.17).
- **Goals.** `ACHIEVED` is final (`internal/goals/goal.go`). There is no reopen transition and no successor link. `engine.RequestFactChange` revises only `RUNNING` runs, and nothing outside tests calls it.

### What is missing

1. A production caller for each of `Stand`, `Observe` and `Allow`. Today the planner cannot write a standing schedule, a watch key or a request for an allowance, and no ingress verifies an outside event.
2. An answer for an achieved goal whose result is undone later, scenario S34a: the restaurant cancels a confirmed table.
3. An event trigger for standing work ("if a booking of mine is cancelled, tell me"). Today a standing goal fires by period only.
4. A firing limit for event-triggered work.

## Decisions

The owner decided on 2026-12-21 to follow the recommendation of every item. Items 1, 2 and 6 restate what is built and are confirmed. The others are new and are built by the slices below.

1. **No new service; the engine stays the only authority of progression.** Built. *Decided: confirmed.* A Goal Manager service with priorities stays rejected, as #294 proposed.
2. **An observation never decides; it only wakes.** Built (M4). The alternative was that an event decides a watch from its own value. That would let a forged or replayed event steer a run, and would give one fact two sources of truth. *Decided: confirmed.* *What this means for decision 4 (robotelos/robotelos#880):* a report that an effect was undone starts a run, and that run changes nothing on the report alone. It asks the person, and says that the report was not checked. No allowance answers that question, because a wrong report would then do the work twice. When a capability can read one booking, the read confirms the report before anyone is asked; no capability can today. A source may report only the keys it was given.
3. **Ingress of observations: signed, per source, bound to an account.** New. A source gets a secret per account, stored like other connection secrets. The gateway verifies an HMAC signature over the body, its timestamp and a delivery id, and calls `engine.Observe` with the account the secret belongs to, never one from the body. *Decided: HMAC first*, because providers commonly offer it. Mutual TLS can follow as a second scheme. *Alternative:* only pull through watch steps, with no push at all. That is simpler, but slower and costlier for sources that can push.
4. **An achieved goal is followed by a successor; it is not reopened.** New, and the plan builds the successor (plan 3.6, FR-104). When a trusted observation says that the effect of an achieved goal was undone before the goal's horizon, the engine starts a new run whose goal names the old one (`follows: <goal id>`). The old goal stays `ACHIEVED`, with the undo recorded as a fact on it. The person is told once, and the new run does only what was undone again (amended on 2026-12-29, below). *Decided: successor.* It keeps two invariants that every reader relies on: one goal per run, and `ACHIEVED` is final. *Alternative:* an `ACHIEVED -> ACTIVE` transition with a `goal.reopened` event. That needs an audit of every reader of `ACHIEVED`, and a run that ended has to be revived.
   *Amended on 2026-12-29: only what was undone is done again, and no model plans it.* The first form asked a model to plan the whole first request again. When that request had asked for a table and a taxi, the person was asked to book the taxi a second time although it still stood. Now code takes the step that made the undone effect from the stored plan, with the values that were last agreed. A step that was one of several alternatives comes with its whole set, and lookups that its inputs came from are done again. What else the goal did is not planned, not asked about and not booked: the question and the report say that it still stands. When code cannot take the step from the plan, or the capability is gone or no longer allowed, the person is told that it was cancelled, and nothing is booked. *Alternative:* plan the whole request again and tell the model what still stands. That leaves a second booking to the attention of a model.
5. **Horizon of a goal.** New. A goal may carry `valid_until`. Code derives it from a typed input of the plan, such as the date and time of a reservation, and the model never writes it. An observation after the horizon starts no successor and no model call (S34b). A goal without a typed time has no horizon, so it never gets a successor. *Decided: as stated.*
6. **Unattended work is read-only unless the person said yes in advance.** Built in part: the fire gate, allowances, and standing runs that ask instead of using an allowance. Open question for the owner: may a standing goal's run use an allowance that its owner gave? Example: "every Friday, book our usual table, up to 4 people, until March". *Decided: yes, but only an allowance whose conditions name the standing goal.* A general allowance would then never let a schedule write unasked. *Enforced for every capability (robotelos/robotelos#878):* a step with an effect in a run that nobody started waits for a yes, also when its capability asks for none in a run of the person; only a capability declared notify-only, such as a reminder, is exempt.
7. **Event-triggered standing work is a standing goal with a trigger.** New. A standing goal gets `on`: either a period, as today, or a list of observation keys. An observation on such a key, within the standing goal's horizon, spends one slot and starts one finite background run. The slot is keyed by the observation's key and version, so a duplicate event starts nothing. No separate "concern" type is added. *Decided: as stated.* It reuses slots, budgets, notices and the claim order that exist.
8. **Firing limit.** New. An event-triggered standing goal may start at most `max_per_period` runs per period. An event beyond the limit is recorded as a skipped slot and told once per streak, as a budget skip is today. *Decided: default 4 per day, set per standing goal, with a platform maximum.*
9. **What stays out.** As #294 proposed: no continuous model loop or continuation prompt, no judge model for completion, and no guards inside the behaviour tree until S34 is measured. *Decided: confirmed.*

10. **Reliable schedules, after DBOS and Temporal.** Decided by the owner (2026-12-21): follow the recommendations below, and test that no slot fires twice and none is lost. Robotelos already uses the pattern both share: at-least-once scheduling made exactly-once by a key derived from the schedule and the due time. DBOS uses the workflow id `sched-<name>-<time>`; Temporal appends the due time to the workflow id; Robotelos keys the slot `(standing_id, slot)` and derives the run id from `standing/<id>/<slot>`. The decision about a slot and the advance of the schedule are one transaction under `FOR UPDATE SKIP LOCKED`, so no engine is a leader (DBOS takes a lock per application version; Temporal runs one workflow per schedule). Taken over:
    - **Catch-up window** (Temporal's `catchup_window`). A standing goal has a window; a slot found later than that after its due time is skipped as `SKIPPED_LATE`, and the person is told once per streak. Zero means no window. Goals that the planner sets up get one hour, or the period when that is shorter.
    - **Pause after a failed round** (Temporal's `pause_on_failure`). When the run of the latest slot stopped and was paused for someone to look at, the next slot pauses the standing goal (`end_reason = 'failure'`) and tells the person once. Always on: a schedule that fails every morning should not keep trying unseen.
    - **Jitter** within a bound (robotelos/robotelos#827): the run of a slot starts up to `jitter_seconds` later, by an offset derived from the slot; the decision is not delayed. Calendars that the planner sets up get one minute.
    - **Idempotency key for outbound channels**: already built. A notification is keyed `(event_id, destination_id)`, the channel gets that key on every attempt, and an outcome in doubt is settled by the channel's lookup, never by sending again.
    - Not taken over: **buffer one** as an overlap policy. `skip` and `queue` cover what a person needs; it can follow when a case asks for it.
    - **Daylight saving time stays as built** (plan 3.20): a local time that the spring change skips falls due just after the skip, and one that the autumn change repeats falls due once, at the first. Temporal skips the first and runs the second twice, and EventBridge skips the first; for messages to a person, once and never lost is the better rule.

## Slices, in order

Each slice gets an issue with a deterministic test: scripted model, real PostgreSQL, provider stub.

1. **Planner writes a standing schedule and watch keys.** A plan field `standing` (period, horizon, budget) is validated at admission, and the gateway calls `Stand` after admission. It closes the open gap of plan 3.14 (M3). Built: the planner's STANDING answer (PR robotelos/robotelos#819, plan 3.21), and listing, pausing, resuming and ending a schedule in words (PR robotelos/robotelos#831, plan 3.24).
2. **Signed observation ingress** (decision 3). Built (robotelos/robotelos#834). Gateway endpoint, secret per source and account, replay window, delivery id, and tests for a forged, replayed and cross-account event.
3. **Horizon and successor** (decisions 4 and 5). Built (robotelos/robotelos#835). `valid_until` is derived by code, a `goal.undone` fact goes on the achieved goal, and a successor run follows. Scenarios S34a, S34b and S34c.
4. **Event trigger and firing limit** (decisions 7 and 8). Built (robotelos/robotelos#836). Scenarios Q1 (asks before booking) and Q2 (one run per Friday across a restart).
5. **Allowance for a standing goal** (decision 6). Built (robotelos/robotelos#837).
6. **The person's yes becomes an allowance.** Not built. An approval card can say "also next time, up to …", which writes an allowance through the run starter's identity (ADR 0029). Today `Allow` has no production caller.

## Consequences

- Unattended work reuses the run, the goal, the claim and the ledger. No second controller is added. The new surface is the signed ingress, which is where tenant isolation matters most.
- `ACHIEVED` stays final, so no reader of goal states changes. The history of an undone result lives on the old goal as a fact, and in the successor's link.
- Every unattended run is bounded three ways: by the slots or firing limit of its standing goal, by the budget of model calls of a run, and by the delivery gates of its owner.

## Alternatives considered

- **A Goal Manager service** that schedules and prioritises goals. Rejected in #294 and ADR 0002: it would be a second authority of progression.
- **Reopening achieved goals.** See decision 4.
- **A separate "concern" table with its own lifecycle.** It would duplicate slots, budgets, notices and claim order. Decision 7 adds a trigger to standing goals instead.
- **A model that watches** (a continuation loop). Rejected: cost and reliability would depend on the model, which is against [ADR 0020](0020-two-execution-strategies-goal-task-and-react.md) and [ADR 0028](0028-measurement-and-the-small-model-benchmark-protocol.md).

## Open questions

- Does a standing goal count toward the cap of five open goals? Today only its runs count (plan 3.13).
- What is the minimum polling period of a watch in production? `MinWatchEvery` is one second for tests (plan 3.6).
- Settled by decision 7: an observation of a key that an event-triggered standing goal names is kept and starts its run. An observation of a key that nothing watches or names is still dropped (plan 3.15).
