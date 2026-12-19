---
id: SOL-002
type: solution-strategy
title: "Technology stack: Go, PostgreSQL and protobuf-first APIs"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]", "[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [solution-strategy]
drivers: ["[[CON-006-go-control-plane-and-data-plane-on-postgresql]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]", "[[CON-002-open-source-under-apache-2-0]]"]
decisions: ["[[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]", "[[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]]", "[[DR-012-next-js-web-application-with-go-control-api]]", "[[DR-035-monorepo-application-and-module-boundaries]]"]
state: current
superseded-by:
---

# Technology stack: Go, PostgreSQL and protobuf-first APIs

> follows [[arc42]] (section 4)

**In short.** The platform is written in Go on PostgreSQL, with one API contract (protobuf) shared by the web console, the CLI, the MCP server and automation. The choice favours few moving parts that a small team and coding agents can maintain.

## Strategy

- Platform services in Go, one module, standard library first, small packages with consumer-defined interfaces → maintainable by a small team and coding agents.
- PostgreSQL used directly (pgx, own migration runner, no ORM, no Supabase) → transactions, row-level security and the ledger stay in one place ([[CON-006-go-control-plane-and-data-plane-on-postgresql]]).
- Control API protobuf-first over gRPC with a REST/JSON gateway (grpc-gateway, protovalidate) → one contract for UI, CLI, MCP and automation ([[DR-012-next-js-web-application-with-go-control-api]]).
- Web console in Next.js/React against that API ([[DR-012-next-js-web-application-with-go-control-api]]); a desktop console in Wails for protocol testing.
- Model access through Genkit Go and the OpenAI client; MCP through the official Go SDK ([[DR-009-genkit-go-provides-model-access-tool-calling-mcp-and-skills]]).
- OpenTelemetry API in core packages, the SDK only at process start ([[DR-006-the-opentelemetry-api-is-allowed-in-the-core-packages]]).
- Code evidence: go.mod (pgx, grpc-gateway, protovalidate, genkit, openai-go, modelcontextprotocol/go-sdk, otel, koanf, cobra, wazero, livekit).
