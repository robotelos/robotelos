---
id: DR-048
type: decision-record
title: Offers read by a browser agent where a source has no interface
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0055]
aliases: ["ADR 0055"]
kind: architecture
decided: 2026-12-22
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-149-compare-eligible-offers-and-their-total-costs]]", "[[QR-053-research-results-support-accurate-and-reproducible-comparisons]]"]
amends: []
superseded-by: []
---

# Offers read by a browser agent where a source has no interface

> follows [[MADR]]. Mirrors robotelos [ADR 0055](https://github.com/robotelos/robotelos/blob/main/docs/adr/0055-offers-read-by-a-browser-agent.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Most offers people compare are on web pages, not behind an interface, and nothing could read such a page.

Details: [ADR 0055](https://github.com/robotelos/robotelos/blob/main/docs/adr/0055-offers-read-by-a-browser-agent.md), section "Context".

## Considered Options

- An own sandbox with a computer-use model
- A hosted browser-agent provider behind the offers source contract (chosen after the amendment)
- No page reading; structured sources only

The reasons for and against each are in [ADR 0055](https://github.com/robotelos/robotelos/blob/main/docs/adr/0055-offers-read-by-a-browser-agent.md).

## Decision Outcome

The browser agent is a source of `offers.compare`, not a capability, so the engine, planner and ranking do not change. Code builds the task from the query and an operator's site manifest, and keeps only values written on the returned page text. Slow reads answer with Retry-After, and jobs count against the research budget. The amendment of the same day puts hosted providers first.

- **robotelos status:** Accepted
- **Implemented:** no (a page-agent package exists, not wired into the engine)

## More Information

Status line of the ADR: Accepted, 2026-12-22, amended the same day (hosted providers first). How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
