---
title: "Database migrations"
description: "Create, apply and check migrations with the robotelos CLI, and the rules that keep them safe."
weight: 2
aliases:
  - /docs/guides/database-migrations/
---

Robotelos keeps its PostgreSQL schema in versioned, checksummed migration files under `db/migrations/`. The `robotelos` CLI applies them.

## Commands

```bash
go run ./cmd/robotelos-migrate new engine create_employees   # empty, timestamped file
go run ./cmd/robotelos-migrate status                 # applied, pending or changed
go run ./cmd/robotelos-migrate up                     # apply what is pending
```

`up` and `status` read the connection string from `ROBOTELOS_DATABASE_URL`. The migrations directory defaults to `db/migrations` relative to the working directory; `ROBOTELOS_MIGRATIONS_DIR` or `--dir` changes it. Build the CLI with `go build -o robotelos ./cmd/robotelos` if you run it often.

## Rules

- **Never edit an applied migration.** The runner records a checksum for each applied version. A changed file makes `up` refuse to run. Add a new file instead.
- **File names are `YYYYMMDDHHMMSS_what_it_does.sql`.** The timestamp is the version. Two files with one version are refused.
- **Each migration runs in one transaction** together with its version row. A file whose first line is `-- robotelos:online` runs outside a transaction, for `CREATE INDEX CONCURRENTLY`; such a file must be safe to run twice.- **Concurrent migrators take turns.** An advisory lock serializes them.

## Current migrations

| File | Content |
|---|---|
| `20261113120000_durable_dispatch.sql` | Executions, execution events and the dispatch outbox |
| `20261113120100_conversations.sql` | Conversations, journal, membership, receipts, pending approvals, home-account index |
| `20261113120200_roles_and_rls.sql` | `robotelos_app` and `robotelos_worker`, grants, row level security |
| `20261113120300_agent_turns.sql` | The agent turn queue |
| `20261113120400_execution_rls.sql` | Row level security for the execution tables and the split of duties between the two roles |
| `20261213121804_worker_no_bypassrls.sql` | Removes `BYPASSRLS` from `robotelos_worker`; the worker reads across accounts through its own policies |
| `20261214095158_engine_operation_usage.sql` | Adds a nullable `usage` column to the engine operations for the tokens a model call used |
| `20261216200418_participation_store.sql` | Tables and two roles for the assistant's participation in a phone call; nothing uses them yet |

`robotelos-migrate status` lists the files and their state in your database.

## Next steps

- [Run the gateway](/docs/deploy/run-the-gateway/)
- [Local stack and database commands](/docs/reference/cli/local-stack-and-database/)
