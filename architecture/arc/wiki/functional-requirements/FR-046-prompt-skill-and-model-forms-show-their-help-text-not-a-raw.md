---
id: FR-046
type: functional-requirement
title: Prompt, skill and model forms show their help text, not a raw key
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-107]
stereotype: agile
level: story
parent: ["[[FR-009-work-and-inspect-in-the-web-console]]"]
building-blocks: []
priority: Must
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Prompt, skill and model forms show their help text, not a raw key

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the prompt, skill and model forms to show their help text instead of raw translation keys**, so that **I understand what each field expects**.

Issue: [robotelos#107](https://github.com/robotelos/robotelos/issues/107).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the English UI, when Create Prompt opens at Basics, then the line under Name is the sentence, not the word nameFormatHelp.
- Given the English UI, when Create Skill and the AI model form open, then no raw key appears.
- Given the German UI, when the same forms open, then the help text is German (the catalog has the key).
- Given a check over the form code, when a key used by a form is missing from its English catalog, then the check fails (negative).
- Given a check over the form code, when all keys exist, then the check passes (negative control).

## Hierarchy

- **Parent:** [[FR-009-work-and-inspect-in-the-web-console]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
