---
id: FR-050
type: functional-requirement
title: A placeholder in a prompt is filled in before the model reads it
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-111]
stereotype: agile
level: story
parent: ["[[FR-003-have-goals-pursued-through-planned-tasks]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# A placeholder in a prompt is filled in before the model reads it

## Story

As a [[STK-003-agent-builder|agent builder]] I want **placeholders in a prompt filled in before the model reads it**, so that **the model sees real values, not template syntax**.

Issue: [robotelos#111](https://github.com/robotelos/robotelos/issues/111).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a released agent whose prompt is "You help ((name))." with a required argument name, when a conversation starts with name "Ada" (mechanism: open question 1), then the instructions the scripted model receives read "You help Ada.".
- (negative) Given the same prompt, when a conversation starts without name, then the start is refused, the refusal names name, and the model is not called.
- (negative) Given name is "((secret))", when the agent runs, then the model reads the text "((secret))" and no other value is inserted.
- Given a prompt with no placeholders, when the agent runs, then the instructions equal the stored content byte for byte.
- Given the same release and the same arguments, when the agent runs twice, then the instructions are identical and the release digest is unchanged.
- Given name is "Tom & Jerry", when the agent runs, then the model reads "Tom & Jerry" (only if the ADR decides no HTML escaping; otherwise rewrite to the decided form).

## Hierarchy

- **Parent:** [[FR-003-have-goals-pursued-through-planned-tasks]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
