<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Channels slice

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Channels` (`channels.proto`), package `runtime/internal/controlplane/channels`, table `workspace_channels`. The body was not re-checked claim by claim.

Workspace channels are the per-account catalog of channel keys (`app`, `web`, `phone`, `ivr`, ...) that skills and
conversations name. The `workspace_channels` table and the Workspace → Channels page run on the
Control API.

## What it is

- **Table** `workspace_channels` (migration `20261123150000_workspace_channels.sql`): `channel_key` (lowercase letters,
  digits and underscores, at most 63 characters, unique per account, never changed after create), `display_name`,
  `description`, `sort_order`, `enabled`, `version`. Forced row level security: every role of the account reads,
  `channels.manage` (owners and maintainers) writes. The four defaults (`app`, `web`, `phone`, `ivr`) are inserted by a
  trigger on new accounts and were backfilled for existing ones.
- **API** `Channels` (`channels.proto`): list (search, `enabled` filter, paging, order by `sort_order` by default), get,
  create, update (display fields only, `expected_version` or `force`), delete (same lock). Audited and written to the
  outbox. The same operations are in the `robotelos channel` commands and the MCP `*_channel` tools.
- **UI** `ui/app/workspace/[account]/channels`: the page, table and dialog; Settings → Workspace →
  Channels. Playwright: `ui/e2e/channels` (no earlier browser tests exist for this page).

## Decisions of the owner

- **Skills use only the enabled channels.** The skill editor lists the enabled workspace channels of the account (as the
  editor does), and the Skills API refuses a new skill version that names a channel the account has not configured
  or has switched off (`checkChannels` in `skills.go`), so the CLI and MCP follow the same rule. The check runs when a
  version is stored: versions that exist stay readable after their channel is switched off, and a change that stores no
  version (a new description, say) is not refused. An empty list still means `web`, which is checked like any other.
- **Prompt versions keep their free-text `channels`.** They are not checked against the catalog; that is a separate change.
- **Defaults by trigger plus backfill**, as in the earlier version schema.
- The earlier version `metadata` column is dropped: nothing reads or writes it.

## Environments are not part of this

The environments (`dev`, `stg`, `prod`) are a fixed set of the control plane. Only two things are set on them: whether the
optional staging environment is on, and the promotion policy into `stg` and `prod` (`environments.manage`), both through
the `Deployments` service. The Environments page, which creates and edits environments, does not fit that.
