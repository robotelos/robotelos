# Models slice (on the control plane)

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Models` (`models.proto`), package `runtime/controlplane/models`, table `ai_models`. The body was not re-checked claim by claim.

First management slice of the web UI, built on the control plane's tables and on `core` (step 2 of
[web-slices-on-control-plane.md](web-slices-on-control-plane.md)). The version on `main` (PR 25) kept its own tables
and its own sealed credentials; those were removed in step 0 because they collided with the control chain's `ai_models`. What changed:

| Before (main) | Now |
|---|---|
| Tables `ai_models`, `ai_model_versions` in the engine chain, `ON DELETE CASCADE`, own RLS | The control chain's tables, altered: composite keys, `RESTRICT`, immutable versions, `robotelos_app` policies per command |
| `tenanttx`, own error type, no audit, no outbox | `core.InTx`, `core.Actor`, `core.Err*`, `core.Audit`, `core.AppendOutbox` |
| The credential is sealed into `credential_ciphertext` by the service | The control database holds a reference, `secret_ref`; the value lives in a secret store behind the credential intake |
| `models.manage` checked in Go and in RLS | The same, and the two agree: Go checks first for a clear error, row level security decides |
| An update takes the last write | `expected_version` or `force`; a stale version is `ABORTED` with `ErrorInfo VERSION_CONFLICT` |
| No MCP or CLI parity beyond Models | One registry of authoring services (`controlplane/authoring`); every RPC needs a tool and a command |

## Data model

`ai_models(id, account_id, name 1..64, description, model_type chat/embedding/image, labels jsonb, is_active, current_version_id, version, created_by, updated_by, ...)`
and `ai_model_versions(id, ai_model_id, account_id, version, provider, model, parameters, auth_strategy, auth_config, context_window, max_output_tokens, capabilities[], secret_ref, status, ...)`.

- `model` is A's column (the compiler and the fixtures use it); the API calls it `provider_model_id`. `parameters` stays for what a runtime passes to the provider; `auth_config` holds the non-secret settings of the authentication (a base URL, a deployment name).
- `ai_models.version` is **the number of the current version**, kept by a trigger when a version is inserted. It is the one number a client locks on, so the model's page, the API and the database agree. `current_version_id` is kept by the same trigger.
- The constraints of the web UI are `CHECK`s added `NOT VALID` (a row from before the migration does not stop it, every new row is checked): the provider list, the auth strategies, positive limits, the name length, and **`secret_ref` must look like a reference** (`^secret://...`), so a value cannot be stored where a reference belongs.
- Providers: openai, azure, anthropic, google, aws, huggingface, cohere and ollama (migration `20261203090000_model_provider_ollama.sql`). Auth strategies: api_key, iam, service_account, oauth and none.
- **ollama pairs only with `none`, and `none` only with ollama** (checked in the spec, the API, the UI form and the database; the CLI checks it on `create` only, `update` relies on the server). An ollama model has no credential and no `secret_ref`, and the credential intake has nothing to store for it. The Ollama server address is not part of the model: it comes from the gateway's process configuration. The released-agent path ignores the `secret_ref` of an ollama model and refuses one on any other provider. Verified by unit and integration tests in the repository, not on a live cluster.
- The provider list in the database is the same as in the `.proto`. A new provider is a migration; `platformtest` builds fixtures with `openai`, not the former free-text `fake`.

## Rules

- **A new version only when something changed.** What a version pins is provider, model, auth strategy, auth config, limits and capabilities. A rename, new labels, a type change on its own and a rotation of the credential are not new versions. Sending what is stored writes nothing, not even an audit event.
- **The lock.** A change (update, archive, unarchive, delete) names the version it was built on (`expected_version`, `Model.version`) or sets `force`; the request is refused by protovalidate (`INVALID_ARGUMENT`) when it has neither. The service locks the row **in a statement of its own, then reads it** (a joined `FOR UPDATE` re-checks the join after a wait and reports a model that moved on as missing). Rename and label changes do not move the version, so two simultaneous renames are not detected as a conflict (see To confirm).
- **No personal scope.** A model belongs to the account.
- **Archive and unarchive** toggle `is_active`; nothing is deleted.
- **Delete** removes the model, its versions and its credential. It is refused with `FAILED_PRECONDITION` while an agent version pins a version of the model (`agent_versions` keeps a `RESTRICT` key to the version), and the message says to archive instead. The immutability trigger on versions allows a delete only for the model named in `robotelos.deleting_model` in that transaction, and the `RESTRICT` key still stops it for a pinned version, so a version a release was built from can never go.
- **Permissions in the database.** `models.manage` (owner, maintainer) for insert, update and delete, with the account; reading is open to the account's members (`models.read`, every role) because an agent author reads model versions. `account_isolation`, the catch-all `FOR ALL` policy, is dropped on both tables: permissive policies are OR-ed, so a second policy next to it would restrict nothing. pgTAP proves it per role and per command, with the migration applied twice and on the control chain alone.
- **Audit and outbox**: `model.create/update/archive/unarchive/delete`, `model.created/updated/archived/unarchived/deleted`. Details hold names and versions, never a credential.

## Credentials are references

ADR 0005 and ADR 0016 (decisions 11 to 13): the control database stores a logical `secret_ref` (`secret://models/<model id>`, the same for every version of the model), a release carries the reference only, and **the value never goes through the Control API**.

- `Model.secret_ref` and `Model.has_credential` (the intake holds a value for the reference) are returned; no message of the service has a field that could carry a value (a test walks the descriptors).
- **Rotation** is a second write at the same reference. The model, its versions and every release keep their identity.
- **`secretstore.Store`** (`Put/Get/Has/Delete` by reference, per account) is the seam; `secretstore.File` is the development provider: AES-GCM sealed files, the account and the reference as authenticated data, written through a rename, refusing to start unless `ROBOTELOS_ENVIRONMENT` is `development` or `test`. A production provider (AWS Secrets Manager, OpenBao) is a second implementation behind the same four methods and the conformance tests of ADR 0018, decision 10.
- **The intake** (`controlplane/secretintake`, in the accounts server process): `PUT` and `DELETE /api/v1/accounts/{account_id}/credentials/{secret_ref}` (the reference without `secret://`, for example `models/<id>`). It needs the browser session (and a same-origin write) or the native bearer token, and `models.manage`; it checks that the reference is a model of the account and that the value fits the model's auth strategy (one line for `api_key`, a JSON object for the others); it answers `{secret_ref, has_credential}` and never the value; it records `credential.set` and `credential.delete` without the value. Configure it with `ROBOTELOS_WEB_CREDENTIAL_KEY_FILE`, `ROBOTELOS_WEB_SECRET_STORE_DIR` and `ROBOTELOS_ENVIRONMENT`; the public address of the one-time links is the origin of the OIDC redirect URL, or `ROBOTELOS_WEB_PUBLIC_URL`. Without a store the Models API works, no model has a credential, and `CreateModelCredentialLink` answers `FAILED_PRECONDITION`.
- **The CLI** sets a credential from a variable or a file, never from an argument: `robotelos model set-credential <account> <model> --credential-env VAR | --credential-file PATH` (reads the model for its reference, then speaks HTTP to the intake with the context's token; the context needs a web address, `robotelos context set NAME ... --web https://HOST`, and cleartext is refused off the loopback). `model remove-credential --yes` deletes it.
- **The MCP tool** `set_model_credential` takes **no value**. It calls `CreateModelCredentialLink` and returns the reference and a **one-time link**; a person opens it and types the value. No tool of the Models service has a field that could carry a value, and the server rejects an argument that is not in a tool's schema, so a language model that passes one gets an error and the value never reaches a service.
- **`apply -f`** (2026-12-06, issue #188, MA-DECL-05): `robotelos apply -f model.yaml` creates and updates a model. `model create` and `model update` were removed and answer "unknown command" with a pointer to `apply -f`; `list`, `show`, `archive`, `unarchive`, `credential-link`, `set-credential` and `remove-credential` stay. Delete is `robotelos delete model NAME [--yes] [--ignore-not-found]` (issue #220; `model delete` was removed with no alias and answers "unknown command" with a pointer to it): it finds the model by exact name, archived ones included, sends the stored version as `expected_version`, asks `[y/N]` and reads the answer from standard input (a pipe too; no answer deletes nothing and fails; `--yes` skips the question); a model an agent version uses is refused by the server with the message to archive it, checked by a PostgreSQL integration test of `runtime/app/cli`. Example:

  ```yaml
  apiVersion: robotelos.io/v1
  kind: Model
  metadata:
    name: main
  spec:
    type: chat
    provider: openai
    providerModelId: gpt-4o
    authStrategy: api_key
    contextWindow: 128000
  ```

  `metadata` takes `name` and an optional `generation` (a model has no scope). `spec` keys, camelCase: `type`, `provider`, `providerModelId`, `authStrategy`, `authConfig`, `contextWindow`, `maxOutputTokens`, `labels`, `capabilities`. `type` is required: create would default to `chat`, update keeps the stored type, so an omitted `type` would mean two things. Any other key is refused before a request, so no credential can be put in the file; the credential stays with `model set-credential`, also after an apply. The file is the whole state: `UpdateModel` replaces the whole spec, so an optional field the file omits is cleared. The model is found by its exact name, matched in the CLI over `ListModels` (the list matches by substring), archived models included, because the name is unique per account across archived ones. An apply never renames a model. A file for an archived model updates it and it stays archived; the output says so. `metadata.generation`, when set, must equal the model's version, else nothing is written. The output is one line: `model/NAME created version N`, `model/NAME unchanged version N`, or `model/NAME changed: was version N (updated_at T), now version M`. It never prints a secret and not `auth_config`; `-o json` clears `auth_config` too.

  Notes. `contextWindow` and `maxOutputTokens` must be 1 or more (the old `--context-window 0` flag cleared the limit; now leave the key out to clear it). The model id for `model set-credential` is in `model list` or in `apply -o json`. `authConfig` is non-secret by contract, but the server does not refuse secret-looking keys (read in `spec.go`), so keep secrets out of it. Clearing `contextWindow`, `maxOutputTokens` or `capabilities` moves the model version (read in `spec.go`); released agents stay on the version they pinned. Lock limit: the version does not move for a change to labels, name or type, so `expected_version` and `generation` do not catch a concurrent edit of those. The file wins, and apply can report `changed` (the concurrent edit moved `updated_at`) although its own call stored nothing new. This section comes from issue #188 and from reading code, not from a test run for this document. The API still allows a rename; the CLI cannot rename a model until names become immutable (MA-DECL-22, TARGET of [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md)).

### The one-time link

`POST /api/v1/accounts/{account_id}/models/{model_id}:credential-link` (`robotelos model credential-link`, MCP `set_model_credential`) needs `models.manage` and returns `{secret_ref, url, expires_at}`.

- The address is `<public url>/api/v1/credential-links/<token>`. The token is 32 random bytes; **only its hash is stored** (`credential_links`, RLS), bound to the account, the reference and the member who asked, **valid for ten minutes**, **single use**.
- `GET` shows a minimal server-rendered form (a masked text area, no script, no external resource, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, a CSP that forbids everything but its own form). `POST` stores the value. This page is served by the intake itself: **no UI work is needed for it**.
- The value that is stored spends the link: the spending, the check, the audit event and the write to the store run in one transaction, and a value that does not fit leaves the link as it was. Two submissions at once store exactly one value. The link acts as the member who asked, **with `models.manage` checked again when it is used**, so a link outlives neither its expiry nor the right of that member. Form fields that name another account or reference are ignored: the link decides.
- **What it does not cover.** Whoever holds the link within ten minutes can set that one credential once; it is a capability, not a second authentication (the page needs no sign-in, because its purpose is to be opened where the requester is not signed in). The page does not show the model's name, only the reference. Expired and used links stay in the table (no cleanup job yet). A person who is not a member cannot be given a link to a model they may not manage: asking needs `models.manage`.

## Release

`releases.SchemaVersion` is 2. The model in a release carries `authStrategy`, `authConfig` (a value under a key that names a secret is refused with `ErrSecretInRelease`), `contextWindow`, `maxOutputTokens`, `capabilities` (sorted, so order does not change the digest) and `secretRef`. A secret reference that is not `secret://...` is refused as before. The fleet agent supports schema 2 (`fleet.SupportedSchemaVersion`); a release of schema 1 stays valid. How the engine resolves a `secret://` reference is still open (risk 1 of the port plan).

## Wire

`api/proto/robotelos/controlplane/v1/models.proto`, REST paths unchanged from the web UI: `GET/POST /api/v1/accounts/{account_id}/models`, `GET/PUT/DELETE .../models/{model_id}`, `POST .../models/{model_id}:archive`, `:unarchive`, and the new `:credential-link`. `PUT`, `:archive`, `:unarchive` and `DELETE` take `expected_version` and `force` **in the query** (the body of `PUT` is the spec). `ModelSpec` has no `credential` (field 11 is reserved).

## To confirm

1. **The lock number of a model is the number of its current version** (as the web UI decided), kept in the existing `ai_models.version` column. A rename or a label change does not move it, so two concurrent renames are last-write-wins. The alternative is a record counter bumped by every change, shown next to the version number; it costs one more field in `Model` and in the pages.
2. **`ROBOTELOS_ENVIRONMENT` must say `development` or `test` for the file store**; unset or anything else refuses to start. A stricter default than "refuse when it says production".
3. **A one-time link needs no sign-in** (a capability for ten minutes, single use). The alternative is to require the session of the member who asked, which would make the link useless for a person who has no browser session.
4. **A table `credential_links`** (a token hash, not a signed token) carries the single use; a signed token would need the same state to be single use. Links are not cleaned up yet.
5. **Two migrations** in the control chain (`20261118320000`, `20261118330000`) and `gateway.RequiredSchemaVersion` follows the newest.
6. **Coverage:** `models` and `intake` are added to the exclusion of the control plane resource services in `.testcoverage.yml`, like `agents` and `deploy` (their tests need PostgreSQL and carry the `integration` tag). That is an exclusion added without the owner's yes: please confirm or ask for unit tests of their database code. **Settled (2026-11-19):** the gate now counts the integration tests, so no exclusion is needed or kept for this package.
7. The existing fixtures in `platformtest` and `control-plane.test.sql` now use the provider `openai` instead of `fake`, because the database checks the provider list.

## Lists

`ListModels` pages and orders by the convention of every list of the Control API
([multi-surface-operations.md](multi-surface-operations.md)): `page_size` (0 is 50, more than 100 is 100), an opaque
`page_token`, `order_by` (name, provider, updated_at, created_at; default name) and, in the response, `next_page_token` and
`total_size`. It had no paging before and now has a `query` (the name, the provider or the provider's model id). The page of a
table that loaded every model must page; `include_archived` and `query` are part of the token.

## Verification

`go test -tags=integration ./runtime/controlplane/{models,platformapi,agents,deploy,fleetsync} ./runtime/controlplane/internal/{e2e,reconcile,server} ./runtime/internal/controlplane/intake ./runtime/cmd/robotelos ./runtime/internal/pgtap ./runtime/internal/migrate`, `go test ./...`, `make check`. pgTAP: `db/control/tests/ai-models.test.sql` and `credential-links.test.sql`.

## The pages (done 2026-11-24)

The pages speak this API: create and update send `{"spec": ...}`; update, archive, restore and delete name the version the page loaded
(`expectedVersion`), and a conflict on save offers "Save anyway" (`force`); the list reads every page by token. The credential typed in the
form is written to the credential intake at the model's `secretRef` after the model is saved (an empty field keeps the stored one).
Client: `ui/app/workspace/[account]/models/_lib/server/model-api.ts`, tested in `model-api.test.ts`. The live test
"a rename keeps the version and the credential, a new key replaces it" expects version 2 after a credential rotation (a rotation is
no version, see Rules).

**`get model`** (2026-12-06, issue #219, MA-DECL-04 in part): `robotelos get model [NAME] [-o text|json|yaml|name]` lists or reads models, archived ones included. `-o yaml` writes a file that `apply -f` reads back (`robotelos get model NAME -o yaml | robotelos apply -f -`): `spec` holds the keys apply reads, with names and never ids, and a `status` block (version, updatedAt, archived) that apply ignores; there is no `metadata.generation`. `authConfig` is written in yaml and cleared in `-o json`; `secretRef` is never printed. Taken from unit tests and PostgreSQL integration tests run for this change (`go test ./runtime/app/cli`, `go test -tags=integration ./runtime/app/cli -run 'Get|Apply'`).
