# @robotelos/control-api

A typed TypeScript client for the Robotelos Control API (the REST gateway), version 0.1.0. Not published yet. The types are generated from the proto definition (`api/proto/robotelos/controlplane/v1`) through `api/openapi/controlplane.v1.json`; the helpers on top are hand-written. ESM only, Node 20 or newer (or any runtime with `fetch`). No import of `next` or `server-only`, nothing is read from the environment.

The API is still moving. Stay on 0.x and expect breaking changes.

## Authentication: the caller supplies it

The REST gateway accepts a **browser session cookie** (`robotelos_session`, or `__Host-robotelos_session` on a secure deployment). A write (anything but GET and HEAD) must also carry an `Origin` header equal to the web application's own origin, otherwise it is refused. See `runtime/internal/web/auth/controlapi.go`. I did not find bearer-token or API-key authentication on the gateway routes that this client calls (bearer tokens work on the native gRPC API and on a few plain HTTP routes such as the credential intake). So an outside caller cannot use this client without a session until the server grows another mode; that decision is open (`docs/architecture/typescript-control-api-sdk.md`, section 6).

The client does not log in and does not store credentials. You pass them through `headers` (fixed) or a wrapped `fetch` (per request):

```ts
const client = createClient({
  baseUrl: "https://robotelos.example",
  headers: { cookie: sessionCookie, origin: "https://robotelos.example" },
});
```

## Example

```ts
import { ControlApiError, createClient, lockBody, paginateItems, unwrap, versionLock } from "@robotelos/control-api";

const client = createClient({ baseUrl, headers });
const path = { accountId: "acme" };

// Create a model.
const model = unwrap(
  await client.POST("/api/v1/accounts/{accountId}/models", {
    params: { path },
    body: { spec: { name: "gpt-main", provider: "openai", providerModelId: "gpt-4.1", modelType: "chat" } },
  }),
);

// Update it, naming the version the change was built on (Model.version).
try {
  unwrap(
    await client.PUT("/api/v1/accounts/{accountId}/models/{modelId}", {
      params: { path: { ...path, modelId: model.id! } },
      body: { spec: { name: "gpt-main", provider: "openai", providerModelId: "gpt-4.1-mini", modelType: "chat" }, ...lockBody(versionLock({ expectedVersion: model.version })) },
    }),
  );
} catch (error) {
  // Someone else changed it first: HTTP 409, gRPC ABORTED, ErrorInfo reason VERSION_CONFLICT.
  if (error instanceof ControlApiError && error.isVersionConflict) {
    // Read again and rebuild the change, or overwrite on purpose with versionLock({ force: true }).
  } else throw error;
}

// List every model, page by page.
const list = async ({ pageToken, pageSize }: { pageToken?: string; pageSize?: number }) =>
  unwrap(await client.GET("/api/v1/accounts/{accountId}/models", { params: { path, query: { pageToken, pageSize } } }));
for await (const m of paginateItems(list, (page) => page.models, { pageSize: 50 })) console.log(m.name);
```

The example is not run against a live gateway in this repository yet (step 4 of the plan).

## What is in the package

- `createClient({ baseUrl, fetch?, headers? })`: an [openapi-fetch](https://openapi-ts.dev/openapi-fetch/) client typed with the generated `paths`. It returns `{ data, error, response }` and does not throw for an HTTP error. A network failure rejects as `fetch` does.
- `unwrap(result)`: the `data`, or a thrown `ControlApiError`.
- `paginate(fetchPage, { pageSize?, pageToken?, signal? })` and `paginateItems(fetchPage, select, options)`: async iterators over `pageToken` / `nextPageToken` (the names in the spec). The `signal` is passed to each request and ends the iteration between pages. A repeated token throws.
- `versionLock({ expectedVersion? , force? })`, `lockBody(lock)`, `lockQuery(lock)`: the optimistic lock. An update (PUT, and PATCH on environments) carries `expectedVersion` or `force` in the **body** (the agent draft update takes `force` only: check the operation in `schema.ts`); `:archive`, `:unarchive` and DELETE carry them in the **query**.
- `ControlApiError`: `status` (HTTP), `grpcCode` and `grpcCodeName`, `message`, `details` (the `google.rpc.Status` details), `errorInfo` and `reason` (from `google.rpc.ErrorInfo`, such as `VERSION_CONFLICT`), `isVersionConflict`. FAILED_PRECONDITION (gRPC code 9) arrives as **HTTP 400**, not 412: test `grpcCode`.
- The generated `paths`, `components` and `operations` types.

### Version lock: "never both" is this client's choice

The server's rule (`version.expected_or_forced`) is "`force`, or an `expectedVersion` of at least 1". The CEL rule also accepts both together. `versionLock` refuses both, neither, and a version below 1, because a caller that passes both has not decided whether the check is on. If you need the server's looser behavior, build the object yourself.

### Types of free-form fields

A `google.protobuf.Struct` field (`authConfig`, `features`, `outputSchema` and 25 others) is typed `{ [key: string]: unknown }`. The OpenAPI file has no marker for it, so `api/openapi/convert.mjs` opens exactly the 28 Struct fields found in the proto files and fails when that number changes.

## Development

```
pnpm install --frozen-lockfile
pnpm generate        # src/generated/schema.ts from ../../api/openapi/controlplane.v1.json
pnpm generate:check  # fails when the committed schema is stale
pnpm typecheck && pnpm test && pnpm build
```

From the repository root: `make sdk-ts-check` runs all of them. After a proto change: `make generate`, `make openapi3`, then `pnpm generate` here.
