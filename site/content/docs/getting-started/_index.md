---
title: "Getting started"
description: "A guided path for new users: understand Robotelos, run it with the robotelos command-line tool, build something, and learn the model."
weight: 2
aliases:
  - /docs/get-started/
no_list: true
---

New to Robotelos? Follow these four steps. Each takes a few minutes, and each builds on the one before.

## 1. Understand what Robotelos is

Read [What is Robotelos?](/docs/overview/what-is-robotelos/) for the short version, then [Why Robotelos](/docs/overview/why-robotelos/) for the problem it solves. Check [Requirements and support](/docs/getting-started/requirements/) so you know what your machine needs.

## 2. Run it with the `robotelos` tool

The [Quickstart](/docs/getting-started/quickstart/) walks you through the command-line tool. You check your machine, start a complete local instance with one command, and chat with an agent from a second terminal. It takes about five minutes if you have Docker.

The commands you will use most:

```bash
./robotelos dev doctor        # check your machine
./robotelos dev up            # start a local instance
./robotelos-chat              # chat with it
./robotelos dev down          # stop the database when you are done
```

Every command is described in the [Command-line tools reference](/docs/reference/cli/).

## 3. Create your own agent

[Create your first agent](/docs/getting-started/create-your-first-agent/) shows the three ways to do it: in the web console, on the command line with `robotelos apply -f`, or by asking Claude through the Robotelos MCP server. You do not write a program to create an agent. Then [ship it to production](/docs/operate/ship-an-agent/).

## 4. Learn the model

Read the [Concepts](/docs/concepts/) in the order they are listed there. Start with [Architecture](/docs/concepts/architecture/), then [Conversations](/docs/concepts/conversations/). When you need exact rules, use the [Specification](/docs/specification/). Before you share an instance with other people, work through the [Production notes](/docs/getting-started/production-notes/).
