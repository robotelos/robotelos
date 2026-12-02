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

You can run two clusters, one for non-production and one for production, and even break the network between them on purpose. See [Run it locally on Kubernetes](/docs/concepts/fleets/local-kubernetes/).

## Next steps

- [Fleets](/docs/concepts/fleets/)
- [Traces, metrics, logs and the audit trail](/docs/operate/observability/)
