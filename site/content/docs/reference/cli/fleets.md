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
| `robotelos usage budget list ACCOUNT` | The budgets of the members of a workspace for members, with what each has used this period in every kind of use (test runs count too). A workspace for customers has none. Needs `usage.read`. |
| `robotelos usage budget set ACCOUNT MEMBER --credits N [--based-on-version V]` | Sets what a member may use per period. Without `--based-on-version` it creates the budget; later calls name the version they read, or fail. Zero is a budget of zero. Needs `usage.manage` (owners). |
| `robotelos usage budget clear ACCOUNT MEMBER` | Removes a member's budget. Clearing one that is not there succeeds. Needs `usage.manage` (owners). |
| `robotelos usage allowance show ACCOUNT` | The monthly credits set for an account, its version and whether it is suspended |
| `robotelos usage allowance set ACCOUNT --credits N [--based-on-version V]` | Sets the credits per month. Without `--based-on-version` it creates the allowance; later calls name the version they read, or fail. An increase adds the difference; a decrease ends the grants and issues the new amount, so the balance is the new amount less what this period has used. Repeating a call that failed unclearly does not grant twice. |
| `robotelos usage allowance suspend ACCOUNT (--reason TEXT \| --lift)` | Suspends the allowance with a reason, or lifts the suspension. A suspension is not the same as using up the credits. |
| `robotelos plan list` | Every version of every plan, archived ones included. Platform administrators only. |
| `robotelos plan show KEY [--version N]` | One version of a plan, or the latest |
| `robotelos plan create KEY --name TEXT --currency CODE [--base-fee N] [--included-credits N] [--credit-price N]` | Creates version 1 as a draft. There is no default currency, and it cannot change later. |
| `robotelos plan update KEY [--name TEXT] [--base-fee N] [--included-credits N] [--credit-price N]` | Changes the draft. Only the flags you give change; the command reads the draft first and sends the version it read, so a change made meanwhile is refused. |
| `robotelos plan publish KEY --version N`, `plan archive KEY --version N` | Publishes a draft (the version it follows is archived), or stops new subscriptions to a published version |
| `robotelos plan new-version KEY` | Creates the next draft from the latest version; refused while a draft is open. A published version is never edited. |
| `robotelos billing subscribe ACCOUNT PLAN --version N` | Puts an account without a plan on an active plan version. The allowance set outside a plan is replaced by the plan's credits. Needs `billing.manage` (owners). |
| `robotelos billing change ACCOUNT PLAN --version N --when now\|period-end --based-on SUBSCRIPTION` | Moves the account to another active plan version, now or at the end of the period. `--based-on` is the subscription id `get billing` showed; the change is refused when it moved since. A plan in another currency is refused. Needs `billing.manage` (owners). |
| `robotelos billing cancel ACCOUNT --when now\|period-end --based-on SUBSCRIPTION` | Ends the plan now or at the end of the period; refused while a change is scheduled. Needs `billing.manage` (owners). |
| `robotelos billing focus ACCOUNT --period YYYY-MM [--out file.csv]` | The cost file of one billing month in the FOCUS 1.4 format (CSV), one row per line of every billed invoice of the month; the preview, drafts and void invoices are not in it. Writes to standard output, or to the file. Needs `billing.read`. |

Every RPC of the `Accounts`, `Agents`, `Deployments`, `Promotions` and `Fleets` services has exactly one command; a test fails when one is missing. The RPCs are in the [Control Plane API](/docs/reference/control-plane-api/).

## Next steps

- [Fleets](/docs/concepts/fleets/)
- [Operate fleets](/docs/operate/operate-fleets/)
