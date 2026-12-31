---
title: "Quickstart"
description: "Explore Robotelos in your browser or try your first chat with a demo agent on your computer."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

You need Docker running. The built-in demo chat works without an account or an AI API key.

## 1. Install Robotelos

On Linux and macOS, install [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/) so the installer can verify the published packages. The installer puts the CLI, local server and chat program in the same folder.

```bash
curl -fsSLo install-robotelos.sh https://raw.githubusercontent.com/robotelos/robotelos/main/scripts/install.sh &&
sh install-robotelos.sh --snapshot
```

The installer shows how to add the install folder to `PATH` if needed. On Windows, follow the [published downloads guide](/docs/getting-started/install/#part-a-run-the-binaries-on-windows) and run the `.exe` files.

## 2. Start the local environment

```bash
robotelos dev up
```

The first start can take a few minutes. Wait until you see `Try it:` and leave this terminal open.

Robotelos starts a server for conversations, the built-in demo agent, and local databases. It also starts sign-in and the management API so you can work with projects, models and agents from the CLI. The terminal prints the local addresses and sign-in instructions. Run `robotelos dev status` to see which services are running.

## 3. Say hello

Open a second terminal and run this command.

```bash
robotelos-chat
```

Type `Hello` and press Enter. Look for the reply `You said: Hello`. If the chat can’t connect yet, wait a moment and start it again.

## 4. Stop when you're done

Press Ctrl+C in both terminals. Then run this to stop the local services and keep your data for next time.

```bash
robotelos dev down
```

## Next steps

- [Create your first agent](/docs/getting-started/create-your-first-agent/) for a task of your own. The guide shows how to add a model and write the agent’s instructions.
- [Explore the console in your browser](/tour/#tour-console) without installing anything.
- [Check the setup requirements](/docs/getting-started/requirements/) or [get help if something goes wrong](/docs/troubleshooting/common-problems/).
