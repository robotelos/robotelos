---
id: FR-051
type: functional-requirement
title: An environment with no rollout lets a person deploy a published release
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-121]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# An environment with no rollout lets a person deploy a published release

## Story

As a [[STK-003-agent-builder|agent builder]] I want **to deploy a published release from the console when an environment has none**, so that **I don't need a terminal for the first deployment**.

Issue: [robotelos#121](https://github.com/robotelos/robotelos/issues/121).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an agent with at least one published release and an environment with no rollout, When a person with agents.deploy opens the environment's deployment page, Then the empty state offers a form that lists the published releases of this agent and the immediate strategy, and the form is the primary action.
- Given the form with a release picked, When the person looks before confirming, Then the page states the release, the environment and that new conversations get it at once, and nothing is sent yet.
- Given a dev environment, When the person confirms, Then the page shows the rollout as serving the chosen release without a manual reload.
- Given a production (gated) environment, When the person looks before confirming, Then the page shows the existing approval wording, and after confirming it shows the change as waiting for approval, with nothing served yet.
- *(negative)* Given a person without agents.deploy, When they open the empty state, Then the action is disabled and the text names the missing permission in the existing wording.
- *(negative)* Given a production environment and a person with agents.deploy but without deployments.manage, Then the action is disabled and the text names deployments.manage.
- *(negative)* Given the environment got a rollout after the page was opened, When the person confirms, Then the request is refused as a conflict, nothing changes, the page explains the conflict, shows the current state, and lets the person repeat the action.
- *(negative)* Given an agent with no published release, Then the form offers no confirm and says that a release must be published first.
- … 2 more criteria in the issue.

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
