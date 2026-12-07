# Design note: the task contract, input obligations and context fill (for approval)

> Status: TARGET | 2026-11-25 | Built: steps A to E, by section 4b of the ledger `ROBOTELOS-AGENT-PROGRESS.md` (not rerun); G2 to G6 are open. Path pinned by three migrations and a pgTAP test.

**Where the open parts continue (added 2026-11-25).** This note stays the authority for the task contract, the input obligation and the rules of context fill (its section 4). What is built of it is summarised in [DESIGN-DETERMINISTIC-PLANNING.md](DESIGN-DETERMINISTIC-PLANNING.md), section 1 (open slots, versioned obligations, answers without re-planning; read in `runtime/dataplane/engine/answers.go`, `openinputs.go`, `obligation.go` and `db/migrations/20261123100000_input_obligations.sql`). Two open parts are mechanisms there: **context fill** from the source `history` is the prototype PI-7 (with a concrete, word-free meaning of "consequential field"), and the obligation kind **`choice`** is needed by the prototype PI-8 (an entity named by its display name). Not built and not scheduled: the `delegate` mode, the sources `preference` and `account`, one combined question over several waiting tasks. Whether a Task gets a table of its own (problem 6 below) is decided: it does not ([ADR 0026](../../adr/0026-persistence-of-task-and-effect.md)).

## Background (carried over from the superseded note `DESIGN-EARLY-GOAL.md`, removed 2026-11-27)

**Problem.** When planning needed a value from the person ("which model?"), the engine asked, ended the run, and started a new run on the answer. The Goal was created only when a plan was adopted, so between the question and the answer no durable object said "this work was requested and waits for you": the wait row pointed at a run that had ended, and the answer's run had no link to the request except the copied text. The decision to settle was MA-AGENT-01, "the same accepted Goal resumes after the input".

**Decision of the earlier note, and what replaced it.** It proposed to create the Goal when the request is accepted, in a new status `PLANNING`, before any plan exists, and to abandon it with a reason when planning ends without a plan. This note replaced that on 2026-11-23: a plan is adopted with open slots and answers fill them (section 3), so an early `PLANNING` Goal is not needed. The `PLANNING` status was not adopted.

Status when written: proposed, not implemented. It replaces DESIGN-EARLY-GOAL.md (removed 2026-11-27). Decision to settle: MA-AGENT-01, "the
same accepted Goal resumes after the input", and the shape of work that needs more than one capability.

Sources: the book "Reliable Conversational Agents" v1.4 (Task Planner leaves, 5.3 to 5.5; execution waits, 5.9; input
obligations, 9.4; delegation, 9.2, 9.3, A.7), `engine/planning.go`, `engine/waits.go`, `taskplanner/slots.go`,
`goals/goal.go`, the PRD and the architecture document of this folder.

## Vision this note serves

A Goal can need several tasks, because several capabilities are needed. A task is the use of a capability. The capability can
be a tool, a ReAct agent, or an agent that has its own Goal Manager and Task Planner. The parent must not need to know which.
Input that a task needs travels up the tree to the person, and the answer travels back down.

## Problems with today's behaviour

1. A planning question ends the run. The partial plan is thrown away and the answer starts a new run that plans again from the
   request text. The Goal exists only after a complete plan is adopted.
2. All missing values of all steps are batched into one question (`planAsks`), at most two rounds. Nothing is per task, so a
   task cannot wait for its input while other tasks go on.
3. The planner sees only the request with the earlier answers. Conversation history and preferences are not offered, so every
   missing value is asked, unless the model guesses.
4. An INPUT answer is not bound to a versioned question. The wait row (`robotelos_engine_waits`) has an id, a status, an expiry
   and the asks as `payload`, but no version and no permitted responder. An APPROVAL wait already has what the book asks for:
   a `node_key` (the tree node that waits) and a `fingerprint` (this step, this input, this plan, this capability version),
   and its yes or no is a command (`APPROVE`, `REJECT`) that the engine checks against the open approval. This note extends
   that pattern to INPUT; it does not invent a second one.
5. The database allows one open INPUT wait per conversation (`robotelos_engine_waits_one_open_input`). Several waiting tasks need
   several obligations, so that index has to change.
6. A plan is stored as JSON on the run (`robotelos_engine_runs.plan`, with `plan_revision` and `robotelos_engine_plan_revisions`).
   There is no row per task. Task state is derived from the plan and the operations (`robotelos_engine_operations`, keyed by
   node). "Task states" below are therefore a view over those, not a new table, unless the first slice shows it must be one.

## 1. One task contract, two declared modes

The parent sees a task through one contract, whatever stands behind the capability.

**Mode `invoke`.** A bounded call: a tool, a model call, a ReAct helper that has no responsibility of its own. The call has a
stable operation identity (as today). The outcome is `SUCCEEDED`, `FAILED` or `UNKNOWN`, with evidence. This is the ordinary
capability of the book (A.7: "a bounded local helper can remain an ordinary capability").

**Mode `delegate`.** An agent that keeps responsibility after the parent restarts, runs its own strategy (ReAct, Goal, tree)
and reports. It needs the offer and acceptance protocol of the book (9.2):

- an immutable offer: parent, one logical recipient, exact work and criterion revision, permitted capabilities, budget,
  deadline, contract version, and a stable delegation identity with a digest of its meaning;
- acceptance recorded once, creating a commitment in the recipient;
- progress with a cursor; the recipient owns its own transitions; the parent evaluates its own Goal;
- a lost acceptance is reconciled with the same logical recipient. Retargeting to another agent is refused until applied
  effects are adopted and conflicting outstanding requests are closed (9.3).

The planner and the Behavior Tree see the same task states in both modes. The mode is a declared property of the capability,
so the orchestrator does not need the implementation, but it does need to know whether responsibility moves.

**Task states** (the parent's view): `PENDING`, `READY`, `RUNNING`, `WAITING` (with a reason), `SUCCEEDED`, `FAILED`,
`UNKNOWN`, `CANCELLED`. Waiting for input is not failure. A child's failure does not prove the parent's Goal impossible, and a
child's acceptance does not activate the parent's Goal (book 5.9).

## 2. Input is a versioned obligation

A task is `WAITING` with reason `INPUT_REQUIRED` and an **input obligation**:

| Field | Meaning |
|---|---|
| `obligation_id`, `version` | Identity of the question and its generation; a change of the asked terms raises the version |
| `execution`/`task` | What is waiting |
| `kind` | `information`, `choice` or `approval` |
| `asks` | The values as data: capability, field, reason (`MISSING`, `CONFIRM`, `INVALID`), assumed value for `CONFIRM` |
| `permitted_responders` | Who may answer; for an approval, whoever policy names |
| `expires_at` | Expiry |
| `digest` | Of the exact action and terms presented, for an approval |

Rules, from the book (9.4, A.7):

- An answer names the obligation id, the expected version and the responder. The server validates it against the current
  obligation. A stale, expired, wrong-responder or changed-terms answer cannot advance the work.
- The first valid answer commits; a later answer to a resolved obligation leaves it intact. A repeat of the same command id
  returns its recorded disposition.
- A valid answer makes the task eligible again. It is not proof that an effect happened.
- A question is shown to the person from the saved obligation, in any channel. The buttons are not the authority.

This also answers "who may answer": the obligation says. **Changed 2026-11-23, step D1:** the default is the principal that
started the run (the same rule as for an approval, `ErrNotYourWork`), not any member. The plan now continues in one run under the
starter's authority, so an answer is a value for the starter's request and must not let another member steer what is then done with
the starter's authority. A wider list (`responders`) is for a later, explicit decision.

## Corrections after reading the earlier version and measuring real models (2026-11-23)

- **Independent steps do not run side by side.** The note said "independent tasks keep running while others wait". The behavior tree is
  a sequence, and in the earlier version parallel execution is switched off on purpose for steps with an effect (only read-only groups are
  analysed). A step that waits for the person holds back the steps after it. The planner prompt's "steps run at the same time" is not what
  the tree does.
- **What waits is in the plan.** `Step.Open` names the values a step still waits for, and the tree holds the step back (`AwaitInput`);
  the obligation row is the durable question and its answer, no longer the gate.
- **The code reads no words.** A number the model calls the person's must be in the request (digits, or a quote the code finds in it);
  a turn that is not an answer leaves the question open and it is asked again; no list of words in any language is in the code.
- **Open limit:** an answer and a change in one sentence. The answer is taken, the change is dropped.

## An answer and a change in one sentence (2026-11-23)

Measured: "four people, and the taxi at 18:30" — the answer is taken by some models and not by others, and the change is dropped, because
only open values are accepted.

**Design.** The change is a value, not a new request, so it goes the same checked way as an answer, and no planner is called:

- The interpreter is told two kinds of values: the open ones the person is asked for (`<open_value>`), and the values already in steps
  that have not started, which the person may change (`<known_value field="step.field" now="…">`). It returns both in the same `values`
  list, by name. The names of known values always carry the step (`taxi.time`), so they cannot be taken for an open one.
- The agent splits the list: values of open fields are the answer; values of known fields are changes. Changes are sent only together with
  a complete answer. A turn that only changes something while a question is open is not an answer, and the question is asked again;
  to change a plan without answering, the person answers first (a limit, noted in the ledger).
- The engine applies the answer and the changes in one decision and one plan revision. A change must name a step that has not started
  (no operation exists for it), a field of its input, and the whole input of that step must still pass the capability's contract. If any
  part is refused, nothing is applied and the question stays open, as for a wrong answer.
- A change never touches a step that took effect: that is the replan path, which exists already and is unchanged.

## Step D mechanism (slice 1)

- **Recording.** The application records the answer as a command (`ANSWER`, with the obligation id, version, responder and values),
  like an approval or a change of plan; the engine decides. The application pre-checks with `Obligation.Accept` so the caller learns
  why an answer is refused, and the engine checks again, because it owns the progress.
- **Applying.** The engine accepts the answer (`Accept`), fills the step's input from the capability contract (`Fill`), and in one
  decision: writes a new plan revision with the step's filled input and a new digest (`Plan.WithStepInput`,
  `robotelos_engine_plan_revisions`), resolves the obligation, and marks the command applied. The step then runs under its new
  operation key; the old key never ran, so nothing is sent twice.
- **Refusals** (stale version or id, expired, closed, wrong responder, incomplete, outside the contract) change nothing but the
  command's recorded outcome.
- **Not in D1:** turning words into values (D2, the interpreter proposes `{field, value}`).

## 3. The tree: input travels up, answers travel down

1. A child's planner finds a missing value. The child's task becomes `WAITING` with an obligation of its own.
2. The child reports `WAITING/INPUT_REQUIRED` to the parent task, with the obligation. The child never talks to the person.
3. The parent (the orchestrator of that Goal) first tries to **fill** the asks from context (section 4). What it cannot fill
   is shown to the person as **one question** that lists the open obligations of all waiting tasks, each keeping its own id
   and version.
4. The answer is split by obligation, validated against each, and delivered to the task that asked. Independent tasks keep
   running while others wait. The Goal is `BLOCKED` only if no runnable work is left (the status exists in `goals`).
5. The plan is adopted as soon as it is structurally valid, with its open slots recorded on the tasks. No re-plan is needed
   to use an answer. A re-plan happens only if the answer changes the work (an amendment), under the Goal's revision rules.

Scope: one parent per Goal, with clear child acceptances. The book says a global orchestrator "is not a required global
authority over every peer's private state" and that none is needed for the first slice. The orchestrator of a conversation
is the owner of that conversation's Goals, not a shared scheduler for all agents.

## 4. Context fill: ask only what cannot be filled

Before an obligation is shown, the owner of the Goal looks for values in context. The model proposes; code validates and
decides (the existing principle of `ClassifySlots`).

| Source | Example | Provenance label (new) |
|---|---|---|
| Earlier answers and statements in this conversation | "the model is the small one" said before | `history` |
| Scoped, fresh preferences of the person | prefers open-source tools | `preference` |
| Account data the person may use | the default billing account | `account` |

Each filled value carries `source`, a reference to the record it came from, and its freshness; it is stored on the task.

Rules:

1. Code validates a filled value against the capability's input contract, as for any value.
2. A value for a **consequential** field (spend, deletion, a production change, anything that policy marks, or an approval) is
   never filled silently. It becomes `CONFIRM`, with the value offered. This is the mechanism of today (`AskConfirm`).
3. A preference ranks and suggests. It never grants authority and never becomes a hard constraint by itself (PRD; book 9.5).
   Hard policy stays authoritative.
4. A stale, conflicting or cross-account record is ignored or shown as a conflict, with provenance (scenarios K and Q).
5. History helps to interpret; evidence establishes state (book 7.4.2). A filled value is never evidence that something
   happened.
6. What was filled, and from where, is part of the status the person can ask for.

## 5. Identity, authority and idempotency in the tree

- The child's Goal and delegation ids are derived from the parent task and attempt, so a retry names one child.
- The person stays the subject down the chain, and delegation (ADR-MA-009) applies at each hop. A child never has more scopes
  than its parent task. The delegated scopes stay the registered, narrow ones.
- An invoke call has a stable operation id; a lost reply is `UNKNOWN`, never a second call.
- A child reports to its parent, never to the person.

## What changes in the code

| Area | Change |
|---|---|
| `goals` / plan | Goal adopted from a valid plan with open slots; `BLOCKED` entered and left by waiting tasks; no `PLANNING` status. |
| Task state | `WAITING` with a reason and an obligation; slot values with provenance. Read from the code 2026-11-23: a plan is JSON on the run, tasks are nodes of it, their state comes from `robotelos_engine_operations`; no task table exists. First slice stores open slots and their filled values in the plan JSON and revision. |
| Waits | `robotelos_engine_waits` already has `kind` (`INPUT`, `APPROVAL`), `node_key` and `fingerprint` (approvals). Add `version` and `permitted_responders`; reuse `fingerprint` as the digest for INPUT; replace the one-open-INPUT-per-conversation index by one open INPUT obligation per task. One question shown to the person may list several obligations. New migration in `db/migrations`, with pgTAP tests and row-level security (the table already has policies). |
| Planner input | Offer the context sources of section 4 to the planner or to the fill step; add the three provenance labels. |
| Engine | Answer validation against the current obligation; resume of the waiting task instead of a new planning run; abandon rules for expiry. |
| Capability catalog | A declared mode (`invoke`/`delegate`) per capability. |
| Scenario B | The same Goal and plan before and after the answer; the answer fills a slot; one create operation; one agent. |

## First slice (small, proves the abstraction)

1. Obligations with version, kind, responders and digest, for `information` and `choice`, on the engine's wait.
2. A task `WAITING/INPUT_REQUIRED` and slot filling by answer, without re-planning, for tool capabilities.
3. One combined question over several waiting tasks.
4. Two **fake providers**: one standing in for a ReAct agent, one for a child Goal agent. Both report the same obligation
   through the same contract, and a test shows the orchestrator treats them the same. This proves the abstraction without
   building the child Goal runtime.
5. Context fill for `history` only, with `CONFIRM` for consequential fields.

Later: `approval` obligations, `preference` and `account` sources, the `delegate` mode with offer and acceptance, goal
revisions, and a UI for pending work.

## Tests, failing first

1. Unit: an answer with a stale version, an expired obligation, a wrong responder or a changed digest is refused; the first
   valid answer commits; a repeated command returns its disposition.
2. Unit: slot fill validates against the input contract; a consequential field is never filled silently; a stale preference is
   ignored.
3. Engine (PostgreSQL): two tasks need different values, one combined question, answers routed by obligation, the independent
   task runs meanwhile, the Goal is `BLOCKED` only when nothing can run.
4. Engine: a restart while waiting, and a redelivered answer, give one resume and one effect.
5. Contract: the two fake providers (ReAct stand-in, child Goal stand-in) produce the same parent-visible states.
6. Scenario B: same Goal across question and answer; the answer fills the slot; no second planning run is needed.
7. Row-level security: another account cannot answer or read an obligation.

## Not in this note

The delegate mode's offer and acceptance in full, multi-goal conflicts and prioritisation, goal revisions after activation,
and the interactive token path.

## Decisions

Approved on 2026-11-23 by the instruction "follow your recommendations", given after the note and the recommended method were
presented. If one of them is wrong, say so before the first test is written.

1. Approve the two modes (`invoke`, `delegate`) as a declared property of a capability.
2. Approve input as a versioned obligation with kind, responders and digest, replacing the plain wait.
3. Approve adopting the plan with open slots, so that no `PLANNING` status is added and answers fill slots instead of
   re-planning.
4. Approve context fill as in section 4, with the first slice limited to `history` and with consequential fields always
   confirmed.
5. Approve one orchestrator per conversation's Goals, not a global one.
