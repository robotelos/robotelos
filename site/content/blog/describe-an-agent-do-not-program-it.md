---
title: "Describe your agent in a file, a console or a sentence"
description: "Creating an agent usually means writing a program around a framework. Robotelos treats an agent as a description that you can write in a file, click together in a console or ask Claude for, and that the platform runs."
date: 2026-12-04
author: "Robert Winkler"
params:
  kicker: "Creating agents"
  mascot: "guide"
  read_next:
    - { label: "Create your first agent, step by step", url: "docs/getting-started/create-your-first-agent/" }
    - { label: "Ship an agent from draft to production", url: "docs/operate/ship-an-agent/" }
    - { label: "Start from the overview", url: "blog/outlive-the-process/" }
---

A colleague asks you for a support agent by Friday. The usual road is to pick a framework, write the loop that calls the model, wire in tools, add retries, add an approval step, deploy it somewhere and hope that the next change does not break the version that people already use. By the time the first customer talks to it, you maintain a small program in addition to the agent.

This article describes the other road that Robotelos takes: an agent is a *description*, not a program. You can write the description as a file, fill it in through a web console, or ask Claude for it in plain language, and the platform runs it with the safeguards described in the other articles of this series. It is written for people who build or run agents for a team. You need no knowledge of Robotelos.

## What an agent is made of

In Robotelos an agent is a named thing with one editable *draft*. The draft says which model to call, which prompt to start from, how many steps one turn may take, and which tools and skills it may use. Nothing runs from the draft. When you are happy, you *publish* it, and the platform freezes a copy as a numbered *version*. Then you *roll out* a version to an *environment* such as `dev` or `prod`, and that is what runs.

Three consequences matter more than the vocabulary:

- **An agent always points at exact parts.** The model and the prompt are referred to by a specific version, so editing a prompt does not silently change an agent that is already live.
- **Publishing and running are separate acts.** You can try a version in `dev` and ask for production separately, and production can wait for a person's approval.
- **The description is data.** A person can review it, a repository can store it, and a pipeline can apply it.

## One description, three ways to write it

All three ways change the same thing, so you can start in one and continue in another.

### In a file

On the command line you write the description and apply it:

```yaml
apiVersion: robotelos.io/v1
kind: Agent
metadata:
  name: support
spec:
  model: <model id>
  prompt: <prompt version id>
  maxSteps: 20
```

Read it line by line. The first two lines say what kind of resource this is. The name identifies the agent. Under `spec`, the model and the prompt point at exact versions, and `maxSteps` limits one turn. Unknown keys are refused, so a typo is an error and not a silent mistake. Then:

```bash
robotelos apply -f support.yaml
robotelos get draft support
```

Applying the same file twice changes nothing, so the file can live in Git and be applied from CI. Publishing is another file of the same shape, and so is the rollout to an environment. The whole road to production is files and one command.

### In the console

The web console walks the same road with forms. You sign in, pick or create a project, add a model and a prompt, and open *Create agent*. A five-step wizard asks for the name, the model, the prompt and any skills, and ends with a review.

![The review step of the agent wizard in the console.](/images/create-agent/5-agent-review.png)

When you save, the console creates the agent together with its first release, so there is something frozen to point at.

![The new agent in the console, with its prompt and release v1.](/images/create-agent/6-agent-created.png)

The console shows you what exists and what runs where. It does not deploy. For a new agent, the deployment page says that nothing is deployed to `dev` yet, and it shows the command that does it, because a rollout is a file you apply, in the console's world as everywhere else.

![The deployment page for dev, saying nothing is deployed and showing the apply command for a rollout file.](/images/create-agent/8-deploy-dev.png)

This is the quickest way to see what exists, and it is the way people who do not work in a terminal prefer.

### In a sentence

If you use an MCP client such as Claude Code, you can connect it to the Robotelos MCP server and describe what you want:

```bash
claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
```

Sign-in uses your identity provider, so there is no token to paste, and the server acts as you: it can do what you can do and nothing more. Then you talk:

> Create a support agent called support-triage for our team, using our default model and the prompt called support. Limit it to 20 steps.
>
> Add the ticket server, but only its search tool.
>
> Show me what changed in the draft. Then make a test version I can try in dev.

Behind each sentence, Claude looks up your account, models and prompts, creates the agent, edits the draft, and makes a preview version. You see the result in the console, and `robotelos get draft support` shows the same thing. Today this path stops before the rollout: rolling out and promoting to production are done in the console or with a file.

## Why a description beats a program

**It can be reviewed.** A change to an agent is a change to a file or a recorded edit of the draft, with an author and a time. Nobody has to read a loop to learn that the step limit went from 20 to 200.

**It can be repeated.** The same description gives the same agent in `dev`, `stg` and `prod`, and a new colleague can recreate yours from the repository.

**The hard parts are the platform's job.** Because you do not write the loop, you also do not write the recovery. A lost reply, a stalled worker and a late approval are handled by the engine described in [the overview](/blog/outlive-the-process/), for every agent alike.

**Surfaces stay in step.** The console, the command line and Claude all work on the same stored description. A change made in one shows up in the others, and what the platform treats as the truth is what is stored, not what any one tool displayed.

## Where this is going, and where it is not yet

The vision is that *everything* is a description that you apply: not only agents, versions and rollouts, but also models, prompts, skills and tool servers, with one command and the same files in every environment. Names would replace ids in references, a preview of a change would show what apply is about to do, and the separate create and update commands would go away.

Today the road is shorter. Applying a file covers agents, versions, rollouts, evaluations and environments. Models, prompts, skills and tool servers are still created in the console, through Claude, or with their own commands, and a model's credential is always set separately so that it never lands in a file. The console does not roll out either: it points you at the file. The MCP route cannot roll out yet, and the path through third-party MCP clients has not been tested end to end against every client. [What you can use today](/platform/#maturity) tracks this.

## Takeaways

- Treat an agent as a reviewable description that points at exact versions, not as a program you maintain.
- Keep publishing and running separate, so a change can be tried before it reaches people.
- Let the people on your team use the surface they prefer, as long as all of them change the same stored description.
- Start with [Create your first agent](/docs/getting-started/create-your-first-agent/), and read [Ship an agent from draft to production](/docs/operate/ship-an-agent/) when you are ready for production.
