---
id: FR-151
type: functional-requirement
title: "Explain the words of an organization to its agent"
status: draft
local-authoring: true
created: 2026-12-29
updated: 2026-12-29
sources: ["[[raw/sources/SRC-019-terms-things-and-their-relations-design-review-2026-12-29]]"]
related: ["[[DR-052-what-the-types-of-things-mean-is-kept-in-reviewed-term-files]]"]
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-001-manage-agents-and-releases-declaratively]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[GOAL-009-agents-reliably-achieve-desired-outcomes]]"]
delivery:
delivery-checked:
---

# Explain the words of an organization to its agent

## Story

As an [[STK-003-agent-builder]] I want **to explain the words of our organization to its agent**, so that **employees get answers that fit our house and not the usual meaning of a word**.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the instructions of an agent explain a word, when a person asks about it in another supported language, then the answer uses the explained meaning.
- Given a question whose answer the explanations do not hold, then the agent says that it does not know.
- Given a question that needs none of the explained words, then the answer is as good as without them.
- Given an explanation says that something needs approval, then this alone neither grants nor enforces anything; approval stays with the capability.
- A change of the explanations reaches people only with a published release of the agent.

## Hierarchy

- **Parent:** [[FR-001-manage-agents-and-releases-declaratively]].
- **Children:** none.

## Realization and evidence

- **Decision:** [[DR-052-what-the-types-of-things-mean-is-kept-in-reviewed-term-files]], decision 8: the words are text in the instructions. There is no glossary resource and no block of its own in the prompt.
- **Measured** on 2026-12-29 with `qwen3:8b`: 18 of 90 answers right without the words, 66 of 90 with them. Of the questions that join two relations 27 of 48 were right. See section 3.63 of [ROBOTELOS-AGENT-E2E-SCENARIOS.md](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md).
- **Guide:** [Teach an agent the words of your company](https://github.com/robotelos/robotelos/blob/main/site/content/docs/operate/teach-your-words.md).

> [!note] A glossary that many agents share, and one that is too long to be given as a whole, are not covered.
