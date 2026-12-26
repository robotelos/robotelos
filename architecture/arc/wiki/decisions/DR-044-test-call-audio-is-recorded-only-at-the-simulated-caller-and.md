---
id: DR-044
type: decision-record
title: "Test-call audio is recorded only at the simulated caller and never stored in the product"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0040]
aliases: ["ADR 0040"]
kind: architecture
decided: 2026-12-06
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Test-call audio is recorded only at the simulated caller and never stored in the product

> follows [[MADR]]. Mirrors robotelos [ADR 0040](https://github.com/robotelos/robotelos/blob/main/docs/adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A failed voice test run leaves a transcript, but nobody can listen to it, and [[DR-004-retention-erasure-and-gdpr]] says the product stores no audio.

Details: [ADR 0040](https://github.com/robotelos/robotelos/blob/main/docs/adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md), section "Context".

## Considered Options

- Record in the gateway
- Record in the product and store it
- Record only at the simulated caller

The reasons for and against each are in [ADR 0040](https://github.com/robotelos/robotelos/blob/main/docs/adr/0040-test-call-audio-recorded-only-at-the-simulated-caller.md).

## Decision Outcome

Only the simulated caller in the test runner records, because it is the only place with both directions on one clock. Recording needs two switches, an environment variable and a request flag, and the product itself never stores audio.

- **robotelos status:** Accepted
- **Implemented:** no

## More Information

Status line of the ADR: Accepted, 2026-12-06. The owner approved the design and the limits (120 s per call, 7 days, 50 MB per CI run, `--environment local` only until a DPIA exists) in chat on 2026-12-06.
