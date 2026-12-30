---
title: "Local stack and database"
description: "The robotelos commands that run a local instance with Docker (dev) and manage PostgreSQL migrations (db)."
weight: 3
---

## Local stack: `dev`

`robotelos dev` runs a complete instance on your machine for testing. It needs Docker.

| Command | What it does |
|---|---|
| `robotelos dev doctor` | Checks Docker, the config file, the state folder, the ports and the identity provider. Lists every failure. Exit code 1 if anything fails. |
| `robotelos dev up` | Starts PostgreSQL in Docker, applies the migrations and runs the data plane (gateway) and the control plane, with a PostgreSQL container of its own. Without `--issuer-url` it also starts a Keycloak container (`robotelos-dev-keycloak`, `127.0.0.1:8081` only) with one user, `dev`, whose password is in `~/.robotelos/dev/credentials/dev-user-password`; that user is platform administrator. The container is made again at each start, so sign in again after a restart. With `--no-control-plane` it runs the data plane alone; with `--database-url-file` and neither `--issuer-url` nor `--control-database-url-file` too. Ctrl-C stops the processes and keeps the databases. |
| `robotelos dev status` | Shows the state of the database containers, the built-in Keycloak container with its address, the processes and their addresses. |
| `robotelos dev down` | Stops the processes and removes the database containers that `state.json` records. Add `--volumes` to also delete the volumes that this installation created; an adopted volume is kept, and the command to delete it is printed. It also removes the built-in Keycloak container. The credential key and the secret store of the control plane stay. |

`dev up` and `dev down` touch only containers and volumes that this installation created, or that you adopted. If a container or volume with one of these names comes from somewhere else, `dev up` stops and changes nothing. It also starts no database on a volume that another container mounts. See [Common problems](/docs/troubleshooting/common-problems/).

`dev up` accepts these flags:

| Flag | Default | Meaning |
|---|---|---|
| `--http` | `127.0.0.1:8787` | HTTP address of the gateway (SSE and WebSocket) |
| `--grpc` | `127.0.0.1:8788` | gRPC address; `off` disables it |
| `--postgres-port` | `5433` | Host port for PostgreSQL |
| `--adopt-database` | off | Take over, once, an existing container `robotelos-dev-postgres` and volume `robotelos-dev-pgdata` that this installation did not create |
| `--context-name` | `dev` | Name of the context that `dev up` registers and makes current |
| `--no-control-plane` | off | Run the data plane alone: no control plane, no identity provider |
| `--keycloak-port` | `8081` | Host port of the built-in Keycloak on `127.0.0.1`; not with `--issuer-url` |
| `--issuer-url` | none (built-in Keycloak) | An OIDC identity provider of your own instead of the built-in Keycloak; no container is started and no user is seeded. Its discovery document must answer and name the same issuer. Plain `http` only on `localhost`, `127.0.0.1` or `::1` |
| `--oidc-client-id` | `robotelos-web` | OIDC client of the control plane |
| `--oidc-client-secret-file` | none | File with the client secret; else the environment variable `ROBOTELOS_DEV_OIDC_CLIENT_SECRET`. No flag takes the value itself |
| `--web` | `127.0.0.1:8090` | Sign-in, web API and `/healthz` of the control plane; `127.0.0.1` or `localhost` only |
| `--fleet-grpc` | `127.0.0.1:8443` | Fleet coordinator gRPC, without TLS; loopback only |
| `--control-api` | `127.0.0.1:8444` | Native Control API gRPC, without TLS; loopback only; `off` disables it |
| `--platform-admin` | none | Robotelos user ids that administer the platform. Without it there is no platform administrator |
| `--control-postgres-port` | `5434` | Host port of the control plane's own PostgreSQL container |
| `--control-database-url-file` | none | File with the owner URL of an existing PostgreSQL for the control plane; else `ROBOTELOS_DEV_CONTROL_DATABASE_URL`. Required with `--database-url-file`, and never the same server as the data database |

The token for the local instance is written to `~/.robotelos/dev/token`. The generated secrets are kept in `~/.robotelos/dev/state.json`, readable by you only. The control plane's settings, including the client secret, are in `~/.robotelos/dev/config/control-plane.env`, also readable by you only (on Windows the file has an access list with your user only).

## Database: `robotelos-migrate`

| Command | What it does |
|---|---|
| `robotelos-migrate status` | Lists each migration as applied, pending or changed. |
| `robotelos-migrate up` | Applies the pending migrations. Refuses if an applied file has changed. |
| `robotelos-migrate up --dry-run` | Runs the pending migrations in a transaction and rolls it back, so you can check them. |
| `robotelos-migrate new CHAIN NAME` | Creates an empty, timestamped migration file in the chain you name (`engine`, `control` or `data`). |
| `robotelos-control-plane rotate-epoch --yes` | After the control database was restored to an earlier point, starts a new epoch of its desired state, so that every fleet takes the snapshot it is given next whatever its revision. A command of the control-plane binary, not of the CLI or of `robotelos-migrate`. Reads `ROBOTELOS_CONTROL_DATABASE_URL`, the control database as the `robotelos_control` login. In a Helm install run it inside the control-plane pod, which already has the variable: `kubectl exec <control-plane-pod> -- <binary> rotate-epoch --yes`, where the binary is `/usr/local/bin/app` in the released images (`/app` in the images built from `deploy/app/Dockerfile`). |
| `robotelos-migrate rotate-participation-epoch --yes` | Starts a new epoch for the assistants in phone calls, after the database lost something. Calls of the older epoch can then only be cleaned up, and new assistants wait for a while. After a restore: stop all participation controllers, restore, `robotelos-migrate up`, this command, start the controllers. After a failover that can have lost a confirmed write: stop the controllers and make sure that the old primary takes no more writes, this command, start the controllers. The wait counts from the command. It does not cover a controller that still writes to the old database, and not what controllers did on the promoted database before the command. Reads `ROBOTELOS_DATABASE_URL`, the owner of the database that the controllers use: in a Helm install the gateway's database of the data chart (secret key `owner-url`), not the fleet agent's data database and not the control database. Both the gateway's and the control database are called `robotelos` in the charts, so check the server that the output names. Run it only while the controllers are stopped: beside running ones it ends the assistants that are live. No chart runs this command, and no running container carries the owner's URL; only the init containers read it. Only `robotelos-participation` uses the participation tables (the sweep and the search), and nothing deploys it yet. |
| `robotelos-migrate stuck-participations [--limit N]` | Lists the assistants in phone calls that cannot be proven gone (state `closing`), the one that has been closing for longest first, at most N (1 to 999, default 100). Read only. An assistant that is leaving a call right now is listed too, for some seconds. The column CLOSING FOR counts from the moment the activation began to close, not from the request for the assistant. Needs a login of the group `robotelos_participation_operator` in `ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL`. |
| `robotelos-migrate write-off-participation --account A --call C --generation G --activation ID --operator NAME --reason TEXT [--yes]` | Writes one such activation off, when its media server is gone for good and not only down. Without `--yes` it shows what it would do and changes nothing, and exits with status 1 when `--yes` would be refused. After an unclear result at the commit, run the same command again. A superuser, a login that bypasses row-level security and a member of the controller role are refused. The name and the reason are kept with your database login, and cannot be undone. The call stays blocked for a new assistant, and a process that still runs the assistant may go on trying to take it out until its call ends. Give each person a login of their own: `robotelos-migrate roles --role jane_op=robotelos_participation_operator`. No phone numbers or customer data in the reason. |
| `robotelos-migrate repair --status applied\|reverted --yes VERSION` | Fixes the version table after a manual change. Runs no SQL; refuses a changed file. |

`up`, `status`, `--dry-run` and `rotate-participation-epoch` read the database address from `ROBOTELOS_DATABASE_URL`. The two participation commands for operators read `ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL` only, and never fall back to the owner's variable. This keeps the password out of the command line. Use `--dir` or `ROBOTELOS_MIGRATIONS_DIR` to choose another migrations folder.

## Next steps

- [Quickstart](/docs/getting-started/quickstart/)
- [Database migrations](/docs/deploy/database-migrations/)
