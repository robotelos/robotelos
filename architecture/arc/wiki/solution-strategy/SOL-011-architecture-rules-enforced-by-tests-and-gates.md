---
id: SOL-011
type: solution-strategy
title: Architecture rules enforced by tests and gates
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[CON-002-open-source-under-apache-2-0]]"]
decisions: ["[[DR-008-license-strategy]]", "[[DR-035-monorepo-application-and-module-boundaries]]"]
state: current
superseded-by:
---

# Architecture rules enforced by tests and gates

> follows [[arc42]] (section 4)

**In short.** Architecture rules are checked by tests and CI gates rather than by convention: forbidden imports fail the build, coverage never goes down, and the database is tested against a real PostgreSQL.

## Strategy

- Dependency direction is enforced by Go internal visibility, depguard rules and the internal/architecture tests, not by convention ([[DR-035-monorepo-application-and-module-boundaries]]).
- Coverage floors per package that are never lowered; PostgreSQL integration tests with Testcontainers; goroutine-leak checks; a standard-library-only fault-injection toolkit.
- Apache-2.0 for everything, only permissive dependencies, DCO sign-off ([[DR-008-license-strategy]]).
- Agents work from AGENTS.md, status-classed documents and accepted ADRs; a plan is never evidence that something exists.
