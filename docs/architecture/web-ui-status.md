<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Web UI: where it stands and what is next

> Status: PLAN | 2026-12-02 | Status note written 2026-11-19 with entries to 2026-11-24; the current-work pointer of the web UI. Slices built after it have their own documents (channels, personas and mock users, the removal of the starter kit, `ui-independence.md`). The open tasks at the end were checked against `ui/`, `runtime/` and `db/` on 2026-12-02; the rest was not re-checked.

Written on 2026-11-19 so that the next session can continue without the conversation that led here. The plan and
the owner's decisions are in [web-slices-on-control-plane.md](web-slices-on-control-plane.md); each slice has its own document
([models](models-slice.md), [prompts](prompts-slice.md), [skills](skills-slice.md), [MCP servers](mcp-servers-slice.md),
[agents](agents-slice.md)). The rules of work: design first; test first and see it red; integration tests on the real
database, never a mocked browser or API; one lock; permissions are enforced in the database, never in Go alone; secrets
stay out of browser bundles; explicit-path commits, never `git add -A`; no force-push; no binary commits; no coverage
exclusion without the owner's yes. The general rules are in `AGENTS.md`.

## In `main` now

- Go side of Models, Prompts, Skills, MCP servers (server versions, bindings per environment, tools) and the agents
  authoring on the control plane, one Control API for UI, MCP and CLI (#44, fix #51).
- Credentials are references to secrets; the value goes only through the secret intake (`secretintake`, one-time links).
- One lock everywhere (`expected_version` of 1 or more, or `force`; `ABORTED` with `VERSION_CONFLICT`).
- One list convention (AIP-158, AIP-132) and one body shape (`body: "*"`), guarded by `internal/architecture/api_style_test.go`.
- The coverage gate counts the integration tests (`make coverage` runs with `-tags=integration`; needs Docker).
- The UI foundation under `ui/` (#50). The pages still speak the old authoring format.

## What is not verified, and why

- The repository's CI does not run (all checks fail within seconds); everything was verified locally with `make check`,
  `make test-race-control` and `make test-integration`. `main` was red after #44 (models migration shape) and was fixed in #51.
- On a loaded machine the PostgreSQL containers sometimes do not start in time (`mapped port: check target`): rerun the
  package alone before suspecting the code.
- Not run: kind and Kubernetes end to end, load and soak in CI. The browser tests (`ui/e2e/**/*.live.spec.ts`) run against the new APIs
  (`scripts/ui-e2e.ps1 --project=live --workers=1`, 2026-11-24, after the UI halves of Models, Prompts, Skills and MCP servers): those four areas have no `test.fixme` left. The full suite was not re-measured after the tests were changed to follow the slice documents (a rename, a description, a title or a key rotation is no version). Re-run on 2026-11-24 with `--workers=1`: the specs `models.live`, `prompts-crud`, `mcp.live`, `agents-crud` and the changed tests of `skills-crud` and `agents.live` (Personalities) pass. Before, 38 passed and 67 were `test.fixme` because the pages still speak
  the old authoring format (step 2 below); each names the call the API refuses. The tests of the earlier Playwright project of the earlier version are live specs now: 31 were kept, 2 pass and 29 are among the 67 (they create what they test through the page).

The steps below that are still open are listed as tasks in "Open tasks" at the end of this document.

## Next, in this order

1. **Step 6b, deployments.** A deployment pins the binding version of each MCP server it uses in its environment (the
   release carries no address and no credential); a bulk command "roll out again every agent that uses server X in
   environment E"; the agent version already pins a server version and tool names (6a). Personal agents: the owner may
   deploy one and only the owner may call it, checked from the token claim (route rule of the rollouts, to be proven in
   the engine). Delete of an agent needs `agents.update` (drop `agents.delete`) and is refused while a deployment pins it
   (revoking needs `deployments.manage`). A binding delete is guarded by deployment pins.
2. **UI halves**. Done (2026-11-24) for Models, Prompts, Skills and MCP servers: the clients send `{spec}`, the version of the page (`expectedVersion`, or `force` after a shown conflict), page by token and, for MCP, an `initialBinding` with the address, health and credential on the binding; the credential goes to the intake. The live tests of these four follow the slice documents (a rename, a description or a title is no version). Original text of the step, one per resource, against the new APIs: Models, Prompts, Skills, MCP servers, then Agents (new pages against
   the Platform API). What the pages must change is in `multi-surface-operations.md` and the plan: create and update send
   `{"spec": ...}`; changes send `expectedVersion` (1 or more) or `force`; lists use `nextPageToken` and `totalSize`;
   tables page, sort (`orderBy`) and search (`query`) on the server; MCP server create needs an `initialBinding`
   (an environment or `all`); the server no longer has `url` or credential fields (they belong to bindings).
   `scripts/ui-e2e.ps1` must start the control plane role with the Platform API and the settings
   `ROBOTELOS_WEB_SECRET_STORE_DIR`, `ROBOTELOS_WEB_PUBLIC_URL`, `ROBOTELOS_MCP_EGRESS_ALLOW`, `ROBOTELOS_API_PAGE_TOKEN_KEYS`.

   **Agents: done on `fix/ui-agents-api` (2026-11-24), not yet in `main`.** The pages speak the Platform API (record, draft
   with its revision, versions and releases; what they do with it is in [agents-slice.md](agents-slice.md), "The pages"). No test
   of `ui/e2e/agents` is `test.fixme` any more. Of its 35 live tests, run one by one against the stack, 22 pass and 13 fail (one of the 13, the rename test, was
   changed to follow the documents and passes now; 12 are left), none of them for the agents client:
   - 6 wait for the other pages (Models, Prompts, Skills, MCP servers, Personalities), whose clients are moved on another
     branch: the five "... that an agent pins cannot be deleted" tests delete through those pages, which send no
     `expectedVersion`, and the Personalities test creates through `createApiPrompt`, which sends no `{"spec": ...}`.
   - 6 expect something this application does not have or the API decides otherwise; they are left failing for the owner to
     decide: a section menu with search on the Settings page (`section-menu-search` AC1, AC3); a page Release > Routing of an
     agent (AC6); a Channels tab with voice switches on Settings > Runtime (two tests of `agent-form-behaviors`; the page
     stores voice settings as a JSON object, which `agents.live` asserts); the sentence "Personal agents can use your personal
     MCP connections ..." on the tools page (there are no personal MCP connections; the copy itself is made and opened).
   The specs of `agents.live` and `agent-form-behaviors` run in serial mode: in a run of the whole file the first failing
   test stops the ones after it, which are then reported as "did not run".
3. **Accounts.** Integration tests of `controlplane/accounts/invitations.go` (the package is below the 50 % floor and
   still excluded because of that). The members pages exist under `ui/app/workspace/[account]/members`; the Playwright
   tests `invitations`, `team-accounts` and `account` are written for them when they are not yet in `ui/e2e/`.
4. **Only `ui/`.** Done (checked 2026-12-02): `ui/` is the only web application; `apps/web` and `ui/app/legacy-routes.tsx`
   are gone, the sign-in page runs on the control plane's OIDC login, and the Agents, conversation and chat pages exist.
5. **Models per environment.** A model gets the same credential binding per environment as an MCP server (API keys differ
   between dev and prod); today a model has one secret reference.

## Open questions for the owner (defaults stand until answered)

- Do the environment approvals apply to a deployment of a personal agent? Default: yes, so nobody bypasses the policy by
  creating a personal agent.
- Agents: one name space for team and personal (decided); scope never changes, a copy is the way; duplicate copies the
  draft; the personality is not checked to be of the type `personality` (could be added).
- Lists: tokens lead forward only; `ListDeployments`, `ListPromotions` and the rollout revisions have `page_size` but no
  token; with more than one replica `ROBOTELOS_API_PAGE_TOKEN_KEYS` must be set.
- Sync, health and test call take `dev` when the environment is empty (only creating a binding requires one).
- Raising the coverage floors of gateway, migrate, dataplane, server and devstack (measured without integration tests).

## Open tasks

Checked on 2026-12-02 against the code. Done and removed from the list: the UI halves of Models, Prompts, Skills, MCP
servers and Agents, the sign-in page, the removal of `apps/web`, the pinning of binding versions by a deployment
(`db/control/migrations/20261118380000_deployment_connections.sql`), `DeleteAgent` under `agents.update`
(`20261119130000_agents_delete_with_update.sql`) and the owner-only rule of a personal deployment
(`20261119170000_rollout_allowed_subject.sql`, `AllowedSubject` in `runtime/internal/controlplane/deploy`). Work one task
at a time; each follows the rules in `AGENTS.md` (test first and see it red, real PostgreSQL, one lock, no coverage
exclusion without the owner's yes, design questions to the owner).

1. **Bulk redeploy (rest of step 6b).** No RPC exists that, for an MCP server and an environment, creates a new rollout
   for every agent whose deployed version uses the server (searched for `Redeploy` in `api/proto` and `runtime`: no hit).
   Build it with `body: "*"`, the strategy of the current deployment, the permission `agents.deploy` and no skipped
   approval of the environment's policy; add the MCP tool and the CLI command (parity tests). Test: change the address of
   a binding; the deployed environment keeps the old address until the agent is rolled out again. A missing binding in the
   environment makes a deploy fail with `FAILED_PRECONDITION` naming the environment and the server (not re-checked).
   Update `mcp-servers-slice.md`. Ask the owner before changing the fleet protocol (`fleet/`, `fleetlink/`).
2. **Personal agents: prove the subject rule.** Prove with a test that the data plane refuses a call from another subject
   than `allowed_subject`. If the engine does not enforce it, stop and report; do not claim the agent is private. The
   environment's approvals apply to a personal agent (default, to be confirmed by the owner); deployments and status of a
   personal agent are visible to the owner only (row level security). Not checked on 2026-12-02.
3. **Accounts tests.** `runtime/internal/controlplane/accounts` is still excluded in `.testcoverage.yml`. Write integration
   tests for invitations and members (create, accept, expire, refuse a second use, roles, other account, cancelled
   context, concurrent accept), see them red where a mutation removes a guard, then remove the exclusion (a removal is
   allowed) and run `make check`. The Playwright tests of item 3 above belong here.
4. **Models per environment.** A binding per model and environment, `all` as the default, versions, one lock, a
   deployment pins the binding version, the secret reference per binding, the intake kind, MCP tools, CLI, parity tests,
   UI. Copy the pattern of `mcp-servers-slice.md`. Ask the owner first: it changes the model's contract. No model binding
   exists in `db` or `api/proto` (searched 2026-12-02).
5. **Later, no task yet.** A job that turns an old `PENDING` MCP call into `UNKNOWN` after a crash and the clean-up of
   expired one-time credential links; the engine reads `tools[].server` of the release and resolves `secret://`
   references; tokens that lead backwards and a page token for deployments, promotions and rollout revisions; raising the
   coverage floors of gateway, migrate, dataplane, server and devstack, only with the owner's yes.

## Known gaps

- The engine does not read `tools[].server` of a release yet, and how it resolves `secret://` references is open.
- No job turns an old `PENDING` MCP call into `UNKNOWN` after a crash; one-time credential links are not cleaned up.
- A history of the branch that went into `main` as a squash held a 38 MB binary; it is not in `main`.
