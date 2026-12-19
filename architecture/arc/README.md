# Robotelos architecture and requirements

This repository describes **what [Robotelos](https://github.com/robotelos/robotelos)
must do and how it is built**, in a form you can read without opening the code.
Robotelos is an open-source platform for the full AI agent lifecycle, from development and evaluation to deployment and operation. Its target is durable, goal-driven and proactive agents with native multimodal interaction, inspired by autonomous robotics and independent of a mandatory Kubernetes deployment.

The carrier communications target adds numberless web/app access, native IMS, qualified multimedia participation and external CCaaS handover, without a mandatory communications vendor. See [SOL-018](wiki/solution-strategy/SOL-018-carrier-multimedia-communication-and-external-handover.md).

**Browse it:** [arc.robotelos.dev](https://arc.robotelos.dev/)
(rebuilt on every push to `main`).

## Where to start

| If you want to know… | Read |
|---|---|
| Why Robotelos exists and what success means | [GOAL-001 vision](wiki/goals/GOAL-001-durable-recoverable-agents-that-people-talk-to.md) and its objectives in [`wiki/goals/`](wiki/goals/) |
| What is in and out of scope | [CTX-001 platform scope](wiki/context/CTX-001-robotelos-platform-scope.md) |
| Who uses it | [`wiki/stakeholders/`](wiki/stakeholders/): customer, agent builder, tenant administrator, operator, integrator, core maintainer |
| What it must do | [`wiki/functional-requirements/`](wiki/functional-requirements/): 11 epics, their features and the stories from open GitHub issues |
| How well it must do it | [`wiki/quality-requirements/`](wiki/quality-requirements/): durability, no duplicate effects, tenant isolation, voice latency and more, each as a testable scenario |
| The big architecture choices, in short | [`wiki/solution-strategy/`](wiki/solution-strategy/), starting with [SOL-001](wiki/solution-strategy/SOL-001-durable-engine-with-separate-planes-on-postgresql.md) |
| The parts and how they fit | [building blocks](wiki/building-blocks/), [runtime scenarios](wiki/runtime-scenarios/), [deployment nodes](wiki/deployment-nodes/), [crosscutting concepts](wiki/crosscutting-concepts/) |
| Why a decision was made | [`wiki/decisions/`](wiki/decisions/): one page per robotelos ADR, with problem, options and outcome |
| What a word means | [`wiki/domain-terms/`](wiki/domain-terms/): Run, Goal, Task, Effect, Operation ledger, fencing, release, rollout, R-DYN… |

Every page links the sources it was derived from (`raw/sources/`) and the pages it
relates to, so you can follow a requirement to the building block that answers it
and the decision behind that.

## How it relates to the robotelos repository

The [robotelos repository](https://github.com/robotelos/robotelos) is the authority.
Its PRD, ADRs and architecture documents win wherever this wiki disagrees, and the
decision records here mirror its ADRs instead of making new ones
([custom/conventions.md](custom/conventions.md)). This wiki is a structured,
cross-linked view of those documents, the open issues and the code, kept readable
for developers and architects who are new to the code base.

What has been captured so far:

| Source | Became |
|---|---|
| [PRD](raw/sources/SRC-001-robotelos-prd-2026-12-02.md) | vision, scope, stakeholders, constraints, the first quality requirements, 11 epics and their features |
| [ADRs](raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08.md) | 44 decision records, solution strategies, level-1 building blocks |
| [Open issues](raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08.md) | stories with acceptance criteria, linked to their issue |
| [Glossary](raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08.md) | domain terms |
| [Target architecture, charts, binaries](raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries.md) | building blocks, runtime scenarios, deployment nodes, crosscutting concepts |
| [Quality documents](raw/sources/SRC-006-robotelos-quality-documents-2026-12-08.md) | quality requirements and objectives |

See also the [platform vision source](raw/sources/SRC-011-purposeful-autonomy-platform-vision.md) for the expanded strategic objectives and the corresponding [product documentation PR](https://github.com/robotelos/robotelos/pull/548). The new objectives are draft proposals with open measurement targets and horizons.

## Page status

Every page carries a `status`. Almost everything is `draft`: derived from the
sources by an agent and not yet confirmed by a maintainer. A page becomes
`accepted` only through a pull request that a maintainer approves. Anything marked
`> [!assumption]` is a proposal without a source.

## Working on it

The wiki follows the [Systems42](ABOUT-SYSTEMS42.md) method: sources go into
`raw/`, an agent turns them into typed pages in `wiki/` after stress-testing them
with you, and `AGENTS.md` holds the rules every agent follows.

- **Add a source:** drop the file into `raw/` and ask your agent to capture it
  (`_system/workflows/capture.md`). It asks you questions before it writes pages.
- **Change a page:** edit it, or ask the agent to. Drafts are committed straight
  to `main`. Promotions to `accepted` and changes to `_system/` or `AGENTS.md` go
  through a pull request.
- **Commits** are signed off (`git commit -s`), as in robotelos.
- **Agents:** Claude Code reads `AGENTS.md` through `CLAUDE.md` and finds the
  skills in `.claude/skills/`. Other agents read `AGENTS.md` directly.

### Run the dashboard locally

- **Docker:** `./dashboard.sh` (or `make dev`) serves the pinned release
  (`dashboard_version:` in [`_system/wiki.yaml`](_system/wiki.yaml)) at
  `http://localhost:8080`.
- **Without Docker:** `./dashboard.sh uv` (or `make uv`) runs the same release with
  [uv](https://docs.astral.sh/uv/).
- **Obsidian:** open this folder with *Open folder as vault* to browse and edit the
  pages with their graph.

Details: [docs/INSTALL.md](docs/INSTALL.md) and [docs/GETTING-STARTED.md](docs/GETTING-STARTED.md).

### Branding and publishing

The Robotelos logo and colours live in [`brand/`](brand/). The
[Pages workflow](.github/workflows/pages.yml) builds the static dashboard from
`main` with that branding and publishes it to GitHub Pages.

## Licence

The Robotelos content (`wiki/`, `raw/`, `brand/`, `custom/` and this README) is
licensed under [Apache-2.0](LICENSE), like robotelos itself. The Systems42 method
files (`_system/`, `docs/`, `.agents/skills/`, `AGENTS.md`) keep their own licence,
CC BY-SA 4.0; see [ABOUT-SYSTEMS42.md](ABOUT-SYSTEMS42.md).
