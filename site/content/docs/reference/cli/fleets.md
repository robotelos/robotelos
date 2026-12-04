---
title: "Fleets and runtime pools"
description: "The robotelos commands for platform administrators: create and grant fleets, rotate credentials, and declare shared runtime pools."
weight: 4
---

## Fleets and runtime pools (platform administrators)

| Command | What it does |
|---|---|
| `robotelos fleet create NAME --class nonprod\|prod` | Creates a fleet; prints its credential once |
| `robotelos fleet list` | All fleets: connected or not, last seen, agent version, releases by phase and ready pools |
| `robotelos fleet events FLEET` | Everything one fleet reported, including what concerns the fleet itself (its pools and its connections). Platform administrators only. Shows 50 events; `--page-size`, `--page-token` and `--all` reach the rest, and a footer names the next token. |
| `robotelos fleet rotate-credential FLEET` | Issues a new credential |
| `robotelos fleet grant FLEET ACCOUNT`, `fleet revoke FLEET ACCOUNT` | Which accounts the fleet serves |
| `robotelos pool put FLEET NAME -f pool.yaml` | Declares a shared runtime pool |
| `robotelos pool get FLEET NAME`, `pool list FLEET`, `pool delete FLEET NAME` | Reads or removes pools |

Every RPC of the `Accounts`, `Agents`, `Deployments`, `Promotions` and `Fleets` services has exactly one command; a test fails when one is missing. The RPCs are in the [Control Plane API](/docs/reference/control-plane-api/).

## Next steps

- [Fleets](/docs/concepts/fleets/)
- [Operate fleets](/docs/operate/operate-fleets/)
