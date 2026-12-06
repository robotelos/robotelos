# A TypeScript client for the Control API: plan

Status: proposal, 2026-11-24. Nothing here is built. It is a task of its own, after the UI halves of the web app (`web-ui-status.md`) are done.

## Status note: step 2 (pipeline), 2026-11-24

Built: OpenAPI generation, not yet used by any client.
- `api/proto/buf.gen.openapi.yaml` (second template, restricted to `robotelos/controlplane/v1`) runs `protoc-gen-openapiv2` (grpc-gateway **v2.34.0**, the go.mod version; CI installs it at that version, and `protoc-gen-grpc-gateway` at the same one) into one merged file `api/openapi/controlplane.swagger.json` (Swagger 2.0). `make generate` and `generate-check` run it; no Node needed.
- Conversion: `swagger2openapi` **7.0.8** (BSD-3-Clause, allowed by `scripts/dependency-licenses.ps1`; transitive packages in `api/openapi/package-lock.json` are MIT, ISC, BSD-2/3) via `api/openapi/convert.mjs` to `api/openapi/controlplane.v1.json` (OpenAPI 3.0.0; `openapi-typescript` 7.13.0 reads it). Output is byte-identical across runs. Node 20 is needed only for `make openapi3` / `make openapi-check` and the CI job `protobuf generation` (which now sets up Node); `make check` stays Node-free but then checks only the Swagger file, not the converted one.
- Alternative tried: `protoc-gen-openapi` (google/gnostic v0.7.1, Apache-2.0, Go only, OpenAPI 3.0.3). Rejected for now: request bodies repeat the path fields (`accountId`, `modelId`) and the error `Status` is not described. It would remove Node; revisit in the spike.
- 129 operations on 2026-11-29 (counted from `controlplane.v1.json`; 114 when this step was built), each with a unique `operationId` (`Service_Method`). They include PlatformAdmin 11 (`admin.proto`), Channels 5, VoiceCatalog 4, Personas 6 and MockUsers 6 (`test_fixtures.proto`: account-owned test data, part of the public description), which section 3 does not count. Decision 3 (which operations are public) is still open.
- `Struct` fixed in `convert.mjs`: the 28 `google.protobuf.Struct` fields in the controlplane protos (counted from the `.proto` files; the script fails when the number found in the spec differs) get `additionalProperties: true`, touching only schemas under `properties/*` and repeated `items`, never component schemas (six genuinely empty messages stay `Record<string, never>`). `Record<string, never>` in the generated types: 47 before, 19 after (6 empty component messages, 11 empty response bodies, `webhooks`, `$defs`).
- Open spec problems: `Value` and `ListValue` as `unknown[]`; `info.version` is fixed to `v1`. The controlplane protos have no `oneof`, enums or field masks.

## Status note: step 3 (package), 2026-11-24

Built: `sdk/control-api-ts`, the standalone pnpm package `@robotelos/control-api` 0.1.0 (not published; not a workspace member; `ui/` does not use it yet). `openapi-typescript` 7.13.0 writes the committed `src/generated/schema.ts` (`pnpm generate`; `pnpm generate:check` regenerates to a temp file and compares); `openapi-fetch` 0.17.0 is the one runtime dependency. Hand-written: `client.ts`, `paging.ts`, `lock.ts`, `errors.ts`, with unit tests on a fake `fetch`. Build is plain `tsc` (ESM + `.d.ts`), nothing is bundled, so no `THIRD_PARTY_NOTICES.md` entry. `make sdk-ts-check` runs install, typecheck, test, build and generate:check; it is not part of `make check`. Licence note: the dev-only dependency `argparse` (Python-2.0, reached through `openapi-typescript`, `@redocly/openapi-core` and `js-yaml`) is not on the allowed list of `scripts/dependency-licenses.ps1` (which checks Go only) and is not shipped; it needs a recorded decision before publishing. CI does not run `make sdk-ts-check` yet, so a stale `schema.ts` is caught only locally. Not done: the contract test against the live gateway (step 4), the web app migration (step 5), publishing (step 6). Authentication is still the open decision of section 6: the README states the gateway accepts a session cookie plus `Origin` on writes only.

Licences of the lockfile checked by hand (`pnpm licenses list`): runtime packages `openapi-fetch` and `openapi-typescript-helpers` are MIT; dev packages are MIT, ISC, BSD-3-Clause, Apache-2.0 and `type-fest` (MIT OR CC0-1.0, used as MIT). One is not on the allowed list of `scripts/dependency-licenses.ps1`: `argparse` (Python-2.0, dev only, via `openapi-typescript` > `@redocly/openapi-core` > `js-yaml`). It is not shipped. It needs a recorded decision before the list is changed; it was not changed.

## Status note: step 4 (contract test), 2026-11-24

Built: `sdk/control-api-ts/contract/` (`contract.test.ts`, `session.ts`), `vitest.contract.config.ts`, `pnpm contract`, `scripts/sdk-contract.ps1`, `make sdk-contract`. `pnpm test` still runs only `test/**` (offline). The script starts PostgreSQL, Keycloak and the control plane (accounts role) under its own Compose project (`robotelos-sdkc`), with Keycloak on 8081 (fixed by the realm and the admin seed) and the control plane on one port of the realm (3000, 3100 ... 3800; default 3700), which serves `/api/v1` and `/auth/callback`. It does not use `ui-e2e.ps1` (not changed), the stub server, Next.js, the data plane or the MCP server. The test signs in through the real OIDC login (node fetch, cookie jar), sends the session cookie and the Origin through `createClient({ headers })`, and runs in a fresh account that it deletes at the end through PlatformAdmin. Verified in a run on a Windows machine with Windows PowerShell 5.1: 12 tests passed, covering accounts, models, prompts, skills, MCP servers, agents (Platform), fleets (a list call only) and PlatformAdmin (status, list, create and delete a team account). Create, update with a version, a stale version giving `isVersionConflict`, paging with `paginate` and archive or delete with `lockQuery` are exercised for models, prompts, skills, MCP servers and agents. Also asserted (run 2026-11-25): an int64 request value above 2^53 (`UpdateAgentDraft` with `expectedRevision` "9007199254740993", no force) comes back exactly in the 409 message and the ErrorInfo metadata (`attempted_version`); the response side is only checked for its type (`revision` is a string), at a small value, not above 2^53; and a FAILED_PRECONDITION (deleting a model that an agent version pins, even with `force`) maps to HTTP 400, gRPC code 9, `isVersionConflict` false. Observed while writing the test, not asserted by it: a rename of an agent and a title change of an MCP server do not move the version (so they cannot conflict); the agent version moves when a version is created. No defect of the SDK or the OpenAPI file was found. Not covered: credentials, bindings health, deployments, rollouts, promotions, channels, voice catalog, the other fleets and admin calls; not run in CI. Not run: `make sdk-contract` itself and PowerShell 7 (`pwsh`, which the Makefile target calls; the script was run with Windows PowerShell 5.1), Linux, and `make check`; only the session cookie plus `Origin` was used (no bearer or API-key authentication).

## Status note: personas and mock users, 2026-11-29

`Personas` and `MockUsers` are now part of the public description and of the client: the `exclude_paths` entry of `buf.gen.openapi.yaml` is gone, and `controlplane.swagger.json`, `controlplane.v1.json` and `schema.ts` are regenerated (117 operations before, 129 after; 6 paths and 11 component schemas added, no existing path or schema changed; no generated Go changed). The contract test covers create, get, paging with `paginate`, update with a version, a stale version with a changed spec giving `isVersionConflict`, a no-op update, duplicate and delete with `lockQuery` for both. The first run of `make sdk-contract` on Windows had 18 tests passed and 1 failed because of a server defect: a no-op `UpdateMockUser` raised the version from 1 to 2. Fixed the same day: `UpdateMockUser` in `runtime/internal/controlplane/testfixtures` now compares the new spec with the stored one, as `UpdatePersona` does. An unchanged save keeps `version` and `updated_at`, writes no audit record and ignores the expected version; authorization, not-found, spec validation and the linked-member check still apply first. Run on Windows after the fix: `make sdk-contract` 19 of 19 passed; the integration tests of `testfixtures`, `mcpapi`, `platformapi` and the persona parity test in `runtime/cmd/robotelos` passed; `make check` passed `generate-check` and `build` and stopped at `coverage` with one failing package, `runtime/internal/engine`, which also fails alone (no `TestMain`, no difference to `origin/main`), so the coverage floors were not checked; `make vet` and `make lint` run separately were clean. `ui/` does not use the new operations yet. Not run: Linux and CI.

## 1. Why

The web app calls the Control API through five hand-written fetch modules (`ui/app/workspace/[account]/{agent,mcp,models,prompts,skills}/_lib/server/*-api.ts`, 452 lines) and one helper, `ui/lib/control-api.ts` (`controlApi()`, used 50 times in 12 files). Nothing ties them to the API definition. The API is defined in protobuf (`api/proto/robotelos/controlplane/v1/`: six services, 94 RPCs, every one with a `google.api.http` annotation), but `api/proto/buf.gen.yaml` generates only Go, gRPC and the grpc-gateway. Each client drifted from the API by itself: the pages posted the old body shape, named no version on update, archive and delete, paged by `?page=N` where the API pages by token, and answered 500 for agents. That is where 67 skipped browser tests came from. A client generated from the same definition turns such drift into a compile error.

A published client would also let others (integrators, scripts, other front ends) call the API without copying our mistakes. The Go side already has a CLI and MCP adapters that call the same API; the TypeScript side has none that others can use.

## 2. What is proposed

One package, `control-api` (npm name to be decided, section 6), in this repository, built from the proto files:

1. **OpenAPI from the proto.** Add `protoc-gen-openapiv2` (from `grpc-gateway/v2`, already a dependency; built in step 2 with its own template `api/proto/buf.gen.openapi.yaml`), merged into one file, for example `api/openapi/controlplane.v1.json`, checked by the same `generate-check` that checks the Go output.
2. **Types and a typed client from the OpenAPI file.** For example `openapi-typescript` (types) and `openapi-fetch` (a typed fetch client). Both are MIT licensed *from memory: verify before choosing*. The generated files are committed or built in CI; decide in the spike.
3. **A thin hand-written layer** on top, because a generated client does not give these:
   - `createClient({ baseUrl, auth, fetch })`: transport and authentication are injected, so the web app keeps its cookie forwarding and others use a token;
   - paging: an async iterator over `pageToken` / `nextPageToken`;
   - version locks: one helper for `expectedVersion` or `force` (never both), matching the API's `version.expected_or_forced` rule;
   - `ControlApiError`: HTTP status, gRPC code, and the `google.rpc.Status` details (the web app's `ControlApiError` does this today).
4. **The web app uses it.** `controlApi()` becomes the transport adapter (session cookie, `Origin` header); the five page modules shrink to calls on the package or disappear. The live Playwright tests are the acceptance tests for each step.

Not proposed now: a Connect or gRPC-web client (the gateway speaks REST/JSON, so OpenAPI is the natural route), a Python client (the same OpenAPI file would serve it later), and extracting the conversation protocol client in `ui/lib/robocop` (a separate task; a conformance suite already tests it).

## 3. Facts to build on, and facts still unknown

Checked in the repository on 2026-11-24:
- Six services: accounts (10 RPCs), mcp_servers (18), models (8), platform (44), prompts (7), skills (7). All carry HTTP annotations.
- When this plan was written, `buf.gen.yaml` had `protoc-gen-go`, `protoc-gen-go-grpc` and `protoc-gen-grpc-gateway` only. The OpenAPI output (`api/openapi/`) was added afterwards; there is no TypeScript output yet.
- The CI job `protobuf generation` runs `generate-check` (regenerate, then `git diff --exit-code`).
- The gateway renders errors as `google.rpc.Status` (the web app's helper already reads `details` and the gRPC code).
- `ui/` has its own `pnpm-workspace.yaml`; there is no workspace at the repository root. `@robotelos/ui` is `private`.
- `@robotelos/control-api` and `@robotelos/sdk` are not registered on npm (404). Whether the `@robotelos` scope itself is owned by anyone is not known.

**Authentication is the main open question.** The browser path uses a session cookie on the REST gateway. OIDC access tokens ("bearer") are accepted on the native gRPC API (the CLI and MCP adapters, `runtime/internal/controlplane/bearerauth`) and on a few HTTP routes (the credential intake). I did not find bearer authentication on the REST gateway routes that the web app calls. ADR 0007 says API keys and service accounts are to be issued by Robotelos, but I did not check that this is implemented. An SDK for outside callers over REST needs one of: bearer tokens accepted by the gateway, or API keys, or an SDK that speaks the native gRPC API. This decision comes first (section 6).

Also to check in the spike: that the gateway's JSON field names (camelCase by default) match the names in the generated OpenAPI file (`json_names_for_fields`), and how `google.protobuf.Struct`, `Any`, field masks, enums and `oneof` come out in the TypeScript types.

## 4. Steps

| Step | What | Size | Done when |
|---|---|---|---|
| 0 | Decisions of section 6 | S | each answered in this document |
| 1 | Spike on `models.proto` only: generate OpenAPI, generate types, call the real gateway from a test script for create, update with a version, list with a token, archive | S | the calls succeed against the live stack; list the type problems found |
| 2 | Pipeline: the plugin in `buf.gen.yaml`, one merged OpenAPI file, `generate-check` covers it, the plugin installed in CI | S | `make generate` is a no-op on a clean tree and `generate-check` fails when the file is stale |
| 3 | The package: layout, build (ESM and types with `tsc`; CJS is not shipped), `exports`, the thin layer of section 2.3, unit tests with a fake `fetch` for every helper | M | package builds; tests pass; no import of `next` or `server-only` |
| 4 | Contract test: the package against the real gateway on the live stack (reuse `scripts/ui-e2e.ps1`), at least one call per service | M | passes in the live suite |
| 5 | Migrate the web app one resource at a time (models, prompts, skills, MCP, agents), deleting each hand-written module as its calls move | M | all live specs of that resource pass; no `test.fixme` or `test.skip` added |
| 6 | Publish readiness: README and an example, licence headers and `REUSE.toml` for generated files, `THIRD_PARTY_NOTICES.md` if anything is bundled, release automation, `npm publish --provenance` from CI | M | a dry run of `npm pack` and a clean install from the tarball in a scratch project |

## 5. Risks

- **The API is still moving.** The request shapes of five resources just changed. Publishing makes the contract public; publish only after the shapes settle, and stay on `0.x` until then.
- **Generated types may be poor** for `Struct`, `Any` and `oneof` fields. The spike shows how bad; the thin layer can wrap the worst cases.
- **JSON name mismatch** between the gateway and the OpenAPI file would produce a client that type-checks and fails at runtime. The contract test (step 4) is the guard.
- **Authentication** (section 3) may need server work before outside callers can use the REST routes.
- **CI.** GitHub Actions is blocked by billing today, so no CI job, including publishing, can run until that is fixed.
- **Name and ownership.** The npm scope and package name must be registered by the owner; if the project joins a foundation, the scope may move.

## 6. Decisions needed from the owner

1. **Authentication for outside callers.** Bearer tokens on the REST gateway, API keys, or an SDK on the native gRPC API? (Step 0; the largest piece of work if the gateway needs a new mode.)
2. **Name.** The npm scope and package name (`@robotelos/control-api`?), and who registers them.
3. **Which operations are public.** All RPCs of the description (129 operations on 2026-11-29, personas and mock users included), or a subset (accounts and platform administration may stay internal)?
4. **Location.** `sdk/control-api-ts` at the repository root with a root `pnpm-workspace.yaml` (the web app and the package are then workspace members), or `ui/packages/control-api`. The first is cleaner for publishing; it changes how `ui/` installs.
5. **Versioning.** `0.x` until which condition? Who approves a breaking change of the API once the package is published?
6. **Generated code in git or built in CI.** Committed generated files keep review simple and mirror the Go side; built-in-CI keeps the diff small.

## 7. Acceptance

- The five hand-written API modules of the web app are gone or are one-line calls on the package; `controlApi()` is only the transport adapter.
- A change to a `.proto` request message that the web app does not follow fails `pnpm typecheck`.
- The live suite has no `test.fixme` and no unconditional `test.skip`.
- `npm pack` produces a package that installs and calls the real gateway from outside the repository.
