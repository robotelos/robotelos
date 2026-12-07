---
title: "RoboCoP naming migration"
description: "Upgrade UI routes, SDK imports and deployment configuration for the RoboCoP name."
weight: 15
---

RoboCoP is the official name of the Robotelos Conversation Protocol. The
previous working name was MCoP. The v1 wire contract is unchanged; this
migration changes name-bearing UI routes, SDK identifiers and deployment
configuration.

## Update UI integrations

The UI's same-origin HTTP proxy moved from `/mcop/v1/stream` and
`/mcop/v1/rpc` to `/robocop/v1/stream` and `/robocop/v1/rpc`. Update browser
clients, reverse-proxy rules, health checks and monitoring probes. The former
paths are removed and have no compatibility alias. The upstream gateway routes
remain `GET /v1/stream` and `POST /v1/rpc`.

The monorepo TypeScript client moved from `ui/lib/mcop` to `ui/lib/robocop`.
Its class is now `RoboCoPClient`, and the proxy helper is
`proxyRoboCoPRequest`. Update internal imports and any custom route handlers.
These are not separately released npm packages.

## Update deployment configuration

Set `ROBOCOP_PROTOCOL_URL` for the UI's gateway address. In the Helm chart,
replace `ui.protocolURL` with `ui.robocopURL`. The old environment variable and
chart key are ignored; there are no aliases. The protocol-specific browser
test variables use the `ROBOCOP_E2E_PROTOCOL_*` and `ROBOCOP_E2E_CONFORMANCE`
names, including protocol port and JWT secret, issuer and audience settings.
The Control Plane's former `ROBOTELOS_WEB_PROTOCOL_JWT_*` signing variables
are now `ROBOCOP_WEB_JWT_*`. All former `ROBOTELOS_GATEWAY_*` runtime variables
are now `ROBOCOP_GATEWAY_*`, including gateway authentication, listener,
database, resource-limit and worker settings. The old variable names are ignored;
update all configuration before upgrading.

## Wire contract

Operation names, JSON fields, discovery metadata, command IDs, cursors, receipts,
the `Robotelos-Connection` header, WebSocket and gRPC addresses, and journal
semantics have not changed. Existing Go SDK entry points remain available.

## Next steps

See the [protocol specification](/docs/specification/) and the
[RoboCoP migration details](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robocop-naming-migration.md).
