---
title: "Local stack and database"
description: "The robotelos commands that run a local instance with Docker (dev) and manage PostgreSQL migrations (db)."
weight: 3
---

## Local stack: `dev`

`robotelos dev` runs a complete instance on your machine for testing. It needs Docker.

| Command | What it does |
|---|---|
| `robotelos dev doctor` | Checks Docker, the config file, the state folder and the ports. Lists every failure. Exit code 1 if anything fails. |
| `robotelos dev up` | Starts PostgreSQL in Docker, applies the migrations and runs the gateway. Ctrl-C stops the gateway and keeps the database. |
| `robotelos dev status` | Shows the state of the database container. |
| `robotelos dev down` | Removes the database container. Add `--volumes` to delete its data too. |

`dev up` accepts these flags:

| Flag | Default | Meaning |
|---|---|---|
| `-http` | `127.0.0.1:8787` | HTTP address of the gateway (SSE and WebSocket) |
| `-grpc` | `127.0.0.1:8788` | gRPC address; `off` disables it |
| `-postgres-port` | `5433` | Host port for PostgreSQL |
| `-context-name` | `dev` | Name of the context that `dev up` registers and makes current |

The token for the local instance is written to `~/.robotelos/dev/token`. The generated secrets are kept in `~/.robotelos/dev/state.json`, readable by you only.

## Database: `robotelos-migrate`

| Command | What it does |
|---|---|
| `robotelos-migrate status` | Lists each migration as applied, pending or changed. |
| `robotelos-migrate up` | Applies the pending migrations. Refuses if an applied file has changed. |
| `robotelos-migrate up --dry-run` | Runs the pending migrations in a transaction and rolls it back, so you can check them. |
| `robotelos-migrate new CHAIN NAME` | Creates an empty, timestamped migration file in the chain you name (`engine`, `control` or `data`). |
| `robotelos-control-plane rotate-epoch --yes` | After the control database was restored to an earlier point, starts a new epoch of its desired state, so that every fleet takes the snapshot it is given next whatever its revision. A command of the control-plane binary, not of the CLI or of `robotelos-migrate`. Reads `ROBOTELOS_CONTROL_DATABASE_URL`, the control database as the `robotelos_control` login. In a Helm install run it inside the control-plane pod, which already has the variable: `kubectl exec <control-plane-pod> -- <binary> rotate-epoch --yes`, where the binary is `/usr/local/bin/app` in the released images (`/app` in the images built from `deploy/app/Dockerfile`). |
| `robotelos-migrate repair --status applied\|reverted --yes VERSION` | Fixes the version table after a manual change. Runs no SQL; refuses a changed file. |

`up`, `status` and `--dry-run` read the database address from `ROBOTELOS_DATABASE_URL`. This keeps the password out of the command line. Use `--dir` or `ROBOTELOS_MIGRATIONS_DIR` to choose another migrations folder.

## Next steps

- [Quickstart](/docs/getting-started/quickstart/)
- [Database migrations](/docs/deploy/database-migrations/)
