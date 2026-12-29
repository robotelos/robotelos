---
id: FR-058
type: functional-requirement
title: Harden RoboCoP realtime delivery, recovery and backpressure (Centrifuge-inspired)
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-151]
stereotype: agile
level: feature
parent: ["[[FR-002-converse-with-agents-from-any-client]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Harden RoboCoP realtime delivery, recovery and backpressure (Centrifuge-inspired)

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **realtime delivery hardened for recovery and backpressure, keeping the protocol and journal**, so that **live conversations stay reliable and efficient under production load**.

Issue: [robotelos#151](https://github.com/robotelos/robotelos/issues/151).

**PROBLEM / GOAL**

Live delivery works, but under production load slow clients, reconnect storms and node restarts can waste memory or lose the live stream. The tracking issue [robotelos#151](https://github.com/robotelos/robotelos/issues/151) hardens recovery and backpressure, using Centrifugo as a reference, without changing the protocol or the journal ([[DR-010-delivery-layer-for-the-robotelos-conversation-protocol]]).

**Success metric(s).**

The delivery benchmarks don't regress ([[QR-017-delivery-performance-does-not-regress]]), and one slow or noisy client can't starve others ([[QR-013-one-noisy-principal-does-not-starve-others]]).

**Scope.** in: the sub-tasks of the tracking issue · out: what the parent epic excludes.

## Hierarchy

- **Parent:** [[FR-002-converse-with-agents-from-any-client]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
