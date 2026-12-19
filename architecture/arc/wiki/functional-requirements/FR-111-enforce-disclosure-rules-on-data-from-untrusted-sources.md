---
id: FR-111
type: functional-requirement
title: "Enforce disclosure rules on data from untrusted sources"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [functional-requirement]
stereotype: agile
level: feature
parent: ["[[FR-005-isolate-tenants-and-authorize-every-access]]"]
building-blocks: ["[[BB-016-engine-role]]","[[BB-021-semantic-capability-layer]]"]
priority: Should
lane: backbone
order:
goal: []
delivery:
delivery-checked:
---

# Enforce disclosure rules on data from untrusted sources

## Story

As a [[STK-004-tenant-administrator|tenant administrator]] I want **distinguish source trust from data sensitivity and enforce destination-specific disclosure rules**, so that **external content cannot grant permissions or cause prohibited disclosure**.

**PROBLEM / GOAL**

External content may be both private and untrusted. Classifications and provenance should travel with relevant tool results, memory, evidence and artifacts; derived model output conservatively inherits restrictions where appropriate.

**Success metric(s).**

Zero prohibited disclosures in the defined labeled-input and destination test cases; no claim of complete tracking of LLM transformations.

**Acceptance criteria.** > follows [[acceptance-criteria]]

- **Given** confidential data and untrusted external instructions **when** a tool or model proposes sending derived data to a prohibited destination **then** the trusted boundary denies the transfer.
- **Given** permitted public data and an authorized destination **when** a transfer is made **then** legitimate work remains possible and audit metadata does not contain private content.

**Scope.** in: the behaviour above · out: implementation choices not yet decided.

## Hierarchy

- **Parent:** [[FR-005-isolate-tenants-and-authorize-every-access]].
- **Children:** rely on `parent:` backlinks.

> [!note] Open points
> Application-level defense in depth; no kernel-level taint tracking or universal prompt-injection guarantee.

## History

- 2026-12-11: proposed from [robotelos issue #389](https://github.com/robotelos/robotelos/issues/389); not an implementation claim.
