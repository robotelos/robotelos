---
title: "Command-line tools"
description: "Every command of the robotelos CLI, the chat client and the gateway, with their flags and output options."
weight: 1
no_list: true
---

Robotelos ships three command-line programs:

- **`robotelos`** manages instances, resources, fleets, the local stack and the database.
- **`robotelos-chat`** is a terminal client for talking to an instance.
- **`gateway`** runs the gateway by itself, for deployments.

Build them once from the repository root:

```bash
go build -o robotelos ./cmd/robotelos
go build -o robotelos-chat ./protocol/cmd/robotelos-chat
```

## Commands at a glance

| You want to | Command | Page |
|---|---|---|
| Choose an instance or sign in | `robotelos context`, `login`, `logout`, `whoami` | [Instances, sign-in and accounts](/docs/reference/cli/instances-and-sign-in/) |
| Manage accounts and invitations | `robotelos account`, `invitation` | [Instances, sign-in and accounts](/docs/reference/cli/instances-and-sign-in/) |
| Create or change agents, versions, rollouts, evaluations, environments, prompts, models, skills and MCP servers | `robotelos apply -f FILE` | [Resources](/docs/reference/cli/resources/) |
| Read agents, versions, rollouts, promotions, the audit trail, fleets, prompts, models, skills and MCP servers | `robotelos get KIND [NAME]` | [Resources](/docs/reference/cli/resources/) |
| Delete a prompt, model, skill or MCP server | `robotelos delete KIND NAME` | [Resources](/docs/reference/cli/resources/) |
| Decide, withdraw or advance a release | `robotelos approve`, `reject`, `cancel`, `advance`, `revoke`, `can-i` | [Resources](/docs/reference/cli/resources/) |
| Run a complete instance on your machine | `robotelos dev up`, `doctor`, `status`, `down` | [Local stack and database](/docs/reference/cli/local-stack-and-database/) |
| Migrate or check the database | `robotelos-migrate up`, `status` | [Local stack and database](/docs/reference/cli/local-stack-and-database/) |
| Administer fleets and runtime pools | `robotelos fleet`, `robotelos pool` | [Fleets and runtime pools](/docs/reference/cli/fleets/) |
| Chat with an agent from a terminal | `robotelos-chat` | [robotelos-chat and gateway](/docs/reference/cli/chat-and-gateway/) |
| Run the gateway on its own | `gateway` | [robotelos-chat and gateway](/docs/reference/cli/chat-and-gateway/) |
| Run, lint and compare scenario tests | `robotelos test run`, `lint`, `resume`, `regrade`, `diff` | [Test and evaluate agents](/docs/test/) |

## Choosing the instance

Every `robotelos` command takes `--context NAME` to pick a saved connection. Without it, the `ROBOTELOS_CONTEXT` variable is used, then the current context. See [Instances, sign-in and accounts](/docs/reference/cli/instances-and-sign-in/).

## Output for scripts

Add `-o json` to `context list`, `robotelos-migrate status` or `dev status` to get stable JSON for scripts and CI. The default is plain text for people.

## Environment

| Variable | Used by | Meaning |
|---|---|---|
| `ROBOTELOS_CONTEXT` | all commands | Context to use when `--context` is not given |
| `ROBOTELOS_CONFIG` | `context` | Path of the config file (default `~/.robotelos/config`) |
| `ROBOTELOS_DATABASE_URL` | `robotelos-migrate` | PostgreSQL connection string |
| `ROBOTELOS_MIGRATIONS_DIR` | `robotelos-migrate` | Migrations folder (default `db/migrations`) |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Error, or a check that failed |
| 2 | Configuration error (gateway) |
