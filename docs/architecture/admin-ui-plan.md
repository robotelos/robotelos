<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Platform admin UI

> Status: PLAN | 2026-11-25 | Executed in part: the rows marked "Done" in its route table (service `PlatformAdmin` exists in `admin.proto`). The other rows were not checked.

## Scope and rules

The platform administration routes live in `ui/app/admin`, each with its
Playwright tests, and read and write through Go Control API services. The
Next.js app has no service-role or direct database access. Every admin
operation is authorized and audited in Go; hiding a route or button is not an
access control boundary.

The admin tree is protected by its `AdminGuard` and audits admin actions.
The Go boundary is the platform-admin identity configured for the Control
Plane, as used by `Fleets` and `AccountFleets`. Use the existing platform API
conventions. Keep platform-global data separate from account-scoped resources.

## Route inventory

`ui/app/admin` has `accounts`, `mcp-oauth-clients` and `voice-catalog` and the
admin home (checked 2026-12-02). The other eight routes of the table are the
backlog: `agent-registries`, `api-gateway-issuers`, `breaker-limits`,
`integrations/discord`, `integrations/gitlab`, `marketplace/offerings`,
`platform-agents` and `pricing`.

| Route | Main data/operation | Go support found | Note |
|---|---|---|---|
| `/admin` | Admin home | `PlatformAdmin` service: `GetAdminStatus` and `GetAdminDashboard` | Done: the page, `AdminGuard` and dashboard; the Paying Customers and Trials cards are left out because Go has no subscriptions |
| `/admin/accounts`, `/admin/accounts/[id]` | Platform accounts, grants, breaker overrides, registry bindings | `ListPlatformAccounts` and `GetPlatformAccount` (list, search, type filter, members); `CreatePlatformTeamAccount` and `CreatePlatformAccountInvitation` (the link is shown once, nothing is emailed); `UpdatePlatformAccountMemberRole`; `DeletePlatformAccount`, only for a team that owns nothing (versions are immutable and many keys restrict a delete, so an account that owns resources is refused with a list of what it owns; a full purge is not built) | Built: the accounts table and account page. Left out: identity actions (identity provider), service accounts, and the plan, breaker and registry cards (no Go model) |
| `/admin/agent-registries` | Registry configuration and account bindings | None identified | Needs platform-admin API and audit |
| `/admin/api-gateway-issuers` | Gateway issuers and inbound A2A authentication | None identified | Needs platform-admin API and audit |
| `/admin/breaker-limits` | Plan thresholds | None identified | Needs platform-admin API and schema |
| `/admin/integrations/discord`, `/admin/integrations/gitlab` | Integration credentials/configuration | None identified | Requires a Go-owned secret/config boundary |
| `/admin/marketplace/offerings` | Platform offerings | None identified | Requires platform catalog/API |
| `/admin/mcp-oauth-clients` | OAuth client registry and observed access | Keycloak (the authorization server) | Built: list, trust (adds `mcp:write`), block (disable), reset, delete through the Keycloak admin API; the auto-trust loopback toggle and the registered-on date are not carried over, Keycloak has neither. See `mcp-clients.md` |
| `/admin/platform-agents` | Provided agents and platform-owned releases | Tenant `Agents` API exists; platform ownership operations are not exposed | Do not treat a tenant agent as a platform agent |
| `/admin/pricing` | Pricing catalog | None identified | Needs platform catalog/API |
| `/admin/voice-catalog` | Provider-synced voices and human curation | Agent versions can store `voiceSettings`; catalog API is absent | First admin slice; it is also required by the Agent Runtime voice picker |

`Fleets` and `AccountFleets` already have platform-admin Go services, but the
admin routes above contain no fleet page. Keep their UI/API work separate from
the routes above unless the navigation adds one.

## Milestones

1. **Admin boundary.** Expose a server-rendered/admin API check that uses the
   configured Go platform-admin identity. Verify a non-admin is refused by the
   API and cannot read or mutate platform data. The admin shell and
   navigation sit in `ui/app/admin`.
2. **Voice catalog.** The `voice_catalog` schema: a
   global catalog, provider/voice uniqueness, BCP-47 language tags, curated and
   available flags, sync timestamps, and no hard deletion of voices that may
   be referenced by agent versions. Add platform-admin list/curation/sync
   operations and an authenticated selectable-voice read for workspace agent
   editing. Audit curation and sync outcomes. Preserve the rule that sync never
   changes curation; a failed or partial provider listing must not withdraw
   voices.
3. **Voice UI.** `/admin/voice-catalog` with its empty-catalog Playwright
   cases, calling the Go API. The per-language Agent Runtime editor with its
   Playwright cases saves through the existing agent draft revision lock.
   Clearly disclose that Go currently stores voice settings in the agent
   version but does not apply them in the conversation runtime.
4. **Remaining admin surfaces.** Build the other routes one vertical slice at
   a time after their Go storage and API contracts are defined. Start with a
   route whose data and permissions already exist; add the API and schema first
   for routes with no Go support. Each page ships with its tests.

## Acceptance criteria for the first slice

- The admin route and every write are refused for non-platform-admin callers;
  the Go service records curation and sync audit events.
- The control database stores global voice catalog rows with explicit access
  policies, stable provider keys and no destructive removal of previously
  referenced voices.
- Provider synchronization is server-side. A complete listing may mark
  missing voices unavailable; a partial listing and any failed sync leave
  availability unchanged. Sync does not approve or revoke voices.
- Workspace readers see only curated and available voices through an
  account-authorized API call.
- The admin catalog and Agent Runtime Playwright flows run against the
  real local stack. Empty catalog behavior, voice curation, language filtering,
  draft version locking and an unauthorized admin request have coverage.

## Current status

- Admin boundary and home (milestone 1): the `PlatformAdmin` service answers whether the caller is a platform administrator
  and the account counts of the home page (a definer function only the control login may run). The copied `AdminGuard`
  answers 404 in place for anyone else, on the home and on the voice catalog; the dashboard shows Users and Team
  Accounts. Playwright: a user who is not an administrator gets 404; the administrator sees the dashboard. The
  `admin.spec.ts` journeys for accounts (ban, reactivate, delete, create a team, invite) belong to the accounts page.

- Inventory completed against the Go
  `platformapi`, protobuf, control-plane packages and migrations.
- Added the platform-global `voice_catalog` schema, RLS policies, API service,
  generated protobuf/gateway handlers, admin checks, audit events, provider
  sync and authenticated selectable-voice read.
- The admin sidebar, catalog page/manager and per-language Runtime
  editor are in `ui/`; their data operations use the Go Control API. Runtime
  voice settings continue to be saved in the existing locked agent draft and
  are not yet applied by the conversation runtime.
- The admin empty-catalog Playwright spec and the per-language voice spec run
  against Go's generated agent and settings route.
- Go package tests pass. The integration service tests are written, but the
  Testcontainers runner fails on this Windows Docker setup (`rootless Docker is
  not supported on Windows`). The local stack applied the migration, but the
  browser run stopped during sign-in because the existing Radix Dialog/Focus
  Scope dependency mismatch prevents the UI from rendering.
- The remaining admin routes still need Go-owned storage/API slices. The
  route inventory above is their backlog; the voice catalog slice does not
  build them.

