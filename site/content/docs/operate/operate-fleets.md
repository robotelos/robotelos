---
title: "Operate fleets"
description: "For platform administrators: connect a cluster to Robotelos, keep it healthy, and see whether it has caught up."
maturity: fleet-sync
weight: 4
aliases:
  - /docs/guides/operate-fleets/
---

A **fleet** is a cluster that runs agents. This guide is for platform administrators. If you only ship agents, you need [Ship an agent](/docs/operate/ship-an-agent/).

## How a cluster joins

You create the fleet in Robotelos, then install the fleet agent in the cluster with the credential you get. The agent connects *out* to Robotelos, so you open no inbound path to the cluster.

```bash
robotelos fleet create prod-eu --class prod        # prints the credential once: store it as a secret
robotelos fleet grant <fleet-id> <account-id>      # which accounts this fleet serves
```

- `--class nonprod` serves `dev` and `stg`; `--class prod` serves `prod`.
- The credential is shown **once** and is never stored by Robotelos. If you lose it, rotate it: `robotelos fleet rotate-credential <fleet-id>`.
- For stricter setups the agent can also present a certificate that names the fleet. See [Transports](/docs/concepts/fleets/transports/).

In the cluster the agent needs the credential (as a file), the control plane address, a place to keep its cache, and where to write releases: a directory, or the fleet's own data database. Its settings are the `ROBOTELOS_FLEET_*` variables listed under [Transports](/docs/concepts/fleets/transports/).

## Shared runtime pools

Agents do not get a server each. A **runtime pool** is a group of identical servers that many agents share. You declare the pool; the cluster's operator creates and scales it.

```bash
robotelos pool put <fleet-id> shared -f pool.yaml
robotelos pool list <fleet-id>
robotelos pool get <fleet-id> shared
```

Deploying a new agent version does not change Kubernetes at all: the pool keeps running and picks up the new release.

## Is the fleet up to date?

```bash
robotelos fleet list
```

Each fleet shows the generation Robotelos wants and the one the fleet last reported. They are equal when the fleet is **in sync**. A fleet that falls behind keeps serving what it has; the gap tells you how long it has been out of reach or how far behind it is.

## If a network is difficult

The agent prefers gRPC. Where a proxy breaks it, the agent falls back to WebSocket and then to plain HTTP with server-sent events, and returns to gRPC when it works again. You change nothing except giving the agent the HTTP address. Details: [Transports](/docs/concepts/fleets/transports/).

## Try it on your laptop

You can run two clusters, one for non-production and one for production, and even break the network between them on purpose. See [Run it locally on Kubernetes](/docs/concepts/fleets/local-kubernetes/). To build the same two-fleet layout step by step on one machine, with mutual TLS, follow [Run two fleets by hand](/docs/operate/two-fleets-by-hand/).

## Upgrade: conversation tokens name their gateway

A conversation token is now issued for the gateway of one environment of one fleet, and its audience says so:
`<base audience>:<environment>:<fleet id>`, for example `robotelos-gateway:dev:6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f`. A gateway
accepts no other token, and no token with the bare base audience. When you upgrade:

1. Give every gateway its environment and fleet: `gateway.environment` (`dev`, `stg` or `prod`) and `gateway.fleetID` (the
   fleet's id, a lower-case UUID) in the `robotelos-data` chart, or `ROBOTELOS_GATEWAY_ENVIRONMENT` and
   `ROBOTELOS_GATEWAY_FLEET_ID` with `gateway.externalConfig`. A gateway with JWT sign-in does not start without both.
2. To fix a fleet's id in advance, set `fleets[].id` (or `devFleet.id`) in the `robotelos-control` chart to the same UUID. A
   fleet that is already registered keeps its id: use that one, or the bootstrap stops with "exists with another id".
3. A `prod` gateway accepts only the control plane's published keys: remove a shared secret or a tokens file from it. A
   control plane that signs only with a shared secret issues no `prod` token.
4. Tell the UI which gateway it serves: `ui.gatewayEnvironment` and `ui.gatewayFleetID` with `ui.gatewayURL` in the
   `robotelos-control` chart (`ROBOTELOS_PROTOCOL_ENVIRONMENT` and `ROBOTELOS_PROTOCOL_FLEET_ID` outside the chart).
5. Callers name the environment: `robotelos account conversation-token ID --environment ENV [--fleet FLEET-ID]`, the MCP tool
   `issue_conversation_token` with `environment` and `fleet_id`, and the Control API with a JSON body. Tokens from your own
   identity provider must carry the composed audience as well.

## Next steps

- [Fleets](/docs/concepts/fleets/)
- [Traces, metrics, logs and the audit trail](/docs/operate/observability/)
