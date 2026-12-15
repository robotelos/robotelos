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

In the Helm chart, replace `ui.protocolURL` with `ui.gatewayURL`. The old chart
key is ignored; there is no alias. Environment variables keep their names
(`ROBOTELOS_PROTOCOL_URL`, `ROBOTELOS_GATEWAY_*`, `ROBOTELOS_WEB_PROTOCOL_JWT_*`,
`ROBOTELOS_E2E_PROTOCOL_*`), because they configure Robotelos components.

## Gateway settings renamed

Three gateway settings carried the protocol prefix and now start with
`ROBOTELOS_` (ADR 0047, decision 4). There is no alias:

| Old name | New name |
|---|---|
| `ROBOCOP_SSE_OWNER` | `ROBOTELOS_SSE_OWNER` |
| `ROBOCOP_SSE_PEER_DOMAIN` | `ROBOTELOS_SSE_PEER_DOMAIN` |
| `ROBOCOP_GATEWAY_PROCESS_QUEUE_BYTES` | `ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES` |

The queue limit is renamed as a key of the gateway configuration file too; the
file refuses the old key as not a setting for the service. The two SSE settings
are read from the environment only. The Helm value `gateway.processQueueBytes`
keeps its name.

Upgrade the `robotelos-data` chart and the data plane image together:

- An old gateway image with the new chart ignores the new names. It starts
  without an error, but routing between gateway replicas is off and the process
  queue has its default size.
- A new gateway image that still finds an old name refuses to start and exits
  with code `2`. For an environment variable the message names the new name; for
  the old key in a configuration file it only says that the key is not a setting
  for this service.

Before the upgrade, check the sources in `gateway.envFrom` (ConfigMaps and
Secrets) and the gateway configuration file for the old names, and check
whether the image is pinned by a tag or a digest in your values (`image.tag` or
a component tag or digest), which keeps the old image under the new chart.

## Wire contract

Operation names, JSON fields, discovery metadata, command IDs, cursors, receipts,
the `Robotelos-Connection` header, WebSocket and gRPC addresses, and journal
semantics have not changed. Existing Go SDK entry points remain available.

## Next steps

See the [protocol specification](/docs/specification/) and the
[RoboCoP migration details](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robocop-naming-migration.md).
