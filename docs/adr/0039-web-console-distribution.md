# ADR 0039: Web console distribution: Next.js server, static export or Go-served SPA

- **Status:** Proposed (2026-12-06). Decides issue #174. Needs review before any implementation.
- **Implemented:** no. Evidence only: a throwaway spike, run once and not kept in the repository.
- **Scope:** How the web console under `ui/` is built and shipped. Not the Hugo website (`site/`), not the Wails console (`apps/console/`), not the Control API contract.
- **Relates to:** [ADR 0012](0012-react-web-and-go-backend.md) (Next.js stays under `ui/`), [ADR 0007](0007-web-architecture-and-identity.md) (embedded Vite SPA, hosting part superseded), [ADR 0011](0011-two-servers-control-and-data-plane.md), issues #139 and #140 (no server code in the CLI release).

## In short

**Problem.** An issue asked whether the web console could ship without a Node runtime, as a static export or a single-page app served by Go.

**Options.**

- A. Keep the Next.js server
- B. Next.js static export
- C. A single-page app served by Go

**Decision.** Keep the Next.js server for now. A static export isn't feasible without removing server features, and a Go-served app would be a rewrite of the console's data layer. New code is written so that option C stays possible.

## Context

ADR 0012 already chose Next.js with Go Control APIs. Issue #174 asks whether the console can instead be shipped without a Node runtime, either as a static export or as a Vite SPA served by Go with `embed.FS`. This ADR does not reopen the decision by default; it records what a change would cost, so the roadmap issues #165 to #173 build on a known base.

### Evidence 1: what `ui/` needs from a server (counted on this checkout)

| Feature | Count / location | Effect on a static bundle |
|---|---|---|
| Server actions (`"use server"`) | 33 files under `ui/app`; 28 also call `revalidatePath`/`revalidateTag` | Block export; rewrite as client calls to the Go API |
| Route handlers | 3: `app/api/[...path]`, `app/auth/[...path]`, `app/mcop/[...path]` | Block export; `api` and `auth` are a 61-line reverse proxy (`lib/robotelos-proxy.ts`) that forwards cookies, streams the body and checks `Origin` on writes. Go or a front proxy must serve the same paths |
| `cookies()` / `headers()` | 5 files (`lib/control-api.ts`, locale, theme, two layouts) | Block export; session stays an opaque cookie held by Go, locale and theme need a client source |
| Server-side data fetching | 51 non-test files import `server-only`; 52 of 55 pages are not `"use client"` | Largest cost: pages fetch through `lib/control-api.ts` on the server. The TypeScript SDK `@robotelos/control-api` already exists for the client side |
| Dynamic segments | 17 directories, no `generateStaticParams` | Block export unless a client router or catch-all shell replaces them |
| `force-dynamic` | `app/admin/layout.tsx`, the mcop route | Block export |
| Streaming (SSE/NDJSON) | `lib/mcop/*`, `app/[[...path]]/_lib/mcop-client.ts` run in the browser against `/mcop` | Unaffected if `/mcop` stays same-origin |
| `next/image`, `next/font` | 0 uses | Unaffected |
| Env | server-only `ROBOTELOS_WEB_API_URL`, `ROBOTELOS_WEB_ORIGIN`, `LIVEKIT_*`; about 25 `NEXT_PUBLIC_*` build-time flags | A static bundle needs a runtime config source |

Already client-only: `app/[[...path]]/page.tsx` loads its routes with `ssr: false`, and about 170 of 294 `.tsx` files are `"use client"`.

A real attempt, `output: "export"` in a scratch copy, failed first on `force-dynamic` in `/mcop/[...path]`; after the three route handlers were removed it failed on `/[[...path]]` missing `generateStaticParams()`. The full error list was **not** collected (the attempt stopped at the first error each run). A non-export build time and output size were **not measured**.

### Evidence 2: bounded spike for the Go-served option (not kept)

The spike was a stdlib-only Go module with its own `go.mod`, written test first and discarded after this study because Next.js is kept. Its httptest tests passed for: SPA deep-link fallback with 404 for unknown `/assets/*` and `/api/*`; `immutable` cache headers for hashed assets and `no-cache` for `index.html`; `/api` reverse proxy with cookie and `Set-Cookie` passthrough; `Origin` check (mismatch and `null` get 403 on POST/PUT/PATCH/DELETE; absent `Origin` is allowed as a non-browser client); SSE passthrough (immediate flush, `Last-Event-ID` forwarded, client cancel cancels upstream, no buffering); graceful shutdown. Measured on Windows 11, stub bundle only: binary 6.44 MiB with `-ldflags="-s -w"`; cold start to first 200 about 175 to 190 ms (1.16 s on the first run, probably antivirus scanning the new file). These numbers say nothing about a real console bundle and were not taken on Linux. The Next.js image size and start time were not measured either, so no size or speed comparison is claimed. What it shows is only that Go can serve the static-asset, cache, cookie, proxy and streaming-passthrough behavior a SPA needs. It is **weaker than `ui/lib/robotelos-proxy.ts`** in three ways: it accepts a request with no `Origin`, compares only the host (not the scheme) and has no configured public origin (`ROBOTELOS_WEB_ORIGIN`), and it has no `/auth` route or `/auth/logout` protection. It forwards `Last-Event-ID` but does not test an SSE reconnect. Memory use and a build-tag strategy were not studied. A real implementation must reproduce the stricter proxy behavior; the spike does not prove it.

## Options

- **A. Keep the Next.js server (`ui/Dockerfile`, Node image, port 3000).** No migration. Costs: a Node runtime and a single-stage image with source and `node_modules` (`node:22-bookworm-slim`, no standalone output). Improvement within A, not required for the decision: Next `output: "standalone"` and a multi-stage image.
- **B. Next static export.** Not feasible without removing every row marked "block" above; it keeps Next's build tooling but gives up server components and actions. It has the cost of C without the benefit of dropping Next.
- **C. Vite SPA served by Go (embedded or separate static host).** Feasible for HTTP behavior (Evidence 2). The cost is rewriting the data layer of about 52 pages and 33 actions onto the SDK, moving `Origin`, locale and theme handling, replacing 17 dynamic segment directories with client routing, and providing runtime config. Embedding adds a binary-ownership rule: by ADR 0011 and #139 the CLI release must link no server code, so the UI could be embedded only into a server binary, never the CLI; a separate static image avoids that coupling and keeps UI and API release cadences independent.

## Decision (proposed)

1. **Keep option A for now.** The evidence shows C is a rewrite of the console's data layer, not a packaging change, and the roadmap issues #165 to #173 (Execution Explorer, React Flow graph, dashboards, resizable workspace) add client-side components that work in either architecture.
2. **Do not pursue B.**
3. **Direction for new code, so C stays open at low cost:** new UI features call the Control API through `@robotelos/control-api` from client components where practical, avoid new server actions that only forward a call, and add no new server-only state. This is a guideline, not a rewrite.
4. **Revisit C** when one of these holds: a requirement to run the console without Node (air-gapped or single-binary install), or a measured Node image or start-time problem. Whether a client-page share should also trigger a review is left to the owner; today it is about 3 of 55 pages.
5. If C is later chosen: serve it as its own static artifact first (separate image or Go server module), embed only into a server binary, keep `site/` and `apps/console/` independent, and migrate route by route behind the same paths. Rollback is to keep shipping the Next image, which remains the default until parity tests pass.

## Consequences

- No code in `ui/`, the Helm chart or release workflows changes now.
- The unresolved items above (full export error list, Next image size and start time, Linux numbers for the spike) must be measured before any decision to implement C.
- Whether the release publishes a `robotelos-ui` image is separate: ADR 0037 lists it as a planned target (R4 to R8); this ADR does not change that.

## Testing and distribution of a future C

Parity checks: the existing Playwright suite in `ui/` run against the Go-served bundle; deep-link and cookie tests as in the spike (to be rewritten, the code is not kept); `Origin` tests at least as strict as the current proxy (absent `Origin`, scheme, configured public origin, `/auth/logout`); an SSE reconnect test against the real `/mcop`.

## Open items for the owner

Memory and release-effort figures, the Next.js image size and start time, the full static-export error list, a build-tag strategy for embedding, an `/auth` demo and an SSE reconnect test are not done. Issue #174 therefore stays open after the review of this ADR.
