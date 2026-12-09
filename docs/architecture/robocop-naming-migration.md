# RoboCoP naming migration

**Status: implemented (2026-12-07).** This note records the upgrade impact of
the name-bearing changes made in issue #151.

RoboCoP is the official name of the Robotelos Conversation Protocol. This
migration updates user-facing names and name-bearing UI configuration while
leaving the protocol's wire contract and authoritative journal unchanged.
Environment variables keep their `ROBOTELOS_*` names (`ROBOTELOS_GATEWAY_*`,
`ROBOTELOS_WEB_*`, `ROBOTELOS_PROTOCOL_URL`, `ROBOTELOS_E2E_*`), because they
configure Robotelos components, not the protocol.

## Changes and upgrade steps

| Former name | Current name | Upgrade action |
| --- | --- | --- |
| UI same-origin route `/mcop/v1/stream` and `/mcop/v1/rpc` | `/robocop/v1/stream` and `/robocop/v1/rpc` | Update browser clients, reverse-proxy rules and external monitoring probes. The old route is removed; there is no alias. |
| TypeScript SDK directory `ui/lib/mcop` and `McopClient` | `ui/lib/robocop` and `RoboCoPClient` | Update internal imports and class references. This is a monorepo UI SDK, not a released package. |
| Proxy function `proxyMcopRequest` | `proxyRoboCoPRequest` | Update custom Next.js route handlers to import the renamed function. |
| `ui.protocolURL` Helm value | `ui.gatewayURL` | Update Helm values and `--set` arguments. The old chart key no longer configures gateway routing. |

The upstream RoboCoP HTTP binding remains `GET /v1/stream` and `POST /v1/rpc`.
Only the UI's same-origin prefix changed. WebSocket and gRPC addresses, the
`Robotelos-Connection` header, operation names, JSON fields, discovery metadata,
command IDs, cursors, and receipt semantics are unchanged. Existing Go SDK
entry points already use the generic `protocol` package and remain stable.

No permanent compatibility route, Helm alias, or deprecated TypeScript class is
provided by the application. Coordinate the browser route cutover with the UI
release. The local installer is a versioned external contract: it passes both
chart keys so a pinned old chart and the current chart each receive the value
they understand.
