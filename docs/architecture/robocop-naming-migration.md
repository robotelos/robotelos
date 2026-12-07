# RoboCoP naming migration

**Status: implemented (2026-12-07).** This note records the upgrade impact of
the name-bearing changes made in issue #151.

RoboCoP is the official name of the Robotelos Conversation Protocol. This
migration updates user-facing names and name-bearing UI configuration while
leaving the protocol's wire contract and authoritative journal unchanged.

## Changes and upgrade steps

| Former name | Current name | Upgrade action |
| --- | --- | --- |
| UI same-origin route `/mcop/v1/stream` and `/mcop/v1/rpc` | `/robocop/v1/stream` and `/robocop/v1/rpc` | Update browser clients, reverse-proxy rules and external monitoring probes. The old route is removed; there is no alias. |
| TypeScript SDK directory `ui/lib/mcop` and `McopClient` | `ui/lib/robocop` and `RoboCoPClient` | Update internal imports and class references. This is a monorepo UI SDK, not a released package. |
| Proxy function `proxyMcopRequest` | `proxyRoboCoPRequest` | Update custom Next.js route handlers to import the renamed function. |
| `ROBOTELOS_PROTOCOL_URL` | `ROBOCOP_PROTOCOL_URL` | Rename the UI deployment environment variable. The old variable is ignored. |
| `ui.protocolURL` Helm value | `ui.robocopURL` | Update Helm values and `--set` arguments. The old chart key no longer configures gateway routing. |
| `ROBOTELOS_E2E_PROTOCOL_*`, `ROBOTELOS_E2E_CONFORMANCE` | `ROBOCOP_E2E_PROTOCOL_*`, `ROBOCOP_E2E_CONFORMANCE` | Rename the protocol-specific test variables when running UI gateway conformance and browser tests. This includes port, JWT secret file, issuer and audience. |
| `ROBOTELOS_WEB_PROTOCOL_JWT_*` | `ROBOCOP_WEB_JWT_*` | Rename Control Plane conversation-token signing configuration. This includes secret/key files, issuer, audience, retired keys and OpenBao settings. |
| `ROBOTELOS_GATEWAY_*` | `ROBOCOP_GATEWAY_*` | Rename all gateway runtime environment variables, including listener addresses, database/authentication, resource limits and worker settings. |

The upstream RoboCoP HTTP binding remains `GET /v1/stream` and `POST /v1/rpc`.
Only the UI's same-origin prefix changed. WebSocket and gRPC addresses, the
`Robotelos-Connection` header, operation names, JSON fields, discovery metadata,
command IDs, cursors, and receipt semantics are unchanged. Existing Go SDK
entry points already use the generic `protocol` package and remain stable.

No permanent compatibility route, environment alias, Helm alias, or deprecated
TypeScript class is provided by the application. Existing deployments must
stage version-specific environment/configuration for old and new pods during a
rolling upgrade, then coordinate the browser route cutover with the UI release;
old binaries and UI builds ignore the new names, while new binaries and UI
builds ignore the old names. The local installer is a versioned external
contract: it passes both chart keys so a pinned old chart and the current chart
each receive the value they understand, and it rejects a `ROBOTELOS_UI_SOURCE`
checkout that has not adopted `ROBOCOP_PROTOCOL_URL`.
