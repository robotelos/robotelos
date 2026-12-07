---
title: "Resources: apply, get and decisions"
linkTitle: "Resources"
description: "The robotelos commands for desired state: apply, get, approve, reject, cancel, advance, revoke and can-i, with every kind apply accepts and every name get reads."
weight: 2
---

## Resources: `apply`, `get`, and promotion decisions

Desired state has one way in (`apply`) and one way out (`get`). All commands accept `--account ID` (default: your active account) and `-o text|json`.

| Command | What it does |
|---|---|
| `robotelos apply -f FILE` | Creates or updates every resource in the file (several may be separated by `---`). Applying the same file twice changes nothing. |
| `robotelos get KIND [NAME]` | Reads one resource or a list. |
| `robotelos approve promotion ID [--comment T]`, `reject promotion ID [--comment T]` | Records a decision on a promotion. |
| `robotelos cancel promotion ID` | Withdraws a promotion. |
| `robotelos advance rollout AGENT/ENV [--generation N]` | Takes a canary's next step now, whether or not its pause has run, or makes the candidate the stable version when it is on its last step. See [Release a version gradually](/docs/operate/release-gradually/). |
| `robotelos revoke rollout AGENT/ENV [--generation N]` | Stops an environment serving the agent: sets `revoked: true` on the rollout, which keeps its version. Serving again is an apply with a version and `revoked: false`. Nothing else is cancelled; a pending promotion stays. |
| `robotelos can-i [PERMISSION]` | Says yes, or fails with no, whether your role may do something; without a name it lists what your role may do. See [Permissions](/docs/reference/permissions/). |

Kinds `apply` accepts. Every document must say `apiVersion: robotelos.io/v1`; a file with another or no `apiVersion` in any document is refused before anything is applied.

| Kind | Fields | Effect |
|---|---|---|
| `Agent` | `metadata.name`, `spec.model`, `prompt`, optional `spec.strategy` (`goal_task` or `react`), … | Creates the agent or updates its draft. Never publishes. Without `spec.strategy`, a new agent is `goal_task` and an existing one keeps its strategy. |
| `AgentRelease` | `metadata.agent`, optional `spec.preview: true` | Freezes the draft as the next release (the same one again if nothing changed). With `preview`, builds a test release that runs in dev only and is never promoted. |
| `AgentRollout` | `metadata.agent`, `metadata.environment`, optional `metadata.generation`, `spec.version` (required), optional `spec.strategy`, `spec.paused` and `spec.revoked` | Makes the version the desired state of `dev` or `stg`. With a `strategy` (`canary` with `steps`, or `blueGreen` with a `match`) the version is served next to the stable one; see [Release a version gradually](/docs/operate/release-gradually/). For a gated environment such as `prod`, it records a promotion that waits for approval and changes nothing yet. `revoked: true` stops serving (maintainer): state `REVOKED`, the version stays in the spec, no strategy or steps allowed, and it is never a promotion. A missing `spec.version` is an error. `robotelos revoke rollout AGENT ENVIRONMENT [--generation N]` sets the same field. |
| `Evaluation` | `spec.agent`, `version`, `environment`, `name`, `passed` | Records evidence a promotion can require. |
| `Environment` | `metadata.name`, `spec.enabled` and/or `spec.promotion` | Turns the optional `stg` on or off; sets who must approve promotions into the environment (see [Permissions](/docs/reference/permissions/)). |

`spec.strategy` means two different things: on an `Agent` it is a single word, the execution strategy; on an `AgentRollout` it is an object, how a new version is rolled out.

Names `get` accepts:

| Command | Reads |
|---|---|
| `get agents`, `get agent NAME` | Agents |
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

Each kind has one name, singular for one thing and plural for a list. The compiled artifact is part of a release and is shown only when one release is read.

The old `deploy`, `promote`, `deployment …`, `eval record`, `env …`, `agent …` and `promotion …` commands were removed: each did something an `apply` or `get` now does. The REST and gRPC API are unchanged.

## Next steps

- [Ship an agent from draft to production](/docs/operate/ship-an-agent/)
- [Release a version gradually](/docs/operate/release-gradually/)
- [Permissions](/docs/reference/permissions/)
