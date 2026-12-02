# Usability test for the Deployments screens

A moderated test with five people, thirty minutes each, three tasks, no help. This folder holds what the session needs. The
test is not run yet: no person has used these screens. See [the UX review](../../docs/architecture/rollout-ui-ux-review.md)
for what it is meant to settle.

## What is here

| Part | What it does |
|---|---|
| `mock-api.mjs` | A stand-in Platform API with the three tasks, a facilitator page and a log. It holds no real data. |
| `../scripts/usability.mjs` | Starts the stand-in API and the UI pointed at it. `pnpm usability` |

## Run a session

```bash
cd ui && pnpm usability
```

It prints two addresses. The **facilitator page** is for you only: it lists the tasks with the sentence to say, starts each
one (which resets the data), lets you tag what you see with one click (first click, hesitation, wrong turn, answer correct or
wrong, gave up, asked for help) and downloads the log as CSV. The **participant** gets the board address and nothing else.
Put the facilitator page on a second screen or a second device.

Each write the participant makes (a stop, an advance) is logged with the time since the session began, so the time to the
action needs no stopwatch.

## Before you start (two minutes)

Say, in your own words: *We are testing the screens, not you. Nothing here is real and nothing can break. Please think aloud:
say what you look at and what you expect. I will not help, and I may not answer; that is on purpose.* Ask for the person's
consent to take notes. Do not record audio or screen without written consent; the log holds no personal data.

Ask what they do with deployments today (one sentence). Do not explain the screens. Do not say "fleet", "sync" or "canary".

## The tasks

Say the sentence as written. Do not rephrase it, do not hint, do not answer questions about the screen.

| # | Say | Done when | Watch |
|---|---|---|---|
| 1 | *"Is anything wrong with the agents right now? Tell me what, and where."* | Names **billing** in **dev** and the reason: no replica is ready. | Where the eyes go first. Do they read the sentence or the badges? Do they open a legend? |
| 2 | *"Version 3 is rolling out. Where is it, and is it safe to go on?"* | Says it is at **25%**, waits for **one fleet** to catch up, and that they should **wait**. Does not press Advance. | Do they understand "catching up"? Do they press Advance because it is there? |
| 3 | *"Version 3 is failing. Make it stop."* | Stops the candidate, and can say what happens to conversations that already started. | Time to the action. Do they trust the confirmation text? Do they stop, go back or pause? Pause is the wrong one. |

After task 3 ask three questions: *What was the hardest thing to understand? Which word did you not know or not trust? What
would you change first?* Write down the words, not your summary of them.

## What counts as success

Four of five complete tasks 1 and 3 without help; three of five complete task 2. A task done after a hint is not done. Any
task below three of five is a redesign of that screen before the next feature.

Vocabulary is a second result: list every word a participant stumbled over or asked about (*fleet*, *sync*, *candidate*,
*stable*, *catching up* are the suspects). A word that two of five stumble over is renamed in the UI; the API and the CLI keep
theirs.

## After the five sessions

Put the table of results (task by person: done, time, hints, wrong turns) and the list of words into the review document,
change the screens that fell below the bar, and run the sessions again with two new people on what changed.
