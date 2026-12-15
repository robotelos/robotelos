---
title: "Run the gateway"
description: "Run the conversation server on PostgreSQL with row level security: migrate the database, configure tokens and roles, start one or more replicas."
weight: 1
aliases:
  - /docs/guides/run-the-gateway/
---

The gateway is the conversation protocol on PostgreSQL. Several replicas share one database, wake each other through `LISTEN/NOTIFY` (with a polling fallback), and claim agent turns under a lease. This guide runs one gateway against a local database. The [Helm chart README](https://github.com/robotelos/robotelos/blob/main/deploy/helm/README.md) shows the Kubernetes install.

## Before you start

- PostgreSQL 17 (the version the integration tests use).
- Go 1.27.5.
- The repository checked out.

## 1. Create the database and migrate it

Migrations run as a database owner, not as the gateway's roles. Read the owner URL from the environment so it does not appear in the command line:

```bash
export ROBOTELOS_DATABASE_URL='postgres://owner@localhost:5432/robotelos?sslmode=disable'
go run ./cmd/robotelos-migrate up
```

The migrations create two roles: `robotelos_app`, which is bound by row level security, and `robotelos_worker`, which claims queued turns across accounts through its own row level security policies and has no `BYPASSRLS`. Roles are cluster-wide, so the migration creates them only if they are missing and never with a password. Give each role a login, or let a login role `SET ROLE` to it. See [Database migrations](/docs/deploy/database-migrations/).

## 2. Create a token file

Authentication is a static bearer-token file. It is meant for development and small installations, and the gateway refuses to start without it:

```json
{"tokens": {"a-long-random-secret": {"id": "par_alice", "account": "acct_1", "display": "Alice"}}}
```

Tokens must be at least 8 characters. Use long random values, and keep the file out of the repository.

## 3. Set the configuration

```bash
export ROBOTELOS_GATEWAY_DATABASE_URL='postgres://robotelos_app:CHANGE_ME@localhost:5432/robotelos?sslmode=disable'
export ROBOTELOS_GATEWAY_WORKER_DATABASE_URL='postgres://robotelos_worker:CHANGE_ME@localhost:5432/robotelos?sslmode=disable'
export ROBOTELOS_GATEWAY_TOKENS_FILE="$HOME/.config/robotelos/tokens.json"
```

The full list of variables and their defaults is in the [gateway configuration reference](/docs/reference/gateway-configuration/).

To accept the conversation tokens of a control plane instead, set `ROBOTELOS_GATEWAY_JWT_JWKS_URL`, `ROBOTELOS_GATEWAY_JWT_ISSUER` and `ROBOTELOS_GATEWAY_JWT_AUDIENCE`, and name the gateway's environment and fleet with `ROBOTELOS_GATEWAY_ENVIRONMENT` (`dev`, `stg` or `prod`) and `ROBOTELOS_GATEWAY_FLEET_ID` (the fleet's UUID). A token is accepted only when its audience is `<audience>:<environment>:<fleet id>`. A `prod` gateway accepts only the published keys, never a token file or a shared secret.

## 4. Start it

```bash
ROBOTELOS_DATAPLANE_ROLES=gateway go run ./cmd/robotelos-data-plane
```

The gateway is a role of the data plane server: one binary, `dataplane`, runs the roles in `ROBOTELOS_DATAPLANE_ROLES` (`gateway`, `engine`). It serves the conversation protocol with the `gateway` role. The gateway checks at startup that the application role cannot bypass row level security and that the schema is at least the version it needs. If it cannot start, it logs every configuration problem at once and exits with code 2.

Check that it is up:

```bash
curl -s http://127.0.0.1:8787/healthz
curl -s http://127.0.0.1:8787/readyz
```

`/healthz` answers while the process is alive. `/readyz` answers when the gateway can serve requests.

{{< diagram name="gateway-topology" caption="Replicas share one database. A committed event wakes the other replicas without polling." >}}

## 5. Run more replicas

Start more processes with the same configuration. They share the database and wake each other through `LISTEN/NOTIFY`. Each replica uses `ROBOTELOS_GATEWAY_WORKERS` concurrent agent turns, so the total throughput is the sum over replicas.

A turn that is not finished within `ROBOTELOS_GATEWAY_TURN_LEASE` (default 30 seconds) is claimed again by another worker. After `ROBOTELOS_GATEWAY_MAX_TURN_ATTEMPTS` attempts it ends as failed.

## Container and Kubernetes

The gateway is a role of the data plane server. Install it with the `robotelos-data` Helm chart, which runs the released `robotelos-data-plane` image:

```bash
helm install robotelos-data deploy/helm/robotelos-data \
  --set gateway.enabled=true \
  --set gateway.externalConfig=true \
  --set 'gateway.envFrom[0].secretRef.name=gateway-settings' \
  --set controlPlane.address=control.example:443
```

Here `gateway-settings` is a Secret you create with the variables of this guide, and `controlPlane.address` is the fleet endpoint of your control plane (the chart sets up a fleet agent, which needs it). With `gateway.externalConfig=true` the gateway reads its settings from `gateway.envFrom` and from `volumes` and `volumeMounts` for files such as the token file. The [Helm chart README](https://github.com/robotelos/robotelos/blob/main/deploy/helm/README.md) lists every value. Supply your own secrets; the chart holds none for an external configuration.

## Next steps

- [Gateway configuration](/docs/reference/gateway-configuration/)
- [Production notes](/docs/getting-started/production-notes/)
