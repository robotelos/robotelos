---
title: "Examples"
description: "Runnable examples: the command-line tools, the Client SDK and the Server SDK."
weight: 3
aliases:
  - /docs/examples/
no_list: true
---

These examples run against the code in this repository. Each one starts from nothing and ends with something you can see working.

- [Chat from a terminal](/docs/build/examples/cli/): start the local stack and chat with its mock agent over each transport.
- [Client SDK](/docs/build/examples/client-sdk/): connect, create a conversation, send a message and answer an approval from Go.
- [Server SDK](/docs/build/examples/server-sdk/): write an agent, register it next to the mock agent and serve it over HTTP, WebSocket and gRPC.

Run the client and server examples in two terminals. The server listens on `127.0.0.1:8787` and `127.0.0.1:8788`, and the client connects to them.
