---
title: "Create your first agent"
description: "Create an agent in the web console, with the robotelos command line, or by asking Claude in plain language through the Robotelos MCP server."
weight: 3
aliases:
  - /docs/build/
  - /docs/build/write-an-agent/
  - /docs/build/go-client/
  - /docs/build/examples/
  - /docs/build/examples/client-sdk/
  - /docs/build/examples/server-sdk/
  - /docs/examples/
  - /docs/examples/client-sdk/
  - /docs/examples/server-sdk/
  - /docs/guides/write-an-agent/
  - /docs/guides/go-client/
  - /docs/reference/agent-api/
---

An agent in Robotelos is a named thing with one editable **draft**: which model it uses, which prompt, which tools and skills, and how many steps it may take. You do not write a program to create one. You describe it, and the platform keeps the description, freezes it into a numbered **version** when you publish, and runs that version in an **environment** such as `dev` or `prod`.

You can do this in three ways. All three change the same thing, so you can start in one and continue in another.

| Way | Best when | Needs |
|---|---|---|
| The web console | You want to click through and see what exists | A running console and an account to sign in with |
| The command line, with `robotelos apply -f` | You want agents in Git and in CI | The `robotelos` command and a signed-in context |
| Claude through the MCP server | You want to say what you need in plain language | An MCP client such as Claude Code, and the Robotelos MCP server |

{{% alert title="Prefer to look first?" color="info" %}}
Take the [console tour](/tour/#tour-console): a click-through from the project to a healthy rollout, with nothing to install.
{{% /alert %}}

## What you need first

An agent points at a **model** and a **prompt**. If your account has none yet, create them first. They are shared, so one prompt can serve many agents.

- **Model:** which AI model to call, and the credential to use. The credential is never part of a file. You set it separately so that it does not end up in Git.
- **Prompt:** the instructions the agent starts from.

Tools (MCP servers) and skills are optional. Add them when the agent needs to act on something.

{{% alert title="Everything is a file" color="info" %}}
Everything is a file you apply with `robotelos apply -f`, so you can review it, keep it in Git and repeat it: agents, versions, rollouts, evaluations, environments, models, prompts, skills and MCP servers. The separate create and update commands for these were removed, with no aliases (`mcp-server update` and `mcp-server binding …` stay). A file names things by name: an agent file names its model, prompt, personality, skills and sub-agents, and `apply` resolves each name to its current version and prints it. Delete a prompt, model, skill, MCP server or agent with `robotelos delete KIND NAME`.
{{% /alert %}}

## Way 1: the web console

The console walks you through everything with forms. Click through the short tour first, then follow the steps. The screenshots come from a local installation.

{{< ui-tour >}}

1. **Sign in.** Open the console and continue with your identity provider. Your first sign-in creates a personal account. Teams use shared accounts, called projects, which you create or join by invitation.

   ![The sign-in page of the console, with one button to continue with your identity provider.](/images/create-agent/1-sign-in.png)

2. **Create or pick a project.** The project selector at the top has *New Project*. Everything you create below belongs to the project that is selected.

   ![The dialog to set up a project, with a project name field.](/images/create-agent/2-new-project.png)

3. **Add a model and a prompt** under *Resources*. For a model you choose the provider, the model id and, if the provider needs one, a credential. For a prompt you give it a name and write its content. The prompt is the instructions the agent starts from.

   ![The AI Models list with one model, its provider, model id and status.](/images/create-agent/3a-models.png)

   ![The Prompts list with the support prompt, its scope and its version.](/images/create-agent/3-prompt.png)

4. **Create the agent.** Under *Agents*, choose *Create agent*. A five-step wizard asks for the identity (a name in lowercase letters, digits and hyphens that does not look like an id such as `3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b`, a description, a scope and a category), the model, the prompt, optional skills, and then shows a review.

   ![The first step of the agent wizard, with name, description, scope and category.](/images/create-agent/4-agent-identity.png)

   ![The review step before the agent is saved.](/images/create-agent/5-agent-review.png)

5. **Look at what you made.** After saving, the agent opens on its *Instructions* page, where you can read and change the prompt, and add skills and tools in the pages next to it. The console creates the agent together with its first release, v1.

   ![The agent page after creation, showing the prompt and the release v1.](/images/create-agent/6-agent-created.png)

   Under *Releases* you see each release with its status and digest, next to the working draft.

   ![The releases of the agent, with v1 marked as current.](/images/create-agent/7-releases.png)

6. **Deploy it.** *Distribution* then *Deployments* shows where each agent runs. For a new agent it says nothing is deployed to `dev` yet, and it shows the command that does it. Deploying is a file you apply, the same as on the command line, so the console and the command line stay consistent. See [Ship an agent](/docs/operate/ship-an-agent/) for the rollout file.

   ![The deployment page for the dev environment, saying nothing is deployed and showing the command to apply a rollout file.](/images/create-agent/8-deploy-dev.png)

   After you apply the rollout file, the same page shows the release as synced and healthy on its fleet.

   ![The deployments board after the rollout, with release v1 synced and healthy in dev and production not deployed.](/images/create-agent/9-deployed-dev.png)

7. **Talk to it.** *Agent Playground* is a chat window for deployed agents. In the current development installation the agents it offers come from a setting of the console (`NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS`), not from your rollouts, so a new agent does not appear there by itself. To chat with yours today, use `robotelos-chat` as in the [Quickstart](/docs/getting-started/quickstart/).

The console needs a control plane, an identity provider and a database. `robotelos dev up` starts these on your machine (see the [Quickstart](/docs/getting-started/quickstart/)), but not the console itself. How to run the console from the repository is described in the README of the `ui/` folder. It is not yet one command.

## Way 2: the command line

The command line works on files. You describe a resource, apply it, and read it back:

```bash
robotelos apply -f FILE     # create or update what the file describes
robotelos get KIND [NAME]   # read it back, with its status
```

Applying the same file twice changes nothing, so you can run it from CI.

1. **Connect.** For a local instance, `robotelos dev up` saves a connection called `dev` and selects it. For another instance, run `robotelos context set NAME --api ADDR --issuer URL --login --use`, then `robotelos login` and `robotelos whoami`.
2. **Choose the account:** `robotelos account use ID`, or add `--account ID` to a command.
3. **Make sure a model and a prompt exist.** Both are files. For the model, write `model.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Model
   metadata:
     name: main
   spec:
     type: chat
     provider: openai
     providerModelId: gpt-4o
     authStrategy: api_key
   ```

   `type` is required. The file is the whole state, so an optional field you leave out is cleared. It has no key for a credential, and you should keep secrets out of `authConfig` too. Run `robotelos apply -f model.yaml`. It prints `model/main created version 1`, and `model/main unchanged version 1` when you run it again. Then set the credential with `robotelos model set-credential` (the model id is in `robotelos model list`), from an environment variable or a file, never from an argument. A `contextWindow` or `maxOutputTokens` must be 1 or more; leave the key out to clear it. Apply never touches the credential, so it stays after later applies. Now the prompt. Write `prompt.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Prompt
   metadata:
     name: support-prompt
   spec:
     type: chat
     content: You answer questions about our product, briefly and politely.
   ```

   Then run `robotelos apply -f prompt.yaml`. It prints `prompt/support-prompt created version 1`. Run it again and it prints `prompt/support-prompt unchanged version 1`. If you edit the file, the file wins: the stored prompt becomes what the file says, and the line reads `prompt/support-prompt changed: was version 1 (updated_at ...), now version 2`. Add `scope: personal` under `metadata` for a prompt only you can see; without it a new prompt is shared with the team.
   A skill is a file too, if the agent needs one. Write `skill.yaml` with `apiVersion: robotelos.io/v1`, `kind: Skill`, `metadata.name`, and under `spec` a `description`, the `instructions` text, and optionally `tools: [{server: NAME, tool: NAME}]`. Tools are named by MCP server and tool name, not by id, and must already be synced (`robotelos mcp-server sync-tools`); a tool that was never synced is refused with that hint. The file is the whole state, so the `tools` and `examples` lists and the `features` object you leave out are cleared. `robotelos apply -f skill.yaml` prints `skill/NAME created version 1`, or `unchanged version 1` when nothing changed. Apply never renames a skill and never moves it between team and personal.

4. **Describe the agent** in a file such as `support.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Agent
   metadata:
     name: support
   spec:
     model: main
     prompt: support-prompt
     maxSteps: 20
   ```

   Read it line by line. `apiVersion` and `kind` say what sort of resource this is. `metadata.name` is the agent's name. Under `spec`, `model` and `prompt` are names; `apply` resolves each to the id of the current version and stores that id, so the agent never changes under you. A version id works too, to pin an exact version. `maxSteps` caps how many steps one turn may take. Unknown keys are refused, so a typo is an error and not a silent no-op.
5. **Apply it:** `robotelos apply -f support.yaml`. Then `robotelos get agents` and `robotelos get draft support` show what was stored.
6. **Publish, roll out and try.** Publishing is another file, of kind `AgentRelease`. Rolling it out to `dev` is a file of kind `AgentRollout`. Both are in [Ship an agent](/docs/operate/ship-an-agent/). To talk to the result, use `robotelos-chat` as in the [Quickstart](/docs/getting-started/quickstart/).

## Way 3: ask Claude

The Robotelos MCP server lets an MCP client such as Claude manage your agents in plain language. It acts as you: whatever you may do in the console, it may do, and nothing more.

**Connect Claude Code** (the server listens on `127.0.0.1:8791` by default):

```bash
claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
```

Then run `/mcp` in Claude Code and sign in. Sign-in uses your identity provider, so there is no token to paste. A client reads by default. It can write only after an administrator has allowed it to.

**Then say what you need**, for example:

> Create a support agent called `support-triage` for our team, using our default model and the prompt called `support`. Limit it to 20 steps.

Behind the scenes Claude looks up your account, models and prompts, then creates the agent. You can go on in the same conversation:

> Add the ticket MCP server, but only its search tool.
>
> Show me what changed in the draft.
>
> Make a test version I can try in dev.
>
> Now publish it as a version.

The MCP server can create and edit agents, prompts, skills, models, MCP servers and test personas, and it can publish versions and make preview versions for dev. It cannot yet roll a version out to an environment or promote it to production. Use the console or `robotelos apply -f` for that step. The path through Claude and Codex has not yet been tested end to end against every client, so expect rough edges.

## Next steps

- **See it first:** [Click through the console tour](/tour/#tour-console), no setup needed.
- **Roll it out and promote it:** [Ship an agent from draft to production](/docs/operate/ship-an-agent/).
- **Explain your own words to it:** [Teach an agent the words of your company](/docs/operate/teach-your-words/).
- **Understand the words:** [Agents, versions and environments](/docs/concepts/agents-and-environments/).
- **Test it with simulated people:** [Your first scenario](/docs/test/first-scenario/).
- **Look up a command:** [Command-line tools](/docs/reference/cli/).
