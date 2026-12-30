# agent-stack

A Claude Code mod for the development flow of this repo: it splits work between cheap
sub-agents and a stronger reviewer, enforces two checks that a prompt alone cannot, and
shows what is happening in a live panel next to the chat.

The flow itself is also written down as a skill, `/dev <issue>` (`.claude/skills/dev/`),
which works without the mod; how to write an issue is the skill `issue-writing`. The mod adds the agents, the checks and the panel.

## Use it

From any clone:

```bash
claude --plugin-dir tooling/agent-stack
```

or set `CLAUDE_CODE_PLUGIN_DIRS` to the folder. The first time, Claude Code asks once
whether to turn mods on. The panel opens with `/stack`.

The agent types are registered when a turn starts. If `agent-stack:*` types are missing in
a session, start a new session.

## The agents

| Agent | Model | Job |
|---|---|---|
| `issue-writer` | Haiku 5.5, medium | Writes a GitHub issue like a product owner (follows `.claude/skills/issue-writing`), as a draft by default, and creates it only when told the person allowed it; reports back the draft text, or only the URL once it has filed the issue |
| `issue-checker` | Haiku 5.5, medium | Reads an issue and its links before anyone builds: dependencies, whether its claims match the code, and which open pull requests change the paths its Detail section names |
| `explorer` | Haiku 5.5, medium | Reads and searches code, read-only, reports with file:line |
| `researcher` | Sonnet 5.5, medium | Web research, with sources |
| `scout` | Haiku 5.5, medium | Small checks: run a command, compare a claim to a file |
| `worker` | Opus 5.5, medium | Implements a bounded, already checked change and runs the tests |
| `react-reviewer` | Sonnet 5.5, medium | Reviews changed code under `apps/console/frontend`: react-doctor score plus the React rules |
| `advisor` (also the planner: it does the plan check) | Opus 5.5, high; the plan check runs on Fable (model override on the call) | Checks the plan before the work and the result before "done", against `AGENTS.md` and `docs/PRD.md`; never writes code |

Go changes have no dedicated reviewer here. The `advisor` acceptance check reads the
nearest `AGENTS.md` and the product invariants, and the gate is `make check`.

All agents work and report in English (the main agent answers the person in their own
language). Every prompt asks for a fixed short output, "proven" kept apart from "assumed", and what
was not checked.

## The two checks

- **Write check.** Only `agent-stack:worker` is gated. It is refused `Edit`, `Write`, `NotebookEdit` and any shell
  command that is not on a short read-only list (no redirections, no `sed -i`, no `find -exec`,
  no `sort`, and so on; an empty command is refused too), until an `advisor` has finished a plan
  check after the last finished `worker` and before this one started. A verdict that starts with
  `NOT OK` does not count. So each `worker` needs its own plan check; workers started together
  after one plan check share it. The worker then stops and reports, instead of working around
  it. The list keeps an honest agent from writing; it is not a security boundary, and the other
  agents (scout, issue-writer, advisor) are read-only by their prompts only. The git hooks and
  the review stay the hard checks.
- **Stop check.** The session cannot end while a `worker` ran and no `advisor` finished after it
  with a verdict other than `NOT OK`. It does not fire while an agent is still running.

Switch them off with `IS_WRITE_GATE_ON` and `IS_STOP_GATE_ON` in `hooks/register.tsx`.

## The panel

Stages of the flow, which agents ran and how often, one row per sub-agent (model, task,
time, context, output tokens, tool calls), tool counts, skills that were loaded and by
whom, the advisor's plan and verdict, and a log.

## Same flow in Codex

Codex supports the same building blocks (see the OpenAI Codex docs on subagents,
AGENTS.md, skills and hooks). Nothing below is generated yet; this is the mapping.

| Here | In Codex |
|---|---|
| The delegation rule | `AGENTS.md` (already read by Codex) |
| `/dev` | a skill under `.agents/skills/dev/SKILL.md` |
| One agent above | a TOML file under `.codex/agents/` with `name`, `description`, `developer_instructions` and model settings |
| Write check, stop check | Codex hooks (`PreToolUse`, `Stop`); today `AGENTS.md` says Codex runs no hooks here |
| The panel | none |

Models differ: pick the OpenAI models that match "cheap worker, stronger checker".

## Known limits

- Adapted from the predecessor to robotelos (GitHub, `gh`, `make check`). The owner uses it
  locally and reports that it works well (2026-12-29). The write check, stop check and
  acceptance check have no recorded test of their own. The panel's layout was adjusted from one
  screenshot in the original repo.
- The write check recognises the `advisor` sub-agent, not the built-in `/advisor` tool.
- Installing through the root marketplace entry (`.claude-plugin/marketplace.json`) is not
  verified; `--plugin-dir` is.
- `react-reviewer` runs `react-doctor` from `apps/console/frontend`; that path is the only
  React code in this repo.
- Cost: every sub-agent run costs tokens. For a typo or a docs change, skip the flow.
