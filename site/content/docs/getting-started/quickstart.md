---
title: "Quickstart"
description: "Run Robotelos on your machine with the robotelos command-line tool, and chat with an agent in about five minutes."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

This guide gets a complete Robotelos instance running on your machine and shows you how to talk to it. You need Docker, and Go 1.27 to build from source. To skip the build, see [Install from published artifacts](/docs/getting-started/install/). When you have talked to the built-in agent, [create your own](/docs/getting-started/create-your-first-agent/): in the console, with `robotelos apply -f`, or by asking Claude.

## Step 1: Get the tools

Clone the repository and build the two command-line programs:

```bash
git clone https://github.com/robotelos/robotelos.git robotelos
cd robotelos
go build -o robotelos ./cmd/robotelos
go build -o robotelos-chat ./cmd/robotelos-chat
```

On Windows, the files are called `robotelos.exe` and `robotelos-chat.exe`, and you run them as `.\robotelos.exe`.

## Step 2: Check your machine

```bash
./robotelos dev doctor
```

The command checks Docker, the configuration folder and the ports Robotelos uses. It lists every problem at once. If something fails, fix it and run the command again.

## Step 3: Start the instance

```bash
./robotelos dev up
```

This starts a PostgreSQL database in Docker, applies the database setup, and starts the gateway with a built-in mock agent. It also starts sign-in: the control plane with its own database and a Keycloak container with one user, `dev`. Its password is in `~/.robotelos/dev/credentials/dev-user-password`; the command prints that path, never the password, and the command to sign in from the CLI. The `dev` user administers the platform. Keycloak is made again at each start, so sign in again after a restart. If you only want to chat, add `--no-control-plane`. Leave this terminal open. The gateway is listening on:

- `127.0.0.1:8787` for HTTP and WebSocket
- `127.0.0.1:8788` for gRPC

The command also saves a connection called `dev` and makes it the current one. Check it in a second terminal:

```bash
./robotelos context list
```

The line marked `*` is the current instance.

## Step 4: Chat with the agent

In the second terminal, connect with the development token that `dev up` saved:

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

The client reads that token from `~/.robotelos/dev/token` by itself. To use another token, set it first: `export ROBOTELOS_TOKEN=...` (PowerShell: `$env:ROBOTELOS_TOKEN = '...'`).

Type a message and the mock agent answers. Now type:

```text
run ls -la
```

The agent asks for your approval before it runs the command.

## Step 5: Stop, and clean up

Press Ctrl-C in the first terminal to stop the gateway and the control plane. The PostgreSQL containers and the Keycloak container keep running, and the databases keep their data, so the next `dev up` is quick. To remove these containers:

```bash
./robotelos dev down
```

Add `--volumes` to also delete the data.

## Next steps

{{< gopher pose="celebrate" >}}

- [Create your first agent](/docs/getting-started/create-your-first-agent/) in the console, on the command line or with Claude.
- Ship it to production with [Ship an agent](/docs/operate/ship-an-agent/).
- See every command in the [Command-line tools reference](/docs/reference/cli/).
- Stuck? See [Troubleshooting](/docs/troubleshooting/common-problems/).
