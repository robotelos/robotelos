---
id: DT-018
type: domain-term
title: Sandbox Provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What runs an agent
agreed: false
stereotype:
---

# Sandbox Provider

**Definition.** The seam that gives a run an isolated place to execute code (ensure, resume, suspend, inspect, endpoint).

**In context.**  As built: Interface `hosts.ExecutionHost` (`runtime/dataplane/internal/execution/hosts/contracts.go`), with the Agent Substrate adapter in `hosts/substrate`. ADR 0022.

**Distinguish from.** An [[DT-017-execution-provider]] runs one call; a sandbox provider prepares the place where agent code runs and is only used for runs in a sandbox.
