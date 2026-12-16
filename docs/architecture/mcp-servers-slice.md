# MCP servers slice (on the control plane)

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `McpServers` (`mcp_servers.proto`), package `runtime/controlplane/internal/mcpservers`. Out of date in one point: it says release schema 3; `releases.SchemaVersion` is 4 (`runtime/controlplane/releases/compile.go`). Path pinned by code.

Fourth management slice of the web UI, built on the control plane's tables and on `core` (step 5 of
[web-slices-on-control-plane.md](web-slices-on-control-plane.md)), after [Models](models-slice.md), [Prompts](prompts-slice.md) and [Skills](skills-slice.md). It is the
first slice that **calls out**: the control plane asks an MCP server for its tools, checks that it answers and runs a tool once as a test. It also carries the two things
that were left for it: **the tools a skill version may use**, and the **release schema 3**.

## Decided by the owner on 2026-11-19

The model of step 5 was changed after the first build, before anything was pushed:

1. **A server version is the contract and the catalog of its tools.** It holds the transport, the kind of authentication (and its settings that are not secret) and the forwarding of the
   user's token, and it fixes the **tools the server offered** (`mcp_server_version_tools`). It holds **no address and no credential reference.** A new version is stored only when the contract
   or the catalog changes: a rename stores none, and a sync that finds nothing new stores none. A tool of a server version is addressed by *(server version, tool name)*.
2. **The address and the credential belong to a binding, one per server and environment** (`mcp_server_bindings`, `mcp_server_binding_versions`; the environments are `dev`, `stg` and `prod`
   of the account). Every change of the address is a new, immutable **binding version**, and the binding has its own lock number (`expected_version` from 1 on, or `force`). The reference of
   its credential, `secret://mcp-bindings/<binding id>`, is the same in every version, so a rotation of the value makes no version. The earlier web app (migration `20261009120001`) has
   connections and credentials per environment but keeps the address on the server; this model adds the address per environment.
3. **A change of a binding reaches an environment through the rollout of the agents, not at once.** Step 6 makes a deployment pin the binding version of its environment (and an agent version
   pin one server version per server, with the names of the tools it uses from that catalog, instead of tool versions); a new address then needs a new deployment of the agents that use the
   server, with the promotion policy, the canary and the rollback that exist. A bulk command ("roll out again every agent that uses server X in environment E") comes with step 6.
   Until then nothing reads a binding version but the calls of this slice, and the data plane does not read `tools[].server` of a release.
4. **The release carries the contract and the selected tools, never an address and never a credential reference.** One release is the same artifact in every environment; where the server is
   and how it is reached arrive with the deployment. This replaces the earlier idea that a release freezes the address.
5. **Test calls and health checks run through a binding** (the server version and the binding version they were made against are on the record), are stored before they run and finish once;
   an outcome that is not known is `UNKNOWN` and never becomes a success.
6. The `models` get the same per-environment credential binding as a follow-up step (an API key is not the same in dev and in prod).
7. **A server is created with its first binding, which is required** (`CreateMcpServerRequest.initial_binding`, protovalidate `required`). There is no default environment for it: the request names `dev`, `stg` or `prod`,
   or `all`. The MCP tool `create_mcp_server` demands it too (`url` and `environment`). `robotelos mcp-server create` is removed (2026-12-06, issue #190): a server is created with `robotelos apply -f` from a file of kind `McpServer` whose `spec.bindings` has at least one `{environment, url}` (also on every later apply; an archived server shows `(archived)` in the output); the first binding goes with the create call, the others are created after it (specific environments first, `all` last). `mcp-server binding create` stays. Apply never changes how an existing connection is reached: it refuses a changed binding URL, `transport`, `authType`, `authConfig` or `forwardUserToken` before any write and points to `mcp-server update` or `mcp-server binding update`; it also refuses adding `dev`, `stg` or `prod` to a server that has an `all` binding, because that environment would switch at once to a new binding with no credential (use `mcp-server binding create`). Apply applies `title` and `description` on the version read and leaves bindings that are not in the file alone. See [ADR 0032](../adr/0032-connection-rollout-and-versioned-credentials.md). Taken from the issue and plan checks, not from a test run for this document.
8. **A binding can be the default binding of a server** (environment `all`, stored as a binding with no environment: one per server, a partial unique index). It applies to every environment that has no binding
   of its own, and it has **one version history, one lock number, one secret reference and therefore ONE credential for all of them**; a binding of an environment has its own credential. Which binding
   applies to an environment is decided by **one rule, in one place**: the binding of that environment, otherwise the default binding, otherwise none, which answers `FAILED_PRECONDITION` naming the
   environment. The rule is the database function `robotelos_mcp_resolve_binding(server, account, environment)`; the service uses it for calls, health checks and test calls (`resolve`), and a deployment will use it to pin a
   binding version in step 6. `ListMcpBindings` returns the bindings (the default one first) and, per environment, the binding that applies (`resolutions`: id, version, and `specific`, `default` or `none`).
   The credential link says it in words (`scope`), and so does the form of the one-time link ("the DEFAULT binding ...: one credential shared by every environment that has no binding of its own").
   A call is made in `dev`, `stg` or `prod` (`dev` when empty); `all` is not an environment to call in.
9. **Deleting a binding, the default one or one of an environment, is a hard delete** under the same lock rules. Step 6 adds the guard against deployment pins (the `RESTRICT` key of the pinned binding version);
   until then nothing pins one, so nothing refuses the delete, and the environment falls back to the default binding if there is one.

## Data model

`mcp_servers(id, account_id, name, title, description, version, current_version_id, archived_at, last_synced_at, ...)` and
`mcp_server_versions(id, server_id, account_id, version, transport_type, auth_type, auth_config, forward_user_token, ...)`;
`mcp_server_version_tools(server_version_id, tool_id, tool_version_id)`; `mcp_server_bindings(id, server_id, environment_id, version, current_version_id, status, health_percentage, ...)` and
`mcp_server_binding_versions(id, binding_id, version, url, secret_ref, ...)`;
`mcp_tools(id, account_id, server_id, name, server_name, current_version_id, removed_at, ...)` and `mcp_tool_versions(id, mcp_tool_id, account_id, version, definition, title, description, input_schema, output_schema, annotations, needs_approval, needs_auth, definition_hash, ...)`;
`mcp_server_health_checks`, `mcp_tool_call_attempts`, `skill_version_tools`. Every key is composite with the account, like the dependency tables'. The migration is `20261118360000_mcp_servers.sql`
(rewritten in place: it had not been pushed or applied anywhere).

- **The lock number of a server** is the number of its current version and moves with the contract or the catalog. **The lock number of a binding** is the number of its current binding version.
  The database keeps both pointers and numbers with a trigger on the version tables; every version table is immutable and its rows go only with their server (`robotelos.deleting_mcp_server`) or
  their binding (`robotelos.deleting_mcp_binding`), which the service names for the transaction. A tool that a skill version allows or an agent version pins, and a binding version that a
  deployment pins, fail on their `RESTRICT` key whatever the setting says.
- **The catalog.** A tool is an identity of a server (`mcp_tools`) and its definitions are deduplicated rows (`definition_hash`); `mcp_server_version_tools` says which definition each tool had
  in which server version. `mcp_tools.removed_at` marks a tool the current catalog no longer holds; the tool stays, so skills and agent versions that use it stay valid.
- **A credential is a reference.** There is no table of secrets and no column for a value; the shape of the reference is a constraint.
- **Test calls** (`mcp_tool_call_attempts`) are stored `PENDING` before the server is called and finished once; they name the tool version, the server version, the binding version and the
  environment. **Health checks** belong to a binding; the status of the binding is `healthy` when the last ten passed, `unhealthy` when none did, `degraded` between.
- **Permissions in the database.** One policy per command on every table; `mcp.manage` (owner, maintainer, developer) writes, `mcp.read` (every role) reads servers, bindings, tools and catalogs;
  the arguments and results of test calls are for `mcp.manage` only. `account_isolation` is dropped on the two tool tables (permissive policies are OR-ed).

## The service and the lock

`controlplane/mcpservers` on `core.InTx`, audit and outbox. `Create(spec, initial binding)`, `Update`, `Archive`, `Unarchive`, `Delete` (the lock of the server, `core.VersionCheck`), `ListBindings`,
`GetBinding`, `CreateBinding`, `UpdateBinding`, `DeleteBinding` (the lock of the binding), `SyncTools(server, environment)`, `CheckHealth(server, environment)`, `CallTool(tool, environment, ...)`.
The row is locked in a statement of its own before it is read. A **contract change keeps the catalog** (the new version copies the tools of the current catalog); a **sync** stores tool versions
for the definitions that changed, marks the tools that are gone and stores a new server version when the set of (tool, tool version) differs from the current catalog. A sync that discovered
against an older server version stores nothing and asks to sync again. An archived server is not called and gets no new binding.

## Calling out

`runtime/controlplane/mcpclient` (with its egress guard) and `runtime/internal/mcpmock` come over from the old line unchanged (the released mock with authentication and a fixture file is [mcp-mock-server.md](mcp-mock-server.md)). The control plane **never dials directly**: every call goes through the
client. **Egress** is https to public addresses only; the operator opens it with `ROBOTELOS_MCP_EGRESS_ALLOW` and `ROBOTELOS_MCP_EGRESS_ALLOW_HTTP=true`. The value of the credential of the binding
is read from the secret store for one call, never stored or logged, and no transaction is open while the server is being called. A server that authenticates and whose binding has no
credential is not called (`FAILED_PRECONDITION` that names the credential). The errors of the client are written for the caller and keep secrets out.
**Audit:** `mcp_server.create/update/archive/unarchive/delete/sync_tools`, `mcp_binding.create/update/delete`, `mcp_tool.call`; outbox `mcp_server.created/updated/archived/unarchived/deleted/catalog_changed`,
`mcp_binding.created/updated/deleted`. Details hold names, versions, environments, counts and statuses, never arguments, results or a credential.

## Wire

`api/proto/robotelos/controlplane/v1/mcp_servers.proto`, 18 RPCs, the REST paths of the earlier pages plus `GET/POST .../mcp-servers/{server_id}/bindings`,
`GET/PUT/DELETE .../bindings/{environment}` and `POST .../bindings/{environment}:credential-link`, where `{environment}` is `dev`, `stg`, `prod` or `all`. `CreateMcpServer` takes `{spec, initialBinding}` (the
binding is required and names its environment); `UpdateMcpServer` and `UpdateMcpBinding` take the lock in the body, the archive, delete and binding delete in the query. `SyncMcpServerTools`, `CheckMcpServerHealth` and
`CallMcpTool` take an `environment` (`dev` when empty). No message has a field that could carry a value; a test walks them.

## MCP and CLI

Eighteen tools (the twelve of the server and its tools, and `list_mcp_bindings`, `get_mcp_binding`, `create_mcp_binding`, `update_mcp_binding`, `delete_mcp_binding`, `set_mcp_binding_credential`)
and the commands `mcp-server list|show|update|archive|unarchive|sync-tools|check-health` (create is `apply -f`; delete is `robotelos delete mcp-server NAME [--yes] [--ignore-not-found]`, issue #220, and `mcp-server delete` answers "unknown command" with a pointer to it), `mcp-server binding list|show|create|update|delete|set-credential|remove-credential|credential-link` (every one takes `--environment` or `--all-environments`, `dev` when neither is given except where a binding is created)
and `mcp-tool list|show|call`. **No tool and no flag takes a credential value.** `set_mcp_binding_credential` returns the reference and a one-time link for a person to type the value at; the CLI writes it
to the intake from `--credential-env` or `--credential-file`. The one registry of authoring services (`controlplane/authoring`) demands a tool and a command per RPC.

TARGET (2026-11-26, not built): `McpServer` and `McpServerBinding` become `apply` kinds that replace the `create` and `update` commands, and renaming, described in this document, goes (names become immutable); see [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).

## The tools a skill version may use

`skill_version_tools` and `tool_ids` (fields 9, 16 and 12 of `skills.proto`). A version **allows tools, not tool versions**. The set is stated on every save and is part of a version; a tool must
be in the current catalog of a server that is not archived. Later it is resolved against the server version the agent version pins (step 6).

## Release schema 3

`releases.SchemaVersion` and `fleet.SupportedSchemaVersion` are **3**; schema 1 and 2 releases stay readable. What the compiler emits, left out where it states nothing: for the prompt `type`, `args`,
`messages` and `output`; for a skill `modality`, `channels`, `examples`, `features` and the allowed `tools[]` (`toolId`, `name`, `server`); for a tool `server` (`id`, `versionId`, `name`, `transport`,
`authType`, `authConfig`, `forwardUserToken`) **without an address and without a credential reference**. The compiler refuses a string under a key that names a credential. A golden test pins the format
byte for byte, and a rotation or a new address changes no digest.

## The UI (what the pages must change)

`McpServer` has no `url`, `secretRef`, `hasCredential`, `status` or `healthPercentage` any more (they are the binding's) and has `environments`; the pages show and edit the address, the health and
the credential per environment (`McpBinding`). `POST /mcp-servers` takes `{spec, initialBinding}`. `archive`, `unarchive` and `DELETE` need `expectedVersion` in the query, the binding calls the same.
`checkHealth` returns the binding. A tool carries `serverName` and `removedAt`, a skill `toolIds`. The e2e stack needs `ROBOTELOS_MCP_EGRESS_ALLOW` and `ROBOTELOS_MCP_EGRESS_ALLOW_HTTP` for the mock.

## To confirm

1. **Coverage.** The gate counts the integration tests (decided 2026-11-19), so `mcpservers` needs no exclusion.
2. **Decided (2026-11-19): the first binding is required, and there is a default binding for all environments** (see the decisions above).
3. **A binding is deleted, not archived.** A hard delete; step 6 refuses it while a deployment pins one of its versions. An archived server cannot get a new binding.
4. **Switching a server to `authType: none` leaves the credentials of its bindings in the secret store.** They are removed with the binding or the server. An alternative is to remove them at the switch.
5. **Health is per binding.** The server has no status of its own; the pages show the status of the environment.
6. **Test calls are `mcp.manage`.** A reporter and an operator read servers, bindings and tools but not the calls.
7. **A name taken is `ABORTED`** (a `core.ErrConflict`, without `ErrorInfo`), as for the other resources. `oauth2` is not an authentication type of this slice. `needs_auth` stays false.
8. **A call that cannot record its outcome leaves the attempt as it is**; there is no job yet that turns an old `PENDING` into `UNKNOWN` after a crash between the call and the record.
9. **`forward_user_token` is stored and carried into the release; nothing acts on it yet.**

## Lists

`ListMcpServers` and `ListMcpTools` page and order by the convention of every list of the Control API
([multi-surface-operations.md](multi-surface-operations.md)): `page_size` (0 is 50, more than 100 is 100), an opaque
`page_token`, `order_by` and, in the response, `next_page_token` and `total_size`. Servers order by name, updated_at or
created_at (default name) and have a `query` (the name or the description); the tools of a server order by name and have a
`query`. `ListMcpBindings` is not paged: a server has at most four bindings (the three environments and the default).

## Verification

`go test -tags=integration ./runtime/controlplane/{platformapi,agents} ./runtime/controlplane/internal/{mcpservers,skills,secretintake,server} ./runtime/cmd/robotelos ./runtime/internal/mcpapi ./runtime/internal/pgtap`,
`make test-race-control`, `make check`. pgTAP: `db/control/tests/mcp-servers.test.sql` (151, with the resolution function and the uniqueness of the default binding).

## The pages (done 2026-11-24)

Done: create sends `{spec, initialBinding}` (the form's environment select names the binding's environment: production, staging, development
or all environments); the server's address, credential state and health are those of its primary binding (the default binding if there is
one); an edit saves the server at the loaded version, then the binding's address (binding version) and the typed credential (intake at the
binding's `secretRef`); archive, reconnect and delete name `expectedVersion`; sync and health name the binding's environment; lists follow
tokens. The list reads the bindings of the rows of the page (N calls), or of every active server when filtering by health. Tests:
`mcp-api.test.ts`, `mcp-wire.test.ts`. The live tests "a save built on a version the server has moved past offers to force
it" (the other writer syncs the tools, which changes the catalog) and "the stored secret is never shown, and an empty field keeps it" (a title
change keeps the version) follow "a new name, title or description is not a new version".

**`get mcp-server`** (2026-12-06, issue #219, MA-DECL-04 in part): `robotelos get mcp-server [NAME] [-o text|json|yaml|name]` lists or reads MCP servers, archived ones included. `-o yaml` writes a file that `apply -f` reads back (`robotelos get mcp-server NAME -o yaml | robotelos apply -f -`): `spec` holds the keys apply reads, with names and never ids; the bindings come from the binding list as `{environment, url}`, and a `status` block (version, updatedAt, archived) that apply ignores; there is no `metadata.generation`. No `secretRef` or credential is printed in any format. Taken from unit tests and PostgreSQL integration tests run for this change (`go test ./runtime/app/cli`, `go test -tags=integration ./runtime/app/cli -run 'Get|Apply'`).

Known limit of `get mcp-server`: a server whose last binding was deleted has `bindings: []`, so its file is written but apply refuses it (a file needs at least one binding). Known limit of `get skill`: two stored tool ids that resolve to the same {server, tool} are written twice, and apply refuses the file as listing the tool twice. Both were found in review and not fixed in issue #219.
