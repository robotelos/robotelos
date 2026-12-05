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
| `robotelos usage allowance show ACCOUNT` | The monthly credits set for an account, its version and whether it is suspended |
| `robotelos usage allowance set ACCOUNT --credits N [--based-on-version V]` | Sets the credits per month. Without `--based-on-version` it creates the allowance; later calls name the version they read, or fail. An increase adds the difference; a decrease ends the grants and issues the new amount, so the balance is the new amount less what this period has used. Repeating a call that failed unclearly does not grant twice. |
| `robotelos usage allowance suspend ACCOUNT (--reason TEXT \| --lift)` | Suspends the allowance with a reason, or lifts the suspension. A suspension is not the same as using up the credits. |
| `robotelos plan list` | Every version of every plan, archived ones included. Platform administrators only. |
| `robotelos plan show KEY [--version N]` | One version of a plan, or the latest |
| `robotelos plan create KEY --name TEXT --currency CODE [--base-fee N] [--included-credits N] [--credit-price N]` | Creates version 1 as a draft. There is no default currency, and it cannot change later. |
| `robotelos plan update KEY [--name TEXT] [--base-fee N] [--included-credits N] [--credit-price N]` | Changes the draft. Only the flags you give change; the command reads the draft first and sends the version it read, so a change made meanwhile is refused. |
| `robotelos plan publish KEY --version N`, `plan archive KEY --version N` | Publishes a draft (the version it follows is archived), or stops new subscriptions to a published version |
| `robotelos plan new-version KEY` | Creates the next draft from the latest version; refused while a draft is open. A published version is never edited. |

Every RPC of the `Accounts`, `Agents`, `Deployments`, `Promotions` and `Fleets` services has exactly one command; a test fails when one is missing. The RPCs are in the [Control Plane API](/docs/reference/control-plane-api/).

## Next steps

- [Fleets](/docs/concepts/fleets/)
- [Operate fleets](/docs/operate/operate-fleets/)
