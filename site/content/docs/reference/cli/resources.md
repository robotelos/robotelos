---
title: "Resources: apply, get, delete and decisions"
linkTitle: "Resources"
description: "The robotelos commands for desired state: apply, get, delete, approve, reject, cancel, advance, revoke and can-i, with every kind apply accepts and every name get reads."
weight: 2
---

## Resources: `apply`, `get`, and promotion decisions

Desired state has one way in (`apply`) and one way out (`get`). All commands accept `--account ID` (default: your active account) and `-o text|json`.

| Command | What it does |
|---|---|
| `robotelos apply -f FILE` | Creates or updates every resource in the file (several may be separated by `---`). Applying the same file twice changes nothing. |
| `robotelos get KIND [NAME]` | Reads one resource or a list. For agents, prompts, models, skills and MCP servers, `-o yaml` writes a file that `apply -f` reads back unchanged, and `-o name` prints one `kind/name` per line. |
| `robotelos delete KIND NAME [--yes] [--ignore-not-found] [--scope S]` | Deletes a prompt, model, skill, MCP server or agent by its exact name. See [Deleting a resource](#deleting-a-resource). |
| `robotelos approve promotion ID [--comment T]`, `reject promotion ID [--comment T]` | Records a decision on a promotion. |
| `robotelos cancel promotion ID` | Withdraws a promotion. |
| `robotelos advance rollout AGENT/ENV [--generation N]` | Takes a canary's next step now, whether or not its pause has run, or makes the candidate the stable version when it is on its last step. See [Release a version gradually](/docs/operate/release-gradually/). |
| `robotelos revoke rollout AGENT/ENV [--generation N]` | Stops an environment serving the agent: sets `revoked: true` on the rollout, which keeps its version. Serving again is an apply with a version and `revoked: false`. Nothing else is cancelled; a pending promotion stays. |
| `robotelos can-i [PERMISSION]` | Says yes, or fails with no, whether your role may do something; without a name it lists what your role may do. See [Permissions](/docs/reference/permissions/). |

Kinds `apply` accepts. Every document must say `apiVersion: robotelos.io/v1`; a file with another or no `apiVersion` in any document is refused before anything is applied.

| Kind | Fields | Effect |
|---|---|---|
| `Agent` | `metadata.name`, optional `metadata.scope` (`team`, the default, or `personal`), `spec.model`, `prompt`, optional `spec.strategy` (`goal_task` or `react`), … | Creates the agent or updates its draft. Never publishes. Without `spec.strategy`, a new agent is `goal_task` and an existing one keeps its strategy. The scope is set when the agent is created; a file that states another one is refused and nothing is written. |
| `AgentRelease` | `metadata.agent`, optional `spec.preview: true` | Freezes the draft as the next release (the same one again if nothing changed). With `preview`, builds a test release that runs in dev only and is never promoted. |
| `AgentRollout` | `metadata.agent`, `metadata.environment`, optional `metadata.generation`, `spec.version` (required), optional `spec.strategy`, `spec.paused` and `spec.revoked` | Makes the version the desired state of `dev` or `stg`. With a `strategy` (`canary` with `steps`, or `blueGreen` with a `match`) the version is served next to the stable one; see [Release a version gradually](/docs/operate/release-gradually/). For a gated environment such as `prod`, it records a promotion that waits for approval and changes nothing yet. `revoked: true` stops serving (maintainer): state `REVOKED`, the version stays in the spec, no strategy or steps allowed, and it is never a promotion. A missing `spec.version` is an error. `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]` sets the same field. |
| `Evaluation` | `spec.agent`, `version`, `environment`, `name`, `passed` | Records evidence a promotion can require. |
| `Environment` | `metadata.name`, `spec.enabled` and/or `spec.promotion` | Turns the optional `stg` on or off; sets who must approve promotions into the environment (see [Permissions](/docs/reference/permissions/)). |
| `Prompt` | `metadata.name`, optional `metadata.scope` (`team` or `personal`) and `metadata.generation`, `spec.content`, … | Creates the prompt, or updates it when the name exists. The prompt is found by its exact name; a name is unique in the account, team and personal alike. A file that changes nothing creates no new version. |
| `Model` | `metadata.name`, `spec.type`, `provider`, `providerModelId`, `authStrategy`, … | Creates or updates the model. A credential never goes into a file: set it with `robotelos model set-credential`. |
| `Skill` | `metadata.name`, optional `metadata.scope` and `metadata.generation`, `spec.instructions`, … | Creates or updates the skill, found by its exact name, like a prompt. |
| `McpServer` | `metadata.name`, `spec.bindings` (each `{environment, url}`), optional `title` and `description` | Creates the server with its bindings, or updates its title and description. It never changes how an existing connection is reached: a changed URL, transport or credential setting is refused and points to `robotelos mcp-server update` or `mcp-server binding update`. |
| `Persona` | `metadata.name`, optional `metadata.scope` (`team`, the default, or `personal`), `spec.description`, `language`, `tone`, `knowledgeLevel`, `emotionalState`, `traits`, `behaviorModifiers`, `ttsVoice`, `spokenLanguage`, `speech` (`style`, `fillers`, `selfCorrections`, `pauseMs`, `rate`) | Creates the persona, or replaces it when the name exists; the output names the id the name resolved to and the version. The persona is found by its exact name; a name is unique in the account, team and personal alike. A file that changes nothing creates no new version. The scope is set when the persona is created; a file that states another one is refused and nothing is written. To move a persona, delete it and apply the file again (it gets a new id). A name shaped like an id, an unknown key or a value outside the limits is refused before anything is sent. |

An `Agent` file names its model, prompt, personality, skills and sub-agents by name, so a file does not carry ids. `get agent NAME -o yaml` writes such a file, with the stored versions as ids and a `status` block that `apply` ignores; guardrails stored on an agent are not written, and no secret is printed.

`spec.strategy` means two different things: on an `Agent` it is a single word, the execution strategy; on an `AgentRollout` it is an object, how a new version is rolled out.

A Persona file, the simulated caller of test runs:

```yaml
apiVersion: robotelos.io/v1
kind: Persona
metadata:
  name: hesitant-caller
  scope: team
spec:
  description: Unsure of the words, starts again and corrects herself.
  language: English
  tone: Polite
  knowledgeLevel: Beginner
  emotionalState: Confused
  traits: [hesitant, apologetic]
  behaviorModifiers: [repeats the question]
  spokenLanguage: en
  speech:
    fillers: ["um,", "uh,", "you know,"]
    selfCorrections: ["no, sorry,", "I mean,"]
    pauseMs: 250
    rate: 0.5
```

This is not the persona JSON of `persona_ref` and `--persona FILE` in a test run, which stays a bare persona object; `apply -f` refuses that JSON, because it has no `apiVersion` and `kind`.

Names `get` accepts:

| Command | Reads |
|---|---|
| `get agents`, `get agent NAME` | Agents |
| `get prompts`, `get prompt NAME` | Prompts |
| `get models`, `get model NAME` | Models |
| `get skills`, `get skill NAME` | Skills |
| `get mcp-servers`, `get mcp-server NAME` | MCP servers |
| `get personas`, `get persona NAME` | Personas. `get personas` takes `--query`, `--tone`, `--knowledge-level`, `--emotional-state`, `--behavior-modifier` and `--scope`, shows 50 by default, and pages with `--page-size N` (100 at most), `--page-token T` and `--all`; a footer names the token of the next page. |
| `get draft NAME` | The agent's editable draft |
| `get releases NAME` | The agent's releases: number, status, digest |
| `get release NAME/N` | One release: its status and digest, and the compiled artifact (the exact content that runs) |
| `get environments` | Environments |
| `get rollout AGENT/ENV`, `get rollouts AGENT` | The desired state and status in one environment, or in all of them |
| `get revisions AGENT/ENV` | Every generation of a rollout, newest first |
| `get promotion ID`, `get promotions AGENT` | Promotions |
| `get audit [AGENT]` | The audit trail of the account, or of one agent (needs `audit.read`): who decided what, kept long. Shows 50 entries; `--page-size N` (200 at most), `--page-token T` and `--all` reach the rest, and a footer names the token of the next page. |
| `get fleets` | The fleets granted to your account: whether each is connected (heard from in the last 30 seconds), when it was last seen, its agent version, your releases by phase and its ready pools (needs `deployments.read`). |
| `get fleet-events [AGENT]` | What the fleets reported about your releases, newest first: applied, ready, degraded, the split applied (needs `deployments.read`). Made by machines and kept for 90 days; it is not the audit trail. Pages like `get audit`: `--page-size`, `--page-token`, `--all`. |
| `get usage` | What the workspace has used of its allowance this month: used, left, over, and whether the allowance is suspended (needs `usage.read`). The figures come from the metering service and follow the model calls by a few seconds; when it cannot be reached the command fails and shows no figure. |
| `get invoices` | The bill preview first (marked `preview`, not final), then past invoices newest first, at most 24: number, status, period, total with currency, and each invoice's lines (name, quantity, total). Prints `no invoices` when there are none; `-o json` for the raw list (needs `billing.read`; owners and maintainers). |
| `get billing` | The plan of the account, a change scheduled for the end of the period, and a table of every plan it could be on: current, selectable and why not, and the change in fee and credits (needs `billing.read`; owners and maintainers). It shows the subscription id that `billing change` and `billing cancel` name with `--based-on`. |

Each kind has one name, singular for one thing and plural for a list. `get persona NAME -o yaml` writes a Persona file that `apply -f` reads back unchanged; it carries no id and no version in the spec. The compiled artifact is part of a release and is shown only when one release is read.

## Deleting a resource

`robotelos delete KIND NAME` deletes a prompt, a model, a skill, an MCP server, an agent or a persona (`KIND` is `prompt`, `model`, `skill`, `mcp-server`, `agent` or `persona`). It finds the resource by its exact name; a name shaped like an id is still a name. An agent goes with its draft and its releases, and `delete agent` takes no `--scope`, since agent names are unique in an account. `delete persona` takes no `--scope` either, and its output names the id that was deleted. It reads the stored version first and sends it with the request, so a resource that changed in between is refused and nothing is deleted.

A deletion cannot be undone. Without `--yes` the command asks `delete KIND/NAME? This cannot be undone. [y/N]` on standard error and reads the answer from standard input, from a terminal or from a pipe. Only `y` or `yes` deletes. Any other answer deletes nothing. An empty answer or the end of the input also deletes nothing, and the command fails, so a script with a closed input does not look successful. `--yes` skips the question. Add `--ignore-not-found` to make a name that does not exist exit 0 with nothing deleted.

A prompt, model, skill or MCP server that is still in use is refused by the server, and the command shows the reason. An agent is refused while a rollout, a deployment or a promotion of it, or a sub-agent link of another agent, still uses one of its releases; remove that first. Archive a model or an MCP server instead if you only want it out of use.

The old `prompt create`, `update` and `delete`, `model create`, `update` and `delete`, `skill create`, `update` and `delete`, `mcp-server create` and `delete`, `agent delete`, and `persona create`, `update` and `delete` commands were removed and answer "unknown command" with a pointer to `apply -f` or `delete`. `mcp-server update` and `mcp-server binding …` stay, because `apply` never changes how an existing connection is reached. `persona list` and `persona show` were removed too, with a pointer to `get personas` and `get persona NAME`; `persona duplicate` stays, because it copies rather than declares.

The old `deploy`, `promote`, `deployment …`, `eval record`, `env …`, `agent …` and `promotion …` commands were removed: each did something an `apply` or `get` now does. The REST and gRPC API are unchanged.

## Next steps

- [Ship an agent from draft to production](/docs/operate/ship-an-agent/)
- [Release a version gradually](/docs/operate/release-gradually/)
- [Permissions](/docs/reference/permissions/)
