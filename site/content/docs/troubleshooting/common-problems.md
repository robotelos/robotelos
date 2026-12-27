---
title: "Troubleshooting"
description: "Fixes for the problems people hit most often when running Robotelos: connections, tokens, the gateway, the database and invitations."
weight: 1
aliases:
  - /docs/guides/troubleshooting/
---

Find your symptom below. Each entry says what usually causes it and what to do.

## The chat client cannot connect

**Likely cause:** the server is not running, or the client points at a different address or transport than the server uses.

**What to do:** start the server first and keep its terminal open. Use the same transport on both sides, and check the address. The defaults are `127.0.0.1:8787` for HTTP and WebSocket, and `127.0.0.1:8788` for gRPC.

## Port already in use

**Likely cause:** another program uses port 8787 or 8788.

**What to do:** start the server on other ports with `-addr` and `-grpc-addr`, and point your client at the new addresses. For example `-addr 127.0.0.1:9787`.

## Token rejected

**Likely cause:** the token is wrong, or it is not in the server's token list.

**What to do:**

- With `robotelos dev up`, the token is in `~/.robotelos/dev/token`, and `robotelos-chat` reads it by itself. The embedded server of `apps/console` accepts the demo tokens `demo-alice` and `demo-bob`.
- With the gateway, the token must be listed in the token file, and it must be at least 8 characters long. Keep the token file out of version control.

## The gateway does not start

**Likely cause:** one or more settings are missing or wrong.

**What to do:** read the message in the terminal. The gateway lists every problem at once, and it exits with code 2. Check that each `ROBOTELOS_GATEWAY_*` variable is set, and that the database address and the two database roles are correct. The full list is in the [gateway configuration reference](/docs/reference/gateway-configuration/).

## A migration shows as "changed"

**Likely cause:** someone edited a migration file that was already applied to the database.

**What to do:** restore the original file. To change the schema, add a new migration file instead. See [Database migrations](/docs/deploy/database-migrations/).

## `robotelos dev` fails to start

**Likely cause:** Docker is not running.

**What to do:** start Docker, then run `robotelos dev up` again. Stop the old instance with `robotelos dev down` if it is still listed as running.

## `robotelos dev up` says that this installation did not create a container or volume

**Likely cause:** the database comes from an earlier version of `robotelos`, which did not record it. Or it belongs to another installation, or the state folder was deleted. `dev up` changes nothing in this case, so your data is safe.

**What to do:** if it is your own database, run `robotelos dev up --adopt-database` once. This needs the state folder (`~/.robotelos/dev`) that the database was made with, because the password is there. `robotelos dev down --volumes` never deletes an adopted volume.

If you do not need the data, remove the container and the volume yourself with the commands in the message. `docker volume rm` deletes the data for good. If the message names another installation, stop and remove the database from there.

If the message says that the volume may be another one than the state records, look at the volume first with `docker volume inspect`. If it is yours, run `robotelos dev up --adopt-database` again for the data database. For the control database, set `volume_created_at` of `control_container` in `~/.robotelos/dev/state.json` to the time in the message. Both keep the data.

## `robotelos dev up` says that a volume is also mounted by another container

**Likely cause:** you renamed the database container, or started another container on the same volume. Two PostgreSQL servers on one volume destroy the data, so `dev up` starts none.

**What to do:** if it is the renamed database container, give it its old name back with the `docker rename` command in the message. Otherwise remove the other container with `docker rm -f`. This keeps the volume and its data.

## `robotelos dev` says that `installation-id` is damaged or does not match

**Likely cause:** files in the state folder (`~/.robotelos/dev`) were edited, or copied from another installation.

**What to do:** the right id is the label `dev.robotelos.installation` of your containers and volumes; `docker volume inspect` shows it. Put it back into the file that is wrong. Do not delete the state folder: it holds the passwords of your databases.

## An agent does not answer

**Likely cause:** in a group, agents answer only when they are mentioned. Or the agent ID does not match a registered agent.

**What to do:** mention the agent in your message. Check that the ID you used when creating the conversation is one the server knows, for example `mock`. See [Groups and participants](/docs/concepts/groups/).

## Someone cannot join my group

**Likely cause:** the invitation was sent, but the person has not accepted it, or they do not have the conversation's ID.

**What to do:** share the conversation's ID with them, and ask them to accept the invitation. Until they join, they can only answer the invitation.

## The client shows an old or incomplete conversation

**Likely cause:** the client was offline for a long time, and its saved position is no longer available on the server.

**What to do:** subscribe again without a saved position. The server then sends a complete snapshot. Good client libraries do this automatically. See [Delivery](/docs/specification/delivery/).

## Still stuck?

Open an issue in the [Robotelos repository](https://github.com/robotelos/robotelos/issues) with what you ran, what you expected, and the message you saw.

## Next steps

- [FAQ](/docs/troubleshooting/faq/)
- [Get help](/docs/troubleshooting/support/)
