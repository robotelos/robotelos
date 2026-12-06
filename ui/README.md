# Robotelos UI

This is the Robotelos web UI, a Next.js application. It routes sign-in, Projects, invitations, members and the
authenticated conversation pages, and the Go Web API is its data boundary.

The UI imports the TypeScript client of the Control API (`../sdk/control-api-ts`), whose `dist/` is built, not
committed. Build it first, then install and start the UI from this directory. After the client changes, build it and
install the UI again, because pnpm keeps a copy of it in `node_modules`.

```powershell
pnpm -C ../sdk/control-api-ts install --frozen-lockfile
pnpm -C ../sdk/control-api-ts build
pnpm install --frozen-lockfile
pnpm dev
```

By default it listens on `http://127.0.0.1:3000`. Next.js Route Handlers proxy
`/api/*` and `/auth/*` to the Go Web API at `http://127.0.0.1:8090`, forwarding
the opaque session cookie server-side. Set `ROBOTELOS_WEB_API_URL` to override
that server-only API origin. The Projects screen uses the generated account
Control API at `/api/v1/accounts` for listing and creation. The dev launcher sets `ROBOTELOS_WEB_ORIGIN` for
CSRF checks; production must set it to the public UI origin. Account mutations
require a same-origin request.
For a parallel
worktree, claim a lane as described below; its UI and API ports are selected
from `.env.dev-ports.local`. Configure the Go API redirect URI to
`http://127.0.0.1:<ROBOTELOS_UI_PORT>/auth/callback` and use the lane's Keycloak
issuer from `ROBOTELOS_KEYCLOAK_ORIGIN`.

Run the account browser journey with:

```powershell
pnpm test:e2e
```

These Playwright tests cover the sign-in entry point, Project creation and
selection, invitation management, and invitation acceptance. They stub API
responses. The opt-in `PLAYWRIGHT_LIVE_BASE_URL` scenario also covers real
Keycloak login, Project creation, and invite acceptance; it passed against the
isolated local PostgreSQL and Keycloak lane.

## Browser tests

One folder per page or feature under `e2e/`: `accounts`, `agents`, `models`, `prompts`, `skills`, `mcp`, `personalities`,
`deployments`, `playground`, `shell` (the frame: top bar) and `install`. A spec tests a page; a shared component is tested through
the page that uses it. `e2e/support` holds what several features share (`stack.ts`, `global-setup.ts`, the stand-in Control API
`control-api-server.mjs` with `stub.ts`, and the helpers of the page objects: `navigation.ts`, `workspace-test-constants.ts`,
the version and editor helpers); a helper of one feature sits beside its specs (`<feature>/support/`), and so does its page
object (`<feature>/support/<name>.po.ts`).

A spec is named by how it runs, and a Playwright project selects its specs by that name, not by the folder:

| File | Project | Needs |
| --- | --- | --- |
| `*.stub.spec.ts` | `stub` | nothing: stubs in the browser (`page.route`) or the stand-in Control API |
| `*.gateway.spec.ts` | `gateway` | the gateway with its mock agent that `scripts/ui-e2e.ps1` starts; skips without it |
| `*.live.spec.ts` | `live` | the whole stack, signed in as a real user (`PLAYWRIGHT_LIVE_BASE_URL`) |
| `*.install.spec.ts` | `install` | the Kubernetes installation (`ROBOTELOS_INSTALL_UI`, `make test-k8s-install`) |

Elements are found by `data-test` (`testIdAttribute` in `playwright.config.ts`). The playground, the MCP delete dialog and its
in-use alert still carry `data-testid`, so the specs for them set `test.use({ testIdAttribute: "data-testid" })`.

```powershell
pnpm exec playwright test --project=stub                        # every test that needs no stack
pnpm exec playwright test e2e/agents --project=stub             # one page, without the stack
scripts/ui-e2e.ps1                                              # everything, against the real stack
scripts/ui-e2e.ps1 --project=live --workers=1                   # the tests that sign in
scripts/ui-e2e.ps1 e2e/models --project=live -g rename          # one page, one test
scripts/ui-e2e.ps1 --project=gateway                            # the playground against the gateway
```

The script starts the containers under their own Compose project, applies the migrations, starts the control
plane, the gateway and the mock MCP server, runs Playwright and removes everything afterwards, also when a test fails
(the logs of the control plane and the gateway are printed then). `e2e/support/global-setup.ts` signs in once through the real
OIDC login. The project that needs the stack:

- `live`: the `*.live.spec.ts` files, against the real API and the database. A test works in an account of its own.
  `accounts/account.live.spec.ts` covers the account journey (sign-in entry, cross origin refusal, Projects, invitations,
  accepting as a second user). A test marked `test.fixme` names the call the API refuses; the state is in
  [web-ui-status.md](../docs/architecture/web-ui-status.md)
  ("UI halves").
  The page tests of the other resources are live specs too (`<page>-crud.live.spec.ts`, `agents/agent-*.live.spec.ts`,
  `agents/section-menu-search.live.spec.ts`, `mcp/mcp-servers*.live.spec.ts`, `mcp/mcp-tools.live.spec.ts`,
  `prompts/prompts-output-contract.live.spec.ts`). They drive the pages through page objects and work in the personal account
  of the signed-in user (`PLAYWRIGHT_WORKSPACE_SLUG`, set by the global setup), not in an account of their own. Most of them
  are `test.fixme` for the same reason: they create what they test through the page, and the page is refused.

`live` exists only when the stack is up, so run the browser tests with `scripts/ui-e2e.ps1`; `pnpm test:e2e` alone
runs only the projects that need no stack (`stub`, and `gateway`, which then skips).

The active account is a setting of the one signed-in user, so run `live` with `--workers=1`.

Settings of the script, all optional:

| Variable | Default | Meaning |
| --- | --- | --- |
| `ROBOTELOS_E2E_PROJECT` | `robotelos-e2e` | the Compose project. Two runs at the same time need two names and two sets of ports: the script removes its project's containers at the end |
| `ROBOTELOS_E2E_POSTGRES_PORT`, `ROBOTELOS_E2E_KEYCLOAK_PORT` | `54339`, `8081` | the containers |
| `ROBOTELOS_E2E_UI_PORT` | `3000` | the Next.js server; one of 3000, 3100 ... 3600 (the redirect addresses of the realm) |
| `ROBOTELOS_E2E_API_PORT`, `ROBOCOP_E2E_PORT`, `ROBOTELOS_E2E_MCP_PORT` | `8090`, `8787`, `3030` | the control plane, the gateway, the mock MCP server (the tests read its port from `E2E_MCP_SERVER_PORT`, which the script sets) |
| `ROBOCOP_E2E_CONFORMANCE` | unset | set to run `lib/robocop/conformance.test.ts` against the gateway before the browser tests |
| `ROBOTELOS_E2E_NO_CONFIGURED_AGENTS` | unset | set for a run of `--project=gateway` alone, so that its test of a page with no agent runs |

## The workspace frame

`app/workspace/[account]/layout.tsx` draws the frame of every workspace page: the sidebar
(`_components/home-sidebar.tsx`, entries in `config/navigation.config.tsx`), the phone's menu, and the bar above the page with
the workspace switcher and the path. The original also decides the entries by capabilities and product mode, shows
notifications, the help drawer, the assistant button, the chat window and the areas' own menus, and reads Supabase for all of
it. Here the user and the accounts come from the Control API (`_lib/server/load-workspace.ts`) and an entry is a page that
exists in this application. Add an entry in `navigation.config.tsx` when its page moves.

## Deployments browser tests

The Deployments pages (board and rollout page) have 29 browser tests in `e2e/deployments/`. They are `*.stub.spec.ts`
specs (project `stub`), without the stack, because the Rollout API is not in this branch yet.
`e2e/deployments/support/stub.ts` answers the `/api` calls of the page in the browser.

```bash
cd ui && pnpm exec playwright test e2e/deployments --project=stub
```

As soon as the branch has the Rollout API, these become a live test, `e2e/deployments/deployments.live.spec.ts`, and the
stub specs go away.

## Agent playground

`/workspace/<account>/chat` is the place to talk to a deployed agent over the conversation protocol (RoboCoP), as the playground
does. The page asks the Control API for a short-lived conversation token
(`POST /api/v1/accounts/{account}/conversation-token`, with the session cookie), then speaks RoboCoP to the gateway through
the UI's own origin: `/robocop/v1/stream` (server sent events) and `/robocop/v1/rpc`. The proxy (`lib/robocop-proxy.ts`) passes only
those two routes, with the bearer token and without the cookie, to `ROBOCOP_GATEWAY_URL` (default `http://127.0.0.1:8787`).

### RoboCoP naming migration

Deploy the updated UI and its route configuration together. Browser clients and
proxies must change the old `/mcop` prefix to `/robocop`. The updated UI does not
serve the old prefix.

| Previous environment variable | Replacement |
| --- | --- |
| `ROBOTELOS_PROTOCOL_URL` | `ROBOCOP_GATEWAY_URL` |
| `ROBOTELOS_E2E_PROTOCOL_PORT` | `ROBOCOP_E2E_PORT` |
| `ROBOTELOS_E2E_CONFORMANCE` | `ROBOCOP_E2E_CONFORMANCE` |
| `ROBOTELOS_E2E_PROTOCOL_JWT_*` | `ROBOCOP_E2E_JWT_*` |

The Helm value `ui.protocolURL` still configures the gateway address. Direct
gateway clients continue to use `/v1/stream`, `/v1/rpc`, and the documented
`Robotelos-Connection` header. The name change preserves wire versions, operation
and capability tokens, discovery fields, public Go import paths, and telemetry
keys. No protocol replay or data migration is needed.

### Browser client

- The client is `lib/robocop` (`RoboCoPClient`): it keeps one view per conversation from snapshots and frames, resumes from the cursor
  after the stream drops, rebuilds after a gap, and answers a choice against the version it saw. A widget (`a2ui`) is drawn
  from the surface the server sent; a button does only what an answer to an obligation does.
- The agents offered are those that are deployed (a rollout in at least one environment). A development stack whose control plane
  serves no agents yet can set `NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS='[{"id":"mock","name":"Mock agent"}]'`; the page says so.
- The list of earlier conversations is kept in this browser (the protocol has no list); the open conversation is in the address
  (`?c=`), so a reload comes back to it.

Tests: `pnpm test` runs the unit tests. The contract test of the client (`lib/robocop/conformance.test.ts`) and the `gateway`
project (the page with a stand-in Control API, `e2e/playground/playground.gateway.spec.ts`) need the gateway with the mock agent, which needs PostgreSQL: they run against
the stack of `scripts/ui-e2e.ps1` and skip, saying so, without it. The in-memory server they used to build
(`protocol/cmd/robotelos-protocol-server`) was removed with ADR 0011.

```powershell
$env:ROBOCOP_E2E_CONFORMANCE = '1'; scripts/ui-e2e.ps1 --project=gateway   # the contract test, then the gateway project
```

`e2e/playground/playground.live.spec.ts` runs the page against the real stack: the control plane issues the conversation token and the
gateway, started on the same secret, issuer and audience, accepts it.
