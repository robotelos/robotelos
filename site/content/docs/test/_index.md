---
title: "Test and evaluate agents"
description: "Run scenario specs against a Robotelos instance with robotelos test, read the verdicts and exit codes, and measure the classification parts with robotelos-eval."
weight: 11
---

The EvalKit is the set of tools that check an agent from the outside. You write a scenario as a JSON file, a simulated user plays it against a running instance, and the runner judges what the agent said and what the system did. The result is a verdict per run and an exit code a script or an agent can act on.

## Two meanings of "eval"

Two tools carry the word, and they answer different questions.

- **`robotelos test ...`** is the scenario runner. It plays whole conversations against an instance and judges them. Its code is in `runtime/internal/evalkit/e2e`, `runtime/internal/evalkit/evals` and `runtime/internal/evalkit/e2ecli`. This guide is about this tool.
- **`robotelos-eval`** is the classification kit. It measures one part of the conversation path (`interpreter`, `narrator`, `planner` or `chooser`) against labelled cases on a live model, and compares the result with a baseline. Its code is in `runtime/internal/evalkit`, and its usage is in the header of `runtime/cmd/robotelos-eval/main.go`. It is a tool for tuning a prompt or choosing a model, and this guide does not cover it further.

The `Evaluation` resource of the Control API is a third thing and unrelated to both: it is the evidence that lets a version be promoted. See [Ship an agent](/docs/operate/ship-an-agent/).

## Words used in this section

| Word | Meaning |
|---|---|
| Spec | One scenario as a JSON file: who the user is, what they say, and what counts as success. |
| Criterion | One check in a spec's `success_criteria`, for example "the agent said this" or "the system counted one booking". |
| Persona | Who the simulated user is. A spec carries one, and a persona file can replace it. |
| Profile | `scripted` (a scripted model, exact words expected) or `live` (a real model, only what does not depend on its words). A criterion can name one. |
| Run | One execution of a spec against a target. `--k` sets how many runs each spec gets. |
| Job | A directory made with `--job-dir` that keeps every trial, so that an interrupted job can continue. |
| Trial | One spec and one repeat inside a job. |
| Verdict | The judgement on one run: `PASS`, `FAIL`, `INCOMPLETE`, `UNRUNNABLE`, `TECHNICAL_ERROR` or `UNKNOWN`. Only `PASS` is a pass. |
| Evidence level | `L0` to `L4`: how strong the proof is, by what the run went through. A live-profile run is `L3`, a scripted one `L2`. |

## Which path for which goal

| You want to | Start here |
|---|---|
| See a scenario pass on your machine | [Run your first scenario](/docs/test/first-scenario/) |
| Write your own scenario and check it for weak assertions | [Write a scenario](/docs/test/write-a-scenario/) |
| Test the goal agent with a real model | [Run against a real agent](/docs/test/real-agent/) |
| Play the user with different personalities | [Personas](/docs/test/personas/) |
| Repeat a run, continue an interrupted job or compare two jobs | [Repeat, resume and compare](/docs/test/repeat-resume-compare/) |
| Look up flags, exit codes and report fields | [Reference](/docs/test/reference/) |
| Drive the tools from an agent or a script | [For agents](/docs/test/for-agents/) |

## The pages, in order

1. [Run your first scenario](/docs/test/first-scenario/): start the local stack and run one spec.
2. [Write a scenario](/docs/test/write-a-scenario/): the spec fields, the criteria, and `robotelos test lint`.
3. [Run against a real agent](/docs/test/real-agent/): the goal agent, a live model and a model-played user.
4. [Personas](/docs/test/personas/): who the simulated user is.
5. [Repeat, resume and compare](/docs/test/repeat-resume-compare/): repeats, jobs, baselines and diffs.
6. [Reference](/docs/test/reference/): flags, exit codes and reports.
7. [For agents](/docs/test/for-agents/): a path through the tools for an agent that follows it line by line.
