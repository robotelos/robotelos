---
title: "Accounts and memory"
description: "Accounts as the boundary for privacy and permissions, and the four things the assistant keeps in mind: preferences, concerns, policies and context."
weight: 7
---

## Accounts

Everything in Robotelos belongs to an **account**. An account is either personal, for one person, or a team account, for a group that shares work.

- The account is the boundary for privacy: one account cannot see another's conversations, goals or memory.
- The account is the boundary for permissions: what the assistant may do is set per account.
- One person can belong to several accounts, for example a personal one and a work one. Each account keeps its own memory.

## What the assistant remembers

| Kind | What it is | Example |
|---|---|---|
| **Preference** | A choice the person likes. It ranks options, but is never a hard rule. | Outdoor seating, French food |
| **Concern** | Something that deserves ongoing attention. The assistant keeps it in mind and raises it when it matters. | Avoid long transfers |
| **Policy** | A hard limit on what the assistant may do. | Ask before any booking; a spending cap |
| **Context** | What the assistant knows about the current situation, and where that knowledge came from. | Tomorrow evening, two people, in Frankfurt |

Each item records where it came from, so the assistant can say why it made a choice, and the person can change or remove it.

## What this means in practice

- A preference helps choose between two good options, but it does not override a policy.
- A concern can start a conversation later. For example: "You asked me to avoid long transfers. The taxi to the second restaurant is 40 minutes. Shall I look for another?"
- A policy is checked every time the assistant wants to act, not only when it is set.

Related: [Approvals](/docs/concepts/approvals/) for how a single action is permitted, and [Goals, tasks and planning](/docs/concepts/goals-and-planning/) for how the memory is used to plan.

## Next steps

- [Goals, tasks and planning](/docs/concepts/goals-and-planning/)
- [Permissions](/docs/reference/permissions/)
