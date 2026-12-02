# Learnings from the Mastra server design

> Status: HISTORICAL (record) | 2026-11-25 | Analysis of 2026-11-13 from documentation pages; not a decision, nothing built from it.

Status: **analysis**, 2026-11-13. Source: the Mastra docs for the server overview, server adapters, middleware, auth overview, the client SDK and the
configuration reference (read through a fetch agent; the pages on custom routes, request context, MCP, streaming, CORS and deployment were **not**
read, so streaming and testing are thin). Nothing here is built. Mastra is a TypeScript framework for agents and workflows; Robotelos is a Go platform
with a conversation protocol, so ideas are taken, not copied.

## What Mastra does

- A generated server on Hono, or **adapters** that put the same routes into your own framework (Express, Fastify, Koa, Hono, Elysia, NestJS, Next):
  `new MastraServer({ app, mastra }).init()`. `init()` runs four steps in order: context, auth, user middleware, routes.
- Routes are generated from registered agents, workflows and tools under `/api`; metadata comes from Zod schemas, from which it also serves OpenAPI
  and Swagger UI (off in production by default).
- **Auth as a provider** (`server.auth`): simple, JWT, Auth0, Clerk, Firebase, WorkOS and others, plus composite and custom. The provider returns a
  user; `mapUserToResourceId` turns it into the resource id that scopes threads and memory. Per-route overrides (public or required).
- Middleware and custom routes with per-route auth; stream **redaction** (system prompts, tool definitions, keys) at the HTTP boundary.
- A client SDK with `retries`, `backoffMs`, `maxBackoffMs`, `credentials`; a playground (`mastra dev`); MCP, A2A and an OpenAI-compatible Responses
  route.
- Nothing on testing or conformance in the pages read.

## What would help Robotelos

1. **Mountable handler instead of only `serve.Start`.** Mastra's adapters answer "how do I use this in my framework". In Go the answer is
   `http.Handler`: our SSE and WebSocket handlers already are. Offer `serve.Handler(srv, opts)` that returns one handler with the whole route set
   (SSE, WebSocket, discovery, health) so it mounts under a prefix in net/http, chi, **Echo**, Gin. This is the real place for Echo: it is the
   *user's* choice of router, not ours. We do not need Echo inside the SDK.
2. **An `Authenticator` interface, shared by all bindings.** Today every binding takes a token map. Define
   `Authenticate(ctx, credentials) (Principal, error)` with built-ins: static tokens (development), JWT with a secret or JWKS, and a composite; the
   same provider serves HTTP, WebSocket and gRPC metadata. Mastra's `mapUserToResourceId` is our `Principal.Account` and `Principal.ID`: the
   provider must produce both. Auth stays a seam; identity is issued by the control role (PRD 5.2).
3. **Browser authentication.** A browser WebSocket and `EventSource` cannot set an `Authorization` header. Mastra's client has `credentials:
   'include'` for cookies. For the TypeScript client we need either a cookie session, a token in the `Sec-WebSocket-Protocol`, or a first-message
   authentication. This is missing today and blocks a browser client.
4. **Lifecycle.** Mastra documents ordered init steps, drain timeout and signal handling. `serve.Listener.Close` stops at once; add
   `Shutdown(ctx)` that stops accepting, lets streams finish or end with a resumable close, then returns. Add HTTP server timeouts and a body limit as
   explicit options (we have only `ReadHeaderTimeout` and the message size limit).
5. **Middleware as plain Go.** Accept `func(http.Handler) http.Handler` in the options; no framework needed.
6. **Machine-readable description.** Mastra generates OpenAPI. Our API is a message protocol, so the fitting form is JSON Schema for the wire types
   and an AsyncAPI document, linked from `/.well-known/robotelos`. Medium value; it helps non-Go SDKs.
7. **Client retry options** are the same idea as our new `Reconnect` policy (attempts, backoff, maximum). Keep the names close to the common ones.
8. **A dev playground.** `mastra dev` gives a UI over the registered agents. We have `apps/console`; a small web page served by the gateway in
   development only (off by default) would lower the first-use barrier. Later.
9. **Compatibility routes** (slice 10): an OpenAI-compatible Responses endpoint, MCP and A2A are a cheap way for existing clients to reach Robotelos
   agents. Evaluate after slice 6.
10. **Redaction at the boundary** is already an invariant for us (reasoning and tool inputs never enter events); keep a test for it.

## What we should not copy

- A central registry object that wires everything (`new Mastra({ ... })`). Explicit Go constructors are clearer and testable.
- Route generation from schemas, and one adapter per framework. A single `http.Handler` does that job in Go.
- A base web framework. The standard library is enough (see the answer on Echo in the conversation of 2026-11-13).
- Mastra-wide "everything under /api needs auth unless listed". Our public set is small and explicit (health, readiness, discovery).

## Where Robotelos is ahead

Conformance and test SDKs (Mastra's docs read here show none), idempotent commands with receipts, resumable streams, and approvals bound to a digest.

**Built after this analysis (2026-11-13), also `serve.Handler`, `Config.Middleware`, HTTP timeouts and `Listener.Shutdown` with `Server.Drain` (items 1 and 4):** item 2, `protocol/server/auth` (Authenticator, Static, JWT with secret, public key or JWKS, Chain), used by `serve` and the gateway for all three transports.

## Recommended order

1. `Authenticator` interface with static and JWT providers (also unblocks the control role).
2. `serve.Handler` and `Shutdown` with explicit timeouts.
3. Browser authentication for the TypeScript client.
4. JSON Schema or AsyncAPI description.
