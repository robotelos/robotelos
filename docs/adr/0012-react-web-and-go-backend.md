# ADR 0012: Next.js web application with Go Control API

- **Status:** Accepted direction, amended 2026-11-16
- **Implemented:** partly (2026-11-25). Built: the Next.js application under `ui/` and the protobuf Control API services under `api/proto/robotelos/controlplane/v1`. Where the pages stand: `docs/architecture/web-ui-status.md`.
- **Scope:** The Robotelos web surface and its Go backend.
- **Supersedes:** ADR 0007's embedded React/Vite UI decision. Its identity and
  account-ownership principles remain in force unless this ADR changes them.

## In short

**Problem.** The web application needed a backend that is open source, depends on no hosted backend service, and keeps product rules out of the UI.

**Options.**

- Keep a backend-as-a-service
- Next.js with Go Control APIs on PostgreSQL

**Decision.** Next.js stays the web application and owns routing and presentation. Product rules, tenant authorization and transactions live in Go Control APIs, which are protobuf-first and UI-agnostic, on PostgreSQL with Robotelos-owned row-level security. No paid starter-kit code is in the repository.

## Context

The web application is React + Next.js. Its data and domain backend is Go
Control APIs backed by direct PostgreSQL with Robotelos-owned row-level security.
The web application depends on no hosted backend-as-a-service.

The product is an Apache-2.0 open-source Robotelos core. A commercial starter
kit's published paid-kit license says that its Download Files and Derivatives
may not be published under an open-source license. Derivative status is not
removed by renaming or restructuring. Therefore the repository holds no paid
starter-kit source, assets, or generated derivatives. It is built from the
Robotelos-owned requirements, domain decisions, API contracts, and independently
authored product code. A separately licensed MIT
component of the kit vendor may be considered only after verifying the exact files and
license being used.

## Decision

1. **Next.js remains the web application** under `ui/`. React pages,
   layouts, server components, and server actions own routing, rendering,
   presentation, and page-specific composition. They do not own canonical
   product rules, tenant authorization, or PostgreSQL transactions.
2. **Go Control APIs are UI agnostic and protobuf-first.** Define product
   services and messages in versioned Protocol Buffer schemas. Implement each
   operation once in Go gRPC services; generate native gRPC clients and a
   REST/JSON gateway with `grpc-gateway` HTTP annotations. The CLI and MCP use
   the same Control API contract and Go operations as the web application.
   REST resource paths describe domain resources (for example
   `/api/v1/agents` and `/api/v1/prompts/{id}`), never pages.
3. **Next.js is a web adapter, not another product backend.** It may use
   server-side API clients or server actions to forward the opaque session and
   compose page data, but each data operation and mutation delegates
   to the Go Control API. Do not add page-shaped Go routes such as
   `/dashboard-page` or `/chat-page/send`.
4. **PostgreSQL is accessed directly by Go services.** Tenant-owned tables use
   Robotelos RLS policies. Authenticated request identity and selected account
   are bound transaction-locally by trusted Go middleware. The application DB
   role cannot bypass RLS. No browser-facing Supabase client or Supabase data
   API is introduced.
5. **Identity stays provider-neutral.** The Go Auth edge validates the web
   OIDC Authorization Code + PKCE flow and owns opaque server-side browser
   sessions. Next.js owns the sign-in presentation and forwards the session
   only server-side. Native clients use supported API bearer credentials. All
   transports resolve to a verified Robotelos principal; the external identity
   provider does not replace Robotelos account, membership, or policy data.
6. **Pages are built by coherent user journey.** Each page and capability
   speaks the Go Control API. Legacy TypeScript APIs are not compatibility
   targets.
7. **The application code is independently authored Robotelos code.** It
   does not conceal or redistribute paid-kit source or derivatives.
   Third-party license notices remain intact for any dependency or separately
   licensed component used.

## Consequences

- `ui/` remains a Next.js deployment. Its server-side components and
  actions call Go APIs; the browser does not connect to PostgreSQL or Supabase.
- Protobuf/gRPC is the API source of truth. The REST/JSON gateway and OpenAPI
  document are generated from those definitions. Do not hand-maintain a second
  REST handler or OpenAPI schema for the same operation.
- Go APIs need a stable browser and automation authentication boundary. The
  REST gateway validates the opaque Go session through the common authn layer;
  the CLI uses OIDC device authorization and service principals use scoped
  bearer credentials. Both resolve to the same Go principal and authorization
  rules.
- RLS context must not come from client-supplied tenant claims alone. Go
  resolves the authenticated subject's account membership, then sets the
  transaction-local account context.
- Each page reaches the data through a protobuf-defined Go operation. The
  layout and API rules are in the next section; the shared operations are in
  [`multi-surface-operations.md`](../architecture/multi-surface-operations.md).

## Layout and API rules

```text
ui/                              React + Next.js application
  app/                           routes, layouts, server components/actions
  lib/control-api/               generated or generated-schema API client
api/proto/robotelos/controlplane/v1/ protobuf Control API and HTTP annotations
api/robotelos/controlplane/v1/       generated Go protobuf/gRPC/gateway code
runtime/                          Go application operations and gRPC services
  internal/controlplane/          domain operations, authz, repositories
db/migrations/                    Robotelos-owned PostgreSQL schema and RLS
cli/                              Go CLI calling the public Control API
mcp/                              MCP adapter calling the same API/operations
deploy/                           API, UI, PostgreSQL and IdP deployment config
```

`ui/` is the only web application. A page is written against the shared
component library of `ui/`; no product page exists in a second shell.

One operation, one implementation:

```text
Next.js server -- REST/JSON --+
                              | generated grpc-gateway
CLI ----------- native gRPC --+-- Go gRPC service -- application operation
MCP ----------- gRPC client --+                         |
                                                        +-- PostgreSQL/RLS
```

- The protobuf service is the API contract and the Go service method is the
  single transport-facing implementation. The gateway translates annotated HTTP
  requests to that method; it is not a second business implementation.
  OpenAPI and TypeScript client types are generated from the annotated schema
  for the Next.js server; the CLI and MCP use generated Go gRPC clients. No
  production adapter bypasses the API authentication and authorization path.
- HTTP mappings are resource oriented and tenant paths include their account
  parent: `GET /api/v1/accounts/{account_id}/agents` (`ListAgents`),
  `GET /api/v1/accounts/{account_id}/agents/{agent_id}` (`GetAgent`),
  `POST /api/v1/accounts/{account_id}/agents` (`CreateAgent`),
  `GET /api/v1/accounts/{account_id}/prompts` (`ListPrompts`),
  `GET /api/v1/accounts/{account_id}/prompts/{prompt_id}` (`GetPrompt`),
  `GET /api/v1/accounts/{account_id}/skills` (`ListSkills`).
- Use protobuf pagination (`page_size`, `page_token`), explicit update masks,
  typed enums and structured error details. A request's `account_id` selects a
  requested scope; it never grants access: effective access derives from the
  authenticated principal and persisted membership. Generated JSON/protobuf
  encoding rules are part of the contract and have tests. Pagination tokens are
  bound to the principal, account, filters and ordering; replay under a
  different scope is rejected.
- Gateway requests reach the internal gRPC listener in production. Generated
  in-process handlers are allowed only when they run equivalent authentication
  middleware. A common interceptor normalizes validated web sessions, OIDC API
  bearer credentials and service credentials into a Robotelos principal.
  Application operations enforce account membership, role and permission,
  service-account scopes and resource ownership; PostgreSQL RLS is the second
  tenant boundary. Next.js server actions enforce same-site and CSRF/origin
  checks for cookie-authenticated mutations. No page-specific behavior enters
  Control API methods.
- Authorization uses Robotelos's own persisted account roles and permissions.
  Casbin is considered only if policy composition or custom policy
  administration becomes a demonstrated need. Argo CD's Kubernetes Project
  model is not Robotelos's account model.
- Native gRPC and the generated REST gateway may share one public listener
  (Argo CD uses `cmux`); whether to do so depends on the ingress and TLS
  termination. Health checks, OIDC callbacks, static/UI routes and other
  non-protobuf endpoints remain explicit HTTP handlers with their own auth
  middleware.

## References

- [ADR 0007: Web architecture and identity](0007-web-architecture-and-identity.md)
- [PostgreSQL RLS multi-tenancy](../architecture/rls-multitenancy.md)
- [Protocol slices](../architecture/protocol-slices.md)
