# Shared Control API across Next.js, CLI, and MCP

> Status: TARGET | 2026-11-25 | Decision, amended 2026-11-16, together with ADR 0012. Built: parts; verified by existence: the Control API services under `api/proto/robotelos/controlplane/v1`, the CLI `cmd/robotelos`, the MCP server `cmd/robotelos-mcp-server`. The migration plan part was not checked.

Status: **architecture decision and migration plan**, amended 2026-11-16.

## Decision

Robotelos owns one product operation and exposes it through a protobuf-first Go
Control API. The gRPC service is implemented once; `grpc-gateway` generates the
REST/JSON transport from the service's HTTP annotations. Next.js uses
resource-oriented REST operations for its server components/actions. The Go
CLI uses the native gRPC API. MCP uses the same Control API contract and
authorization path; deployed adapters call the API rather than bypassing it
through a production-only in-process path.

Next.js owns web-specific behavior: routes, layouts, rendering, form state,
page composition, browser cookies/CSRF, and navigation. It may combine multiple
resource calls to render a page, but those are web presentation concerns, not
Go endpoint shapes. Go does not expose `/dashboard-page`, `/settings-page`, or
`/chat-page/send` APIs. Tenant resources require an explicit account parent,
for example `GET /api/v1/accounts/{account_id}/agents`,
`GET /api/v1/accounts/{account_id}/agents/{agent_id}`,
`GET /api/v1/accounts/{account_id}/prompts`, and
`GET /api/v1/accounts/{account_id}/skills`. Truly global catalogs may expose
an unscoped path under a separate catalog resource. Missing tenant scope is
rejected; page selection is never implicit authorization for CLI/MCP callers.

No surface owns a separate copy of authorization, validation, persistence, or
side-effect rules. The Next.js server, CLI, and MCP are clients/adapters to the
same Go operations.

## Architecture

```text
React + Next.js UI ── generated REST/JSON client ─┐
                                                  │
Go CLI ───────────── generated/native gRPC client ─┼── Go gRPC service
                                                  │       │
MCP adapter ──────── native gRPC client ─────────┘       ├── Go domain/application rules
                                                          ├── authn/authz + audit
                                                          └── PostgreSQL repositories/RLS

                         grpc-gateway
                generated REST/JSON ↔ gRPC
```

Protocol Buffers are the source for versioned messages, RPCs, REST mappings,
and generated API documentation. Generated artifacts may include Go protobuf
and gRPC code, gateway handlers, OpenAPI, and a TypeScript client/types for
Next.js. Generated files are never edited by hand. A generated client is not a
second API implementation.

The production gateway proxies HTTP/JSON to the internal gRPC listener so
requests pass through the same gRPC authentication interceptors as native
clients. Do not register generated in-process gateway handlers in production
unless equivalent authentication middleware runs before the application
operation; direct-handler mode does not invoke gRPC interceptors. Test
authorization-header forwarding, cancellation, and deadlines. Argo CD
demonstrates a layered server:
HTTP dispatch, gRPC services, authentication, and authorization are distinct;
its gRPC methods use shared authentication interceptors, while service methods
enforce RBAC. It uses `cmux` to serve HTTP and gRPC on one port and
`grpc-gateway` to translate most REST requests to gRPC. Robotelos can adopt these
boundaries. Whether to use `cmux` depends on the ingress, TLS termination, and
deployment topology; it is not required for the API contract.

## API contract rules

- Use versioned packages such as `robotelos.controlplane.v1` and versioned REST
  roots such as `/api/v1`. Keep resource names stable across gRPC and REST.
- Use `google.api.http` annotations for normal REST methods. Keep explicit
  custom HTTP handlers only for concerns that do not fit the product API,
  such as health probes, OIDC redirects/callbacks, static assets, or upload
  streaming where the gateway mapping is unsuitable.
- Every `google.api.http` annotation uses `body: "*"`, so a request has one shape on every method: the
  request's own fields, with the resource's settings in `spec` (`{"spec": {...}}` for a model, `{"name": ...,
  "spec": {...}}` for an agent). A method that takes only one field as its body (`body: "spec"`) is refused by a
  test in `internal/architecture`. Decided 2026-11-19.
- The API returns and accepts flat resources, shaped for the web UI and the MCP tools that call it. The
  Kubernetes form (`apiVersion`, `kind`, `metadata`, `spec`, `status`) belongs to the CLI only
  (`robotelos apply`, `robotelos get -o yaml`; ADR 0018): do not add that envelope to a message of the API.
  Decided 2026-11-19. Not decided yet: the error format.
- **Every list of authored resources pages and orders by one convention** (Google AIP-158 and AIP-132; package
  `runtime/controlplane/core/page`; decided 2026-11-19). Models, prompts, skills, MCP servers and their tools,
  agents, and the version lists of prompts, skills and agents:
  - The request has `page_size`, `page_token` and `order_by`, and the filters of the list (`query`, `scope`, `category`,
    `include_archived`, ...). The response has the rows, `next_page_token` and `total_size`.
  - `page_size`: 0 or unset is 50; more than 100 is served as 100 (not refused); less than 0 is `INVALID_ARGUMENT`.
  - `next_page_token` is empty only at the end of the list: it is the one signal. The token is opaque (AES-256-GCM sealed,
    URL safe), names a position and not an offset (it holds the sort values of the last row, so a row created or
    deleted while a client pages never makes a row appear twice or disappear), is bound to the resource, the account,
    the caller, the filters and the order, and is good for three days. A token that is damaged, expired, from a dropped
    key or for another request is `INVALID_ARGUMENT` ("start again without it"), never a server error. A token carries no
    authorization: every page is checked as a request of its own. Tokens go forward only; a client that wants "previous"
    keeps the tokens it has seen.
  - The keys that seal tokens are `ROBOTELOS_API_PAGE_TOKEN_KEYS` (base64, at least 32 bytes each, comma separated): the first
    seals, all open, so a key is rotated by putting the new one first and dropping the old one three days later. Without
    the setting each process makes a key of its own: right for one replica and for development, but a token made by one
    replica is refused by another, so a deployment with more than one replica states the keys.
  - `order_by` is comma separated fields, each with an optional `asc` or `desc` (`"updated_at desc, name"`). Each list has
    a fixed set of fields (prompts: name, updated_at, created_at, prompt_type, scope; skills: name, updated_at, created_at,
    scope; models: name, provider, updated_at, created_at; MCP servers: name, updated_at, created_at; MCP tools: name;
    agents: name, updated_at, created_at, category, scope; version lists: version, or number for agents) and every order ends
    with the id, so two rows never tie. The default is `name`; the version lists keep their old order (prompts and skills,
    the newest first; agents, the oldest first). An unknown field or a malformed term is `INVALID_ARGUMENT` that names the
    fields there are.
  - `total_size` is exact. The lists that are not authored data keep what they have, each with the reason in
    `list_registry_test.go`: the event streams (audit, fleet events) have a cursor of their own and no total; the lists
    of a few fixed rows (environments, permissions, accounts, MCP bindings, fleets, pools) are not paged; deployments,
    promotions and rollout revisions take a `page_size` only (the rollout line of the control plane).
  - A test fails when a list RPC is neither paged by this convention nor exempt with a reason (`list_registry_test.go`),
    and one table runs every paged list through the REST gateway (`lists_integration_test.go`).
- Require tenant parent/resource names on tenant RPCs. Bind page tokens to
  account scope, principal, filters, and ordering; reject missing or mismatched
  scope rather than using a caller's last selected account implicitly.
- Model resource APIs (`ListAgents`, `GetAgent`, `CreateAgent`, `UpdateAgent`,
  `DeleteAgent`; corresponding REST collection/item paths) rather than
  page-shaped endpoints or generic database CRUD.
- Use protobuf field masks for partial updates, page tokens for pagination (see the list convention above),
  typed enums, stable resource identifiers, and structured gRPC status/error
  details. Document the generated JSON representation and test it.
- Mutations accept an idempotency or command ID where retries could duplicate
  a result or side effect.
- Do not put secrets in list/get responses. One-time credentials and invite
  tokens are returned only from their creation operation.
- API URLs and request DTOs are not required to match the TypeScript APIs.
  Once a v1 schema is published, use Buf breaking checks for accidental wire
  breaks; deliberate incompatible API changes require a new package version.

## Authentication and authorization layers

Learn from Argo CD's separation of authentication and authorization without
copying its Kubernetes-specific domain model:

1. **Transport:** gRPC interceptors and gateway/HTTP middleware normalize
   transport credentials and request metadata.
2. **Authentication:** validate the OIDC/service credential and produce a
   typed Robotelos principal (human, service account, internal service, or scoped
   MCP credential).
3. **Authorization:** Go application operations check permissions, account
   membership, resource ownership, role hierarchy, and service-account scopes.
4. **Persistence defense in depth:** bind verified subject and selected
   account transaction-locally; PostgreSQL RLS rejects cross-account reads and
   writes using a restricted app role.

Argo CD applies authn through gRPC interceptors and invokes RBAC from service
methods; it uses Casbin for policy decisions. Robotelos should keep its existing
account/role/permission records authoritative and make the application
operation enforce policy. Casbin is an option only if Robotelos needs configurable
policy composition beyond that model. A UI-selected account is a requested
scope, never proof of authorization.

The Go Auth edge owns generic OIDC Authorization Code + PKCE callbacks and
opaque server-side browser sessions; Next.js owns sign-in presentation,
navigation, and page behavior. This is a protocol/session adapter, not a
page-shaped Control API. Next.js server requests pass the opaque session
credential to the REST gateway, whose proxy forwards it to the gRPC
authentication interceptor for server-side validation. The browser does not
receive provider tokens or user/account claims. Cookie-authenticated mutations
enforce same-site and CSRF/origin checks. The CLI uses OIDC device flow or
another supported API bearer credential; service accounts use
client-credentials or workload identity. Short token/session lifetimes and a
defined revocation check are required. Never trust a Next.js-supplied `user_id`,
role, or account header as identity. All clients resolve to the same Robotelos
principal and authorization results.

## What the earlier version code contributes

- `packages/domain` and `packages/application` are the behavioral source for
  validation, roles, permissions, idempotency, and operations. Port these
  rules to Go and translate useful behavior tests; do not preserve Supabase as
  a Go repository contract.
- `ui/` is the source for Next.js pages and visual behavior. Reuse Robotelos-owned
  components and styles after checking provenance; replace Supabase-backed
  data sources with generated Control API clients.
- The earlier version MCP catalog identifies tools, scopes, approval requirements, and
  current gaps. Move those rules into Go operations before exposing the tools.
- The earlier version CLI documents scriptable commands and credential handling. Keep
  those user workflows where useful, but point the Go CLI at the same Control
  API rather than at Supabase or a page endpoint.
- Existing tests are migration evidence. Preserve expected behavior, fixtures,
  and user journeys; replace tests tied to Supabase/Next internals with Go,
  PostgreSQL, API contract, and Playwright tests at the new ownership boundary.

## Capability contract and parity

Track each user-visible or automation capability with:

| Field | Required evidence |
|---|---|
| Go operation | Domain behavior, transaction, audit, idempotency, and stable result. |
| Protobuf API | Request/response, RPC, auth scope, error details, pagination. |
| REST mapping | Generated resource path and HTTP method; no page-specific URL. |
| Next.js | UI journey calls generated REST client; presentation remains in Next. |
| CLI | Scriptable command uses generated Go gRPC client and same principal rules. |
| MCP | Tool schema/annotations invoke same operation/API; approval is enforced in Go. |
| Tests | Go behavior, PostgreSQL/RLS, gRPC, gateway, CLI/MCP, and Playwright as applicable. |

The operation is not complete because one surface works. A capability is
complete when the declared clients share the operation and authorization
outcomes, or the product plan explicitly marks a surface as deferred.

## Migration sequence

1. **Contract and transport foundation:** add Buf dependencies/plugins for
   protobuf, gRPC, grpc-gateway, and OpenAPI; establish generated-code checks
   and auth/error conventions. Prove one read operation on native gRPC and
   REST through the same Go service.
2. **Repository replacement seam:** introduce a server-only Next.js Control
   API client at the Supabase repository boundary. Migrate one bounded resource
   at a time. Implement its Go operation and direct PostgreSQL repository
   before moving its writes. Never create a generic table CRUD API or dual
   writes.
3. **Accounts and identity:** migrate account listing/creation, memberships,
   roles, invitations, selection, and OIDC identity through Go operations.
   Preserve `accounts` schema vocabulary. Expose operations to Next and CLI;
   then MCP. Prove RLS with a restricted role.
4. **Agents and prompts:** add list/detail/create/update for agent definitions,
   immutable versions, prompts, and skills as resource APIs, then connect the
   existing Next.js pages and CLI commands.
5. **Workflows and execution:** model durable Goals/Tasks/AgentExecutions and
   operations in the Go domain, then expose the parts needed by UI/CLI/MCP.
   Do not port TypeScript state transitions mechanically where they conflict
   with the Go PRD.
6. **Integrations and other feature groups:** migrate catalogs, connections,
   secrets, channels, billing, and platform admin in order of requirement and
   dependency. Preserve distinct user/service principal scopes.
7. **Remove Supabase:** remove Supabase Auth, data SDKs, RPC, Storage,
   Realtime, Edge Functions, environment keys, and local tooling only after
   each capability has a tested replacement and data/cutover plan.

## Test-driven delivery per resource/capability

1. Identify old Next.js route, server action, Supabase calls/RPC, underlying
   domain operation, roles, tables, side effects, and source tests.
2. Write Go behavior tests from the behavior contract before porting the
   operation. Include invalid input, denied access, boundary roles, retries,
   and sensitive output handling.
3. Implement the Go operation and PostgreSQL repository/RLS path; use
   PostgreSQL integration tests for transactions, isolation, and rollback.
4. Generate protobuf/gRPC/gateway code and test both transport forms against
   the same operation. Verify JSON field names, error mapping, pagination, auth
   propagation, deadlines, and cancellation.
5. Point the Next.js server-side repository adapter at the Control API. Keep
   browser code out of secrets and do not connect it directly to the database.
6. Adapt Playwright to the retained Next.js route and assert the end-to-end
   user journey. Test both mocked API fixtures and opt-in local Go/PostgreSQL/
   OIDC flows where relevant.
7. Add CLI and MCP adapter tests with the same fixtures/principal and verify
   equivalent success and refusal behavior.
8. Update the capability register with source-to-target test links and evidence.

## References

- [gRPC-Gateway](https://grpc-ecosystem.github.io/grpc-gateway/): protobuf HTTP annotations, generated REST/JSON proxy, and OpenAPI output.
- [Argo CD authentication and authorization](https://argo-cd.readthedocs.io/en/latest/developer-guide/architecture/authz-authn/): transport, authn, authz layers; gRPC interceptors; gRPC-gateway; cmux; Casbin.
- [Argo CD API server architecture](https://argo-cd.readthedocs.io/en/latest/operator-manual/architecture/): API consumed by UI and CLI.
- Argo CD upstream source: [API server](https://github.com/argoproj/argo-cd/blob/master/server/server.go), used to inspect gRPC service registration and the REST gateway setup. No Argo CD source is copied into Robotelos.

## Parity status (2026-11-16)

Every operation below exists once in Go behind the `Accounts` service and is
reachable from the React UI through the generated REST gateway, from the CLI
through `robotelos` and from MCP through the `mcp` command, so each is complete
on all three surfaces. `TestEveryAccountsRPCHasExactlyOneCLICommand`
and `TestEveryAccountsRPCHasExactlyOneMCPTool` fail when an RPC has no command or
tool, and `TestEveryCommandCallsItsOwnRPC` and `TestEveryToolCallsItsOwnRPC` prove
each one reaches its own RPC with its arguments.

TARGET (agreed 2026-11-26, not built): for resources that are declared in files, an `apply` kind counts as the CLI way for the Create and Update RPCs, so no per-type `create` or `update` command is required; a command is removed only once its kind exists. The precedent is the parity map of the platform services (`platformCommandForMethod`, see [agents-slice.md](agents-slice.md)). The RPCs stay. Parity rule: every capability is the same through the CLI, the MCP tools and the web UI in `ui/`; what is still open about the MCP and UI form is listed in [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).

| Operation (RPC) | React UI | CLI | MCP |
| --- | --- | --- | --- |
| GetCurrentUser | yes | yes | yes |
| SetActiveAccount | yes | yes | yes |
| ListAccounts | yes | yes | yes |
| CreateAccount | yes | yes | yes |
| GetAccountMembers | yes | yes | yes |
| CreateAccountInvitation | yes | yes | yes |
| RevokeAccountInvitation | yes | yes | yes |
| GetInvitation | yes | yes | yes |
| AcceptInvitation | yes | yes | yes |
| IssueConversationToken | yes | yes | yes |

The voice catalog (`VoiceCatalog`: list the selectable voices of an account, list the whole catalog, approve or remove
the approval of voices, sync from the provider) is on the authoring list too, so it is held to the same rule:
`voice list`, `voice-catalog list|curate|sync` in the CLI and `list_voices`, `list_voice_catalog`, `curate_voices`,
`sync_voice_catalog` in MCP, each proven to reach its own RPC. The three platform operations are for platform administrators
only; the API refuses anyone else, whatever the surface.

Foundation status, in dependency order:

1. **Native gRPC listener (done, opt-in).** `webapi` serves the Control API on
   `ROBOTELOS_API_GRPC_ADDR` through `apiserver`, the same interceptor chain the
   browser gateway uses (recovery outermost, then authentication). It refuses
   to start without TLS unless it listens on a loopback address.
2. **Bearer authentication (done).** `bearerauth` verifies OAuth2 access tokens
   with `go-oidc` (signature, issuer, expiry, and the `robotelos-api` audience set
   by `ROBOTELOS_API_OIDC_AUDIENCE`) and resolves the caller to the same
   `apiidentity.Principal` through `ProvisionIdentity`. No personal access
   tokens exist or are planned. Verified against Keycloak 26.8.2: the dev realm
   client `robotelos-cli` enables the device authorization grant and an audience
   mapper. Its default scopes must include `basic`, otherwise access tokens have
   no `sub` claim.
3. **MCP server over HTTP (done).** `cmd/robotelos-mcp-server` serves streamable HTTP on
   `/mcp` using `github.com/modelcontextprotocol/go-sdk`. `auth.RequireBearerToken`
   checks the token with `bearerauth.Verifier` (no database) and
   `ProtectedResourceMetadataHandler` names Keycloak as the authorization
   server (RFC 9728). Interactive sign-in by an MCP client needs a Keycloak client
   registered for it (dynamic client registration or a pre-registered public
   client with PKCE); the dev realm defines none yet, so today the client must
   present a token it obtained elsewhere. The server is stateless and holds no database access: each tool
   forwards the caller's own bearer token to the native gRPC API, which
   authenticates and authorizes it like any other client. The server reads its
   own `ROBOTELOS_MCP_*` settings. For local runs, `ROBOTELOS_MCP_CONFIG_FILE` can point
   to a single YAML document with those setting names as flat keys.
   Nonempty environment values override file values. TLS certificate and key
   settings name files, and relative paths resolve from the working directory.
   The MCP specification
   does not define the device flow and go-sdk has no device-flow support, so
   an MCP client that wants it must fetch a token itself (for example with
   `robotelos login`) and present it as a bearer token. Verified against a real
   Keycloak, PostgreSQL, `webapi` and `mcp` with `TestLiveMCPServer` for eight
   of the ten tools; `get_invitation` and `accept_invitation` are covered only
   by the harness tests. `create_account_invitation` and `issue_conversation_token`
   return secrets to the model's context; their descriptions say so.
4. **`robotelos login` and CLI commands (done).** `robotelos login` signs in with the
   device flow through `golang.org/x/oauth2` (`DeviceAuth`, `DeviceAccessToken`)
   and `go-oidc` discovery, against the `robotelos-cli` client. Only the refresh
   token is stored, in the OS keychain (`zalando/go-keyring`; the Windows limit
   of 2560 bytes rules out storing access tokens). Each command refreshes from it
   through `oauth2.TokenSource` and saves a rotated token. One command per RPC
   uses the generated gRPC client with the context's `api`, `issuer`,
   `client-id` and `ca-file`. Verified live against Keycloak 26.8.2, PostgreSQL
   and `webapi` with the real Windows Credential Manager: login, refresh across
   separate invocations, every command except `invitation accept` (it needs the
   invitee's own login), and logout.
5. **Parity tests (done).** One per surface walks the `Accounts` service
   descriptor and fails when an RPC has no command or tool; a second per surface
   proves each reaches its own RPC. Not yet generalized to future services: a new
   service needs its own descriptor walk.

Known debt in this area: `bearerauth` calls `ProvisionIdentity` (a write
transaction) on every request, which should become a lookup with a short cache;
JWT signing (`conversationaccess`) and verification (`protocol/server/auth`) are
hand-written and should move to `go-jose`.

