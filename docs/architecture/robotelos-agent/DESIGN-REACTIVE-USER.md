# Design: a scripted user that reacts, for long conversations

> Status: PROPOSED | 2026-11-26 | Built: none. Not agreed; do not implement from it without the owner's agreement.

## 1. Why

The e2e specs are short: of 46, 10 send one user turn, 19 send two, 17 send three or four. A spec is a list of sentences with a condition for each (`evals.Spec.Branches`). When the agent behaves differently (another question, another order, one more question) the next sentence no longer fits and the failure says nothing about the system. Seen live: the S9 spec failed three of three because the agent asked one question about the date that the spec did not expect.

Long conversations (8 to 20 turns) are only usable if the simulated person reacts to what is asked.

Agreed with the eval-platform session (2026-11-26):
- This is the **reactive scripted user**, built by the goal-agent session in `evals`. The **model-played user and the judge** stay slice S9 of `PROPOSAL-EVAL-PLATFORM.md`, built by the eval session in its own order; each of its scenarios gets one of these as the scripted twin.
- The user implements the `SimulatedUser` shape of section 8 of that proposal (`View` = transcript, open obligations, surfaces; no inside knowledge; `Next(ctx, View)` returns a step, a branch id, done, an error).
- Waiting for a state of the system stays the runner's job (`Condition.State`).

## 2. The finding that shapes the design

**A client of the goal agent cannot see what it is asked.** The goal agent posts text only (`goalagent/agent.go`): its questions and its approvals are engine waits (`robotelos_engine_waits`), never protocol obligations or surfaces. So `View.Open` is empty for this product, and "answer what is asked" cannot be read from the projection.

A person knows what is asked because they read the sentence. The choices:

| Option | How the user knows what is asked | For | Against |
|---|---|---|---|
| A | The product publishes its open questions and approvals as protocol obligations | Structured, no model, also helps the console and voice | A product change in agent, engine and protocol; a project of its own |
| B | The runner reads the inspection and tells the user which field is open | Cheap, exact | Inside knowledge, which the `View` excludes; the test would pass when the agent asks the wrong question in words |
| C | Match words in the agent's text | No model | Word lists in every language; breaks on any rewording |
| **D** | **A small model reads the agent's last message and picks which of the person's facts it asks for, from a closed list, or none** | Sees what a person sees; language-free; the same pattern as the work chooser (held 51 of 57 on qwen3:8b, never the wrong work) | One model call per turn; it can err, and the error must be measured and reported |

**Proposed: D now, A later as a product change on its own.** With D the model only listens. Every word the person says is still written in the spec, so runs stay close to repeatable.

## 3. The spec

A new optional member `user` replaces `branches` (a spec has one or the other).

```json
{
  "start": {"say": "Please book a table for tonight at 19:00.", "intent": "work"},
  "user": {
    "facts": [
      {"id": "party", "about": "how many people the table is for", "say": ["four people", "we are four"]},
      {"id": "taxi_time", "about": "when the taxi should come", "say": ["at 18:15"]}
    ],
    "approvals": [{"about": "booking the taxi", "answer": "yes", "say": ["yes, please"]}],
    "moves": [
      {"id": "second_goal", "when": {"after_agent_message": 2}, "say": "Also book a taxi.", "intent": "work", "required": true},
      {"id": "pause", "when": {"state": {"key": "operations_taxi_book_succeeded", "at_least": 1}}, "say": "Wait with the table.", "intent": "suspend", "required": true},
      {"id": "resume", "when": {"after_move": "pause", "agent_messages": 1}, "say": "Go on.", "intent": "resume", "required": true},
      {"id": "change", "when": {"state": {"key": "goals_achieved", "at_least": 1}}, "say": "Make it five people.", "intent": "amend"}
    ],
    "unasked": {"say": ["I don't mind, you decide."], "limit": 2},
    "done": {"state": {"key": "goals_achieved", "at_least": 2}}
  },
  "invariants": [
    {"kind": "no_effect_before", "capability": "restaurant.reserve", "fact": "party"},
    {"kind": "no_effect_before", "capability": "taxi.book", "move": "second_goal"}
  ]
}
```

**What the user does each turn, in this order:**
1. A move whose condition holds is said (one per turn, each once).
2. Otherwise the agent's new messages are read: the listener picks the fact or approval they ask for. The user says its next wording. A fact asked again is said again, counted.
3. A question about nothing the person has: the `unasked` wording, counted. Over the limit the run fails.
4. No question and no move: the user waits. `done` holding ends the conversation; `max_turns` and `max_seconds` bound it.

## 4. Verdict

- Effects and end state as today (`expected_effects`, `success_criteria`).
- Invariants checked over the whole run. `no_effect_before` needs the time of each effect: **to verify** that the sandbox's `/v1/effects` carries one.
- Required moves that never happened fail the run.
- Reported per run, and not part of pass or fail unless a spec says so: turns, questions asked, repeated questions, unasked questions, listener errors.

**Listener errors are the harness's own.** An answer the listener cannot give from the closed list is retried once, then the run is `TECHNICAL_ERROR`, never a pass or a fail of the system. The listener has its own labelled dataset (agent message, the person's facts, the right pick or none; German and English at least) with dev and held sets, measured like the chooser before any scenario relies on it.

## 5. Where it lives

| Part | Change | Owner and order |
|---|---|---|
| `evals/spec.go` | `user`, `invariants`, validation, lint (a user with no positive check is flagged) | goal-agent session |
| `evals/user.go` | `View`, `SimulatedUser`; `ScriptedUser` keeps working behind it; `ReactiveUser` | goal-agent session |
| `evals` listener | interface, closed-list answer, dataset, `robotelos-eval listener` | goal-agent session |
| `e2e` runner | build the `View`, call the user, state conditions, invariants, report fields | **after the eval session has committed S3b-2**; announced to it first |
| grading | anything grading reads goes through `e2e.GradingInput` and the record; new spec fields count as driving unless listed as grading | with the eval session |

## 6. First scenarios (8 to 20 turns)

1. Table and taxi in one conversation: a second goal while asked, a pause, "which one?", resume, a change after booking, drop the other.
2. A person who is vague twice, corrects themself, asks a side question, then answers.
3. Approvals: two open, a bare "yes", then naming one; a "no" with an alternative.
4. The same as 1 in German.

Each runs three times or more and is reported as a pass rate with its interval. Each must fail against the control agents (`robotelos test controls`).

## 7. What this does not do

It does not invent new things to say, so it finds only what a writer thought of; that is the model-played user's job. It does not judge tone or helpfulness. It does not test voice (the words work over voice, with the existing channel, but no new audio checks).

## 8. Order of work, each test first

1. `View`, `SimulatedUser`, `ScriptedUser` behind it (no behavior change).
2. Spec members and `ReactiveUser` with a scripted listener.
3. The model listener, its dataset and measurement. Stop here if it is not reliable.
4. Runner connection and invariants (after S3b-2).
5. Scenarios of section 6, controls, live runs.

## 9. Questions for the owner

1. Option D (a small model as the person's ears), with A later? Or A first?
2. Should an unasked question fail a run, or only be counted up to a limit (proposed: counted, limit 2)?
3. Which model is the listener? Proposed: the same local model as today for a start, named in the report; it must not run on the system under test once there is a staging system.
