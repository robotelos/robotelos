---
id: DR-006
type: decision-record
title: "The OpenTelemetry API is allowed in the core packages"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0006]
aliases: ["ADR 0006"]
kind: architecture
decided: 2026-11-13
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# The OpenTelemetry API is allowed in the core packages

> follows [[MADR]]. Mirrors robotelos [ADR 0006](https://github.com/robotelos/robotelos/blob/main/docs/adr/0006-opentelemetry-api-in-core-packages.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

The core packages were standard-library only, but logs, metrics and traces must follow the call stack through core code.

Details: [ADR 0006](https://github.com/robotelos/robotelos/blob/main/docs/adr/0006-opentelemetry-api-in-core-packages.md), section "Context".

## Considered Options

- Keep the core free of dependencies and wrap telemetry behind own interfaces
- Allow the OpenTelemetry API, but not the SDK, in the core

The reasons for and against each are in [ADR 0006](https://github.com/robotelos/robotelos/blob/main/docs/adr/0006-opentelemetry-api-in-core-packages.md).

## Decision Outcome

Core packages may import the small, stable OpenTelemetry API, which does nothing until a process installs an SDK. Only the server processes install the SDK and exporters.

- **robotelos status:** Accepted
- **Implemented:** yes

## More Information

Status line of the ADR: Accepted, 2026-11-13 (project owner: "build it", after the recommendation in `docs/architecture/observability.md`).
