---
title: "robotelos-chat and gateway"
description: "The terminal chat client and the standalone gateway: flags, defaults and exit codes."
weight: 5
---

## robotelos-chat

A terminal client that opens a conversation with an agent and prints what happens.

| Flag | Default | Meaning |
|---|---|---|
| `--transport` | `sse` | `sse`, `ws` or `grpc` |
| `--url` | per transport | Server address. Defaults: `http://127.0.0.1:8787` for SSE, `ws://127.0.0.1:8787/v1/ws` for WebSocket, `127.0.0.1:8788` for gRPC |
| `--agent` | `mock` | Agent to talk to |

The bearer token is not a flag, because a token on the command line shows up in the process list. The client reads it from `ROBOTELOS_TOKEN`, then from `~/.robotelos/dev/token`, which `robotelos dev up` writes:

```bash
export ROBOTELOS_TOKEN=...
robotelos-chat --transport ws
```

Type a message and the agent answers. A message that starts with `run ` makes the mock agent ask for approval before it runs the command. Ctrl-D ends the chat.

It exits with code 0 when its input ends, with code 2 for a usage mistake (an unknown flag or transport, or no token), and with code 1 if the conversation fails.

## gateway

The gateway runs the conversation protocol on PostgreSQL. It takes no flags; it reads its settings from `ROBOTELOS_GATEWAY_*` variables. The list is in the [gateway configuration reference](/docs/reference/gateway-configuration/). It writes its log as JSON. It exits with code 2 when the configuration is wrong, and with code 1 if it stops with an error.

## Next steps

- [Chat from a terminal](/docs/getting-started/chat-from-a-terminal/)
- [Gateway configuration](/docs/reference/gateway-configuration/)
