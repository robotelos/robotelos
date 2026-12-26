---
id: DR-031
type: decision-record
title: "Delegated identity for engine calls to the Control API, and claim-based Control API tokens"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0029]
aliases: ["ADR 0029"]
kind: architecture
decided: 2026-11-22
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Delegated identity for engine calls to the Control API, and claim-based Control API tokens

> follows [[MADR]]. Mirrors robotelos [ADR 0029](https://github.com/robotelos/robotelos/blob/main/docs/adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A run outlives the session that started it. Acting with the user's session token would either stop legitimate work or let work continue with authority the person no longer has.

Details: [ADR 0029](https://github.com/robotelos/robotelos/blob/main/docs/adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md), section "Context".

## Considered Options

- Reuse the reconnecting client's token
- Store the user's token or refresh token
- An unbounded execution identity
- The identity provider's impersonation
- A delegated identity checked again at use

The reasons for and against each are in [ADR 0029](https://github.com/robotelos/robotelos/blob/main/docs/adr/0029-delegated-identity-for-engine-calls-to-the-control-api.md).

## Decision Outcome

A durable run never treats an earlier session as a permanent grant. The engine calls the Control API with a delegated identity scoped to the actor, account and grant, which the authorization boundary checks again at each use.

- **robotelos status:** Accepted
- **Implemented:** partly

## More Information

Status line of the ADR: Accepted. Approved by the project owner on 2026-11-22 as ADR-MA-009 (design first), with its follow-up decisions of the same day. Recorded as a numbered ADR on 2026-11-25 without a change of content.
