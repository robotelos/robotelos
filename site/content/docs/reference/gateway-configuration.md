---
title: "Gateway configuration"
description: "Every ROBOTELOS_GATEWAY_* environment variable of the gateway, with its default."
weight: 4
---

The gateway is a role of the data plane server (`cmd/robotelos-data-plane`). Set `ROBOTELOS_DATAPLANE_ROLES` to the roles a process runs: `gateway` serves the conversation protocol, `engine` advances accepted work, and `gateway,engine` runs both. Unset means `engine` alone. A role name that is misspelled, repeated or empty stops the process with exit code `2`.

The gateway reads its configuration from the environment at startup and validates all of it before it starts. Problems are reported together, and the process exits with code `2`.

| Variable | Default | Meaning |
|---|---|---|
| `ROBOTELOS_GATEWAY_DATABASE_URL` | required | PostgreSQL connection as `robotelos_app` |
| `ROBOTELOS_GATEWAY_WORKER_DATABASE_URL` | required | PostgreSQL connection as `robotelos_worker` |
| `ROBOTELOS_GATEWAY_DATA_URL` | unset | Optional. PostgreSQL connection to `robotelos_data` as a member of `robotelos_app`. Set it and the gateway also answers for released agents (an agent id that is a control-plane UUID). Needs `ROBOTELOS_GATEWAY_ENVIRONMENT` and the goal agent. It is a secret and never appears in a log or an error. The gateway does not start when the database is down, its role bypasses row level security (unless `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` is set) or its schema is not migrated. `/readyz` does not check it |
| `ROBOTELOS_GATEWAY_TOKENS_FILE` | one of these | Path to the bearer-token file (JSON), for development. Tokens must be at least 8 characters. Refused when `ROBOTELOS_GATEWAY_ENVIRONMENT` is `prod` |
| `ROBOTELOS_GATEWAY_JWT_JWKS_URL` or `ROBOTELOS_GATEWAY_JWT_SECRET_FILE` | one of these | JWT sign-in: the control plane's (or your identity provider's) published keys, or a shared secret file (HS256). A `prod` gateway accepts only the JWKS URL |
| `ROBOTELOS_GATEWAY_JWT_ISSUER`, `ROBOTELOS_GATEWAY_JWT_AUDIENCE` | required with JWT | The issuer and the base audience. A token is accepted only with the audience `<base>:<environment>:<fleet id>`, for example `robotelos-gateway:dev:6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f`; the bare base audience is refused |
| `ROBOTELOS_GATEWAY_ENVIRONMENT`, `ROBOTELOS_GATEWAY_FLEET_ID` | required with JWT | The environment of the gateway (`dev`, `stg` or `prod`; `local` and unset are refused with JWT) and the id (UUID) of its fleet, as the control plane knows it. A token for another environment or fleet is refused |
| `ROBOTELOS_GATEWAY_CREDENTIALS` | unset | Comma-separated `account/id` of the JWT credentials that belong to a product in front of Robotelos and act for its end users, for example `acct_1/par_gw-shop` (the id as Robotelos knows it, with `par_`). A development token is marked with `"gateway": true` in the tokens file instead. A marked credential is accepted only together with the end user's identity token in `X-Auth-Identity` (gRPC metadata `x-auth-identity`), on every route; the conversation then belongs to that end user, not to the credential; any other credential is accepted only without that header. A gateway connection cannot refresh its token yet: it ends when the first of its two tokens expires, and the client connects again |
| `ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL`, `ROBOTELOS_GATEWAY_IDENTITY_JWT_ISSUER`, `ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE` | required when a credential is marked | The published keys, the issuer and the base audience of the end users' identity tokens. The base audience is composed like `ROBOTELOS_GATEWAY_JWT_AUDIENCE` and must differ from it. Needs `ROBOTELOS_GATEWAY_ENVIRONMENT` (`dev`, `stg` or `prod`) and `ROBOTELOS_GATEWAY_FLEET_ID`. The control plane does not issue these tokens yet, so there is nothing to mark in a real deployment before it does |
| `ROBOTELOS_GATEWAY_HTTP_ADDR` | `:8787` | SSE, WebSocket, `/healthz` and `/readyz` |
| `ROBOTELOS_GATEWAY_GRPC_ADDR` | `:8788` | gRPC listener; `off` disables it |
| `ROBOTELOS_GATEWAY_ALLOWED_ORIGINS` | none | Comma separated origins whose web pages may open a WebSocket, for example `app.example.com,*.partner.test`. A `*` matches any characters except a slash, dots included. Empty allows only pages served from the gateway's own host. A bare `*` is refused at startup |
| `ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL` | `20` | Connections one principal may hold at once. The one over the limit is answered with `limit_exceeded` and closed. `off` removes the limit |
| `ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION` | `100` | Conversations one connection may follow. Subscribing again to one already followed does not count. `off` removes the limit |
| `ROBOTELOS_GATEWAY_COMMAND_RATE` | `20` | Commands per second one principal may send over all its connections. Over the limit a command is answered with `rate_limited` and the wait. `off` removes the limit |
| `ROBOTELOS_GATEWAY_COMMAND_BURST` | twice the rate | Commands a principal may send at once before the rate applies |
| `ROBOTELOS_SSE_OWNER` | unset | Name of this gateway replica for routing an SSE stream between replicas on the HTTP port, for example the pod name. Set it together with `ROBOTELOS_SSE_PEER_DOMAIN`; both unset switches routing off. Environment only: the gateway config file refuses this key |
| `ROBOTELOS_SSE_PEER_DOMAIN` | unset | DNS domain under which the other replicas are reached by their names, for example the headless peer service. Environment only: the gateway config file refuses this key |
| `ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES` | connection queue bytes × 20 | Estimated live-feed queue bytes shared by the gateway process. `0` uses the default; `off` disables the process cap. The same setting is `gateway.processQueueBytes` in Helm and may be used in the gateway config file. Quote large exact byte counts in YAML values files. It does not account for transport buffers after `Send` returns. |
| `ROBOTELOS_GATEWAY_WORKERS` | `8` | Concurrent agent turns per replica |
| `ROBOTELOS_GATEWAY_TURN_LEASE` | `30s` | A turn not finished within this time is claimed again |
| `ROBOTELOS_GATEWAY_MAX_TURN_ATTEMPTS` | `3` | After this many attempts the turn ends as failed |
| `ROBOTELOS_GATEWAY_MAX_CONNS` | `20` | Connection pool size per role |
| `ROBOTELOS_GATEWAY_OBSERVATION_KEYS_FILE` | unset | switches on `POST /v1/observations/{source}/{account}`, the signed door through which a source tells Robotelos that something changed (ADR 0052 decision 3). The file is JSON, `{"sources":[{"source":"shop","account":"acct_1","secrets":["..."],"keys":["price/"]}]}`: secrets of at least 32 bytes, two while a source rotates, and in `keys` the beginnings of the observation keys the source may report (required; another key is refused with 403); it is read again when it changes, and a broken file refuses every delivery. A source signs with headers `Robotelos-Timestamp` (unix seconds, within 5 minutes), `Robotelos-Delivery` (its id; a repeat is stored once) and `Robotelos-Signature: v1=<hex HMAC-SHA256 of "v1:<timestamp>:<source>:<account>:<delivery>:" + body>`; the body is `{"key":...,"version":...,"value":{...}}` |
| `ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE` | `10` | how many new goals one person may start with the goal agent within a minute (ADR 0065, #594), a whole number from 1 to 120. There is no limit on how many goals are open; the rate keeps a client or words repeated in a loop from starting work faster than a person asks. A person above it is told in words to ask again in a moment |
| `ROBOTELOS_GATEWAY_PERSONAL_AGENTS` | unset | comma-separated ids of the agents that are personal (ADR 0063, #593): each person has one conversation with such an agent in the gateway's environment, and every direct conversation they start with it, from any device, is that one. Needs `ROBOTELOS_GATEWAY_ENVIRONMENT`; an empty id stops the start. A connection through a gateway credential that acts for end users cannot start one. Conversations that exist when an agent is added stay ordinary |
| `ROBOTELOS_GATEWAY_MOCK_AGENT_DELAY` | `0` | Artificial reply delay of the mock agent |
| `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` | `false` | Allows an application role that can bypass row level security. Only for local experiments |

The four boolean settings (`ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE`, `ROBOTELOS_GATEWAY_INSPECT`, `ROBOTELOS_GATEWAY_A2A`, `ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE`) are read with Go's `strconv.ParseBool` after surrounding spaces are trimmed (ADR 0047, decision 1): `1`, `t`, `T`, `TRUE`, `true`, `True` and `0`, `f`, `F`, `FALSE`, `false`, `False`. Unset, empty or only spaces keeps the default `false`. Any other value, such as `yes`, stops the start with exit code `2`. Changed by #482: a value with spaces around it, such as ` true `, was refused before and is accepted now.

The two SSE settings and the process queue limit had other names before; the old names have no alias. If one is still set, the gateway does not start, exits with code `2` and names the new name. See the [upgrade note](/docs/specification/migration/#gateway-settings-renamed).

## Startup checks

- The application role cannot bypass row level security.
- The schema has the newest migration that this version of the gateway needs. A database at an older version is refused with the reason.

If either check fails, the gateway exits with the reason.

## Token file

```json
{"tokens": {"a-long-random-secret": {"id": "par_alice", "account": "acct_1", "display": "Alice"}}}
```

Mount the file read-only and keep it out of version control.

## Next steps

- [Run the gateway](/docs/deploy/run-the-gateway/)
- [Production notes](/docs/getting-started/production-notes/)
