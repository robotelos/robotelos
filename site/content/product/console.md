---
title: "Console"
description: "A browser workspace for accounts, agents, catalogs and settings, with sign-in through your OIDC provider."
weight: 10
tag: "Self-host"
headline: "Run the workspace on infrastructure you control"
mascot: "console"
cta:
  - label: "Quickstart"
    url: "/docs/getting-started/quickstart/"
    primary: true
  - label: "Architecture"
    url: "/docs/concepts/architecture/"
---

The console is the operator surface for the control plane: accounts, members, agent catalogs, releases, and personal profile flows. It uses the same API as the CLI and the MCP server. There is no separate admin API.

## Use it when

- You manage agents and rollouts day to day in a browser.
- Teams need OIDC sign-in against your IdP.
- You want parity with scripted operations from the Control API.

## Where it runs

On your laptop or cluster, against a gateway you operate. There is no required hosted console SKU in the open-source path today.

## What to read next

- [Quickstart](/docs/getting-started/quickstart/): run a gateway and the console locally.
- [Permissions](/docs/reference/permissions/): account roles and what each may do.