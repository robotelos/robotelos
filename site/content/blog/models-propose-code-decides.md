---
title: "Let the model propose and let code decide"
description: "Five ways a fluent plan goes wrong, what the published evidence says about them, and why checks belong outside the model."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Models and checks · part 5"
  mascot: "conductor"
  read_next:
    - { label: "Choose the smallest strategy that works", url: "blog/smallest-strategy-that-works/" }
    - { label: "Read about goals and planning", url: "docs/concepts/goals-and-planning/" }
    - { label: "Start from the first article", url: "blog/outlive-the-process/" }
---

Durable execution keeps accepted work alive. It does not make the work right. If the concierge heard "eleven" when you said "seven", every mechanism in this series will faithfully protect a table for eleven.

So the question moves up a level. Which parts of the work can a model be trusted with, and where must code take over?

## Five ways a fluent plan goes wrong

These five slips are illustrations I constructed for the evening. They are not measurements of any model, and a given model on a given day may make none of them. Their purpose is to show what kind of error a check has to catch.

**A taxi at the wrong time.** The plan reads: book Piazza Verde for 7:00, book a taxi to Piazza Verde for 7:00, message Maria once the table is confirmed. Every step names the right action. The taxi time is wrong, because a table at seven is not a departure at seven. The plan is well formed, so a check of its shape passes it. If you glance at the fare card and tap Approve, you arrive late.

**German, but not the rest.** You agree to German food. The model rebuilds the plan from the conversation and proposes a German restaurant with a 20 deposit per person, to be booked at once. Two things went wrong. Your no-deposit condition was lost, and a rule of the service was not checked: the one-table rule holds any new booking while the first request is unsettled.

**Three goals, two approvals.** The concierge holds the table, the taxi and the message to Maria, and two approvals that each cover one action on stated terms. A model working from the transcript may read "your taxi is confirmed" as the event the message was waiting for, or treat your approval of the Italian table as consent to the German one. Each slip attaches a true fact to the wrong goal.

**"I checked."** You call back and ask, "Are we all set for seven?" The honest answer is that the taxi is booked and the table is still being checked. A model writing its answer from the conversation can say, "Yes, Piazza Verde confirmed your table, and I've let Maria know," and add that it checked when no lookup ran. If the concierge then sends the message, a guess has become a fact in Maria's evening.

**Ask again, hear something else.** Your friend asks if the table is booked and hears "I'm still checking." A minute later the answer is "Yes, it's booked," with nothing changed in between. Worse, a recovery that asks the model for the plan again after a restart can get a different plan and present it as the old one.

In all five the wording is fluent. The wrong pickup time, the claimed check and the changing answer have little to do with understanding language.

## What the published evidence says

I read these studies for the book, and the caveats matter. They used benchmarks: planning domains, puzzles and simulated retail and users. None is a dinner arranged by voice. Several are preprints, some tested GPT-4 or GPT-4o or older models, and for some I read only the abstract. They suggest a pattern. They do not prove a result for your agent.

- **Plans cannot be read off the output.** PlanBench reports that plan generation falls well short, even for strong models. A position paper argues that models cannot plan or verify plans by themselves, and proposes that a model generates candidates while external verifiers check them.
- **Self-checks do not close the gap.** GPT-4 critiquing its own plans did worse than an external sound verifier, and as a verifier it called invalid plans valid many times. A survey finds that self-correction works when reliable external feedback exists.
- **Conversations lose things.** A study with simulated users found performance on average 39% lower when a request arrived over several turns than in one, and models did not recover from a wrong turn.
- **Repeatability is limited.** Five models run ten times on eight tasks at temperature zero varied in accuracy by up to 15%, and none gave repeatable output.
- **Consistency is the weak part.** In tau-bench, agents using function calling solved fewer than half the tasks, and in retail the chance of succeeding on all eight repeated trials was below 25%. The measure is strict on purpose: an agent that succeeds on a task 70% of the time, independently on each trial, passes all eight trials only about 6% of the time.
- **A valid translation is not a correct one.** For GPT-4o on the Planetarium benchmark, 96.1% of generated planning-language problems were syntactically valid and 94.4% were solvable, while only 24.8% were semantically correct. A solver finds a correct plan for the problem it receives, which may not be your evening.

What holds across several sources is a pattern: outside checks help where self-checks do not, and reliability over repeated trials and many turns is lower than a single good answer suggests. I judge that pattern stable enough to design around, even though each number will age.

## Propose, check, admit

The design that follows is simple to state.

{{< diagram name="propose-then-admit" caption="The model interprets and proposes. Code checks, decides and acts. A failed check pauses the work with a recorded reason." >}}

1. **The model proposes.** It turns what you said into a structured request: cuisine, time, party size, budget, deposit. Each value carries its source, so code can check that it came from what you actually said. The output can be limited to entries from the capability catalog, so an action that does not exist cannot even be written down.
2. **Validators check it.** Code compares the proposal with the domain's rules. A rule that compares pickup time, ride estimate and table time catches the taxi at seven.
3. **Admission decides.** Before anything is sent, a final check covers permission, the exact terms you approved, the versions the proposal was based on, and the service's rules such as the one-table rule.
4. **Failure pauses.** If the checks cannot produce an admissible plan, the work stops for a person with the reason recorded. It does not fail the goal.
5. **Recovery reads the saved proposal.** A model call whose result was never recorded had no effect and may be asked again. A recorded one is never asked again.

An approval covers one action on exact terms. If the fare rises after you approved, you get a new question, and an answer from the old screen leaves the booking on hold.

## What this does and does not buy

Checks catch lost conditions, approvals attached to the wrong goal and steps that rest on unverified outcomes. Maria's message waits for a recorded receipt, so a false spoken "confirmed" cannot release it.

They have limits. A check finds only what it encodes. A well-shaped proposal built on an old version passes a schema check and must fail admission. And nothing stops a model from *saying* the table is confirmed. The rule I recommend is to render status words from structured claims or templates bound to the saved state, and to let the model phrase only the words around them. Without that rule, a wrong success claim is something to measure, not something the design prevents.

Last, no planner protects against misunderstanding. If the model hears "eleven" for "seven", every option arranges a faithful evening for eleven. Interpretation and confirmation have to happen before the work is accepted.

## Why this matters for cost

If code takes over the steps that need no judgment, the model is left with narrower jobs: noticing that you are addressing it, filling a structured request, and phrasing the words around the status. I have a hypothesis, which I have not tested, that smaller models may be enough for those jobs. I would want to see it measured on the same work before I rely on it.

[Goals and planning](/docs/concepts/goals-and-planning/) in the docs describes how Robotelos separates the model's proposal from the plan the engine runs.

The last article asks the practical question: how much of this does your agent actually need? [Choose the smallest strategy that works](/blog/smallest-strategy-that-works/).
