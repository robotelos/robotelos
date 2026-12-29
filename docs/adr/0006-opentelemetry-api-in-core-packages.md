# ADR 0006: The OpenTelemetry API is allowed in the core packages

- **Status:** Accepted, 2026-11-13 (project owner: "build it", after the recommendation in `docs/architecture/observability.md`).
- **Implemented:** yes (2026-11-25). `protocol/server` imports the OpenTelemetry API (for example `commands.go`). The package `runtime/internal/telemetry` named below does not exist: the SDK setup is `otelsetup`, the helpers are `runtime/internal/obs`.
- **Date:** 2026-11-13
- **Scope:** The rule that `protocol`, `protocol/server` and `protocol/client` use only the standard library.

## In short

**Problem.** The core packages were standard-library only, but logs, metrics and traces must follow the call stack through core code.

**Options.**

- Keep the core free of dependencies and wrap telemetry behind own interfaces
- Allow the OpenTelemetry API, but not the SDK, in the core

**Decision.** Core packages may import the small, stable OpenTelemetry API, which does nothing until a process installs an SDK. Only the server processes install the SDK and exporters.

## Context

Until now the core packages were standard-library-only, and third-party code lived in the transport bindings. Robotelos emits logs, metrics and traces through OpenTelemetry (`docs/architecture/observability.md`). Spans must follow the call stack through the server, and metrics are recorded inside the command, turn and stream code, which is core code.

## Decision

1. The core packages may import the OpenTelemetry **API** (`go.opentelemetry.io/otel`, `otel/metric`, `otel/trace`, `otel/attribute`). The API is small, stable, built for libraries, and does nothing until a process installs an SDK.
2. They never import the **SDK** or an exporter. Only `runtime/cmd/*` processes, through `runtime/internal/telemetry`, install the SDK.
3. Instruments and attribute names live in one package, `protocol/telemetry`, so names exist once and a test can check the allowed attribute keys.
4. Everything else about the core stays: no other third-party imports.

## Consequences

- A user of the SDK who does not use OpenTelemetry pays almost nothing and sees no new configuration.
- A hand-written `Observer` interface was considered and rejected: it would re-implement spans and metrics and drift from the semantic conventions.
- `go.mod` lists the OTel API modules as direct requirements. The SDK modules are required by the runtime binaries only.
