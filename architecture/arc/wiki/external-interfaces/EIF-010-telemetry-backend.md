---
id: EIF-010
type: external-interface
title: Telemetry backend
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[CC-004-observability-without-payloads]]", "[[QR-014-no-secrets-or-payloads-in-telemetry]]", "[[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]"]
tags: [external-interface]
partner: "An OpenTelemetry collector and the backends behind it"
tier: support
short-title: "Telemetry"
flows:
  - { data: "Traces, metrics and logs, without payloads or secrets", direction: "outbound", format: "OTLP", trigger: "Continuously from every process", label: "telemetry" }
---

# Telemetry backend

**Purpose.** Lets operators watch and diagnose the platform with their own tools.

**Flows.** Every process exports through the standard OpenTelemetry variables. Telemetry never carries prompts, model text, tool inputs or credentials ([[CC-004-observability-without-payloads]]).

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
