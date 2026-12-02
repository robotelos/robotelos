---
title: "Fleets"
description: "How the fleet agent pulls desired state, the transports, the streams and the local test setup, for operators and contributors."
maturity: fleet-sync
weight: 11
aliases:
  - /docs/fleet/
no_list: true
---

This section explains how it works underneath. If you want to use Robotelos, start with [Ship an agent](/docs/operate/ship-an-agent/) and [Agents, versions and environments](/docs/concepts/agents-and-environments/).

The hybrid control plane keeps what *should* run in PostgreSQL and lets a small **fleet agent** in each cluster pull it and apply it. These pages describe how it works.

1. [How fleet sync works](/docs/concepts/fleets/how-it-works/): desired state, the agent, releases and the data database.
2. [Transports](/docs/concepts/fleets/transports/): gRPC first, an HTTP/1.1 endpoint as the fallback.
3. [Watch and Observe](/docs/concepts/fleets/streams/): waiting for changes without polling, and reporting state back.
4. [Run it locally on Kubernetes](/docs/concepts/fleets/local-kubernetes/): two kind clusters, load, soak and Chaos Mesh tests.
5. [Deployments](/docs/concepts/fleets/deployments/): a deployment from the console to a cluster, and how the servers are deployed.
