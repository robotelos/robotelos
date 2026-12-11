# Prompts slice (on the control plane)

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Prompts` (`prompts.proto`), package `runtime/controlplane/internal/prompts`. The body was not re-checked claim by claim. Path pinned by `prompts.proto`.

Second management slice of the web UI, built on the control plane's tables and on `core` (step 3 of
[web-slices-on-control-plane.md](web-slices-on-control-plane.md)), after [Models](models-slice.md). The first version (PR 26 on the old line)
kept its own tables, its own `tenanttx` and an `expected_version` that was a plain integer; those were left behind in the port because the control chain's
`prompts` and `prompt_versions` already exist. The behaviour the owner decided on 2026-11-17 carries over unchanged, and so does the contract of the
REST paths the pages were written against. What changed:

| Before (old line) | Now |
|---|---|
| Tables `prompts`, `prompt_versions` in the engine chain, `ON DELETE CASCADE`, own RLS with a Go-only permission check | The control chain's tables, altered: composite keys, `RESTRICT`, immutable versions, per-command policies in `robotelos_app` |
| `tenanttx`, own error types, no audit, no outbox | `core.InTx`, `core.Actor`, `core.Err*`, `core.Audit`, `core.AppendOutbox` |
| `expected_version` an integer; delete took no version | `expected_version` or `force` on update **and delete**; a stale version is `ABORTED` with `ErrorInfo VERSION_CONFLICT`; protovalidate refuses a change with neither (`INVALID_ARGUMENT`) |
| One parity table per resource | The one registry of authoring services (`controlplane/authoring`): a tool and a command per RPC, checked by tests |
| `prompts.manage` checked in Go and in RLS | The same, and the two agree: Go checks first for a clear error, row level security decides |

## Data model

`prompts(id, account_id, name 1..64, description, prompt_type chat/completion/personality, features jsonb, scope team/personal, owner_user_id, current_version_id, version, created_by, updated_by, ...)`
and `prompt_versions(id, prompt_id, account_id, version, content, args jsonb, messages jsonb, output_mode text/object/array/enum, output_schema, output_enum_values, output_examples, output_strict, status, ...)`.

- `prompts.version` is **the number of the current version**, kept by a trigger when a version is inserted, together with `current_version_id`. It is the one number a client locks on.
- **What makes a version** is what a version row holds: the template (`content`), its `args`, the `messages` and the output contract (`output_mode`, `output_schema`, `output_enum_values`, `output_examples`, `output_strict`).
  **What the prompt row holds is metadata** and is saved without a version, exactly as the name, the type and the labels of a model are: the **name, the description, the type, the feature flags and the scope**.
  A change of metadata alone saves the row (`updated_at`, `updated_by`), writes an audit event (`prompt.update`, `newVersion: false`) and an outbox event, and does not move `prompts.version`.
- **Names** are unique in the account, team and personal alike, as agent names are (issue #227: the index `prompts_account_name_idx` replaces the per-scope partial indexes of `20261118340000`). A refused name answers ABORTED with the same text ("a prompt with this name already exists") whoever holds it, so the refusal reveals that the name exists, also when it is another member's personal prompt (owner decision). Migration `20261211090508` stops and lists the duplicates (account, name, id, scope, owner) if a database already holds any, and renames nothing. Prompts and skills keep separate spaces of names. Format: `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`, 1 to 64 characters, no `--`.
  The constraints of the web UI are `CHECK`s added `NOT VALID` (a row from before the migration does not stop it, every new row is checked).
- `owner_user_id` is `NOT NULL` exactly for a personal prompt (`prompts_scope_owner`), and `ON DELETE RESTRICT`: a member who owns personal prompts cannot be deleted before they are handed over or deleted.

## Rules

- **A new version only when what a version holds changed.** A save that states what is stored writes nothing, not even an audit or an outbox event, so a retry leaves no trace. Two specs that differ only in the order of the keys of a schema are the same. A rename (or a new description, type, feature flags, scope) together with a new template is one version.
  The versions are what a release and an agent pin; the metadata is what a person reads in a list, so it may change without freezing a new template.
- **The lock.** An update or a delete names the version it was built on (`expected_version`, `Prompt.version`) or sets `force`. The service locks the row **in a statement of its own, then reads it** (a joined `FOR UPDATE` re-checks the join after a wait and reports a prompt that moved on as missing).
  A paused update, a paused delete and a forced update are each tested against a writer that stored a version meanwhile; removing the lock makes four of those tests fail.
  **Because a rename is no version, it does not move the lock number: two concurrent renames built on the same version are last-write-wins** (both succeed, the later name stands), as for models. A rename built on a version the template has left is still refused, because the lock number has moved.
- **Type.** `completion` (default), `chat` or `personality`. A personality keeps its type; an update that names no type keeps the stored one.
- **Output contract.** `output_mode` (`text`, `object`, `array`, `enum`), `output_schema`, `output_enum_values`, `output_strict`, checked on save by `runtime/controlplane/internal/promptcontract` (ported unchanged, with its 21 tests).
  A contract no answer can satisfy is refused with `INVALID_ARGUMENT` and the nodes named in `BadRequest.field_violations` (`spec.output_schema/properties/n`); an advisory one with unbuildable parts is saved, with warnings. An update that names no contract keeps the stored one (this lives in `promptpatch`, used by the MCP tool and the CLI, which read the prompt first).
  A stored advisory contract with a keyword the check reads as malformed does not block a content-only edit.
- **Scope.** `team` or `personal`. A personal prompt, and with it every one of its versions, is seen and changed by its owner only; **the database decides** (policies on `prompts`, and on `prompt_versions` through the visible prompt), so the account owner is no exception and a fixture, a script or a later service cannot bypass it.
  A personal prompt of another member answers `NOT_FOUND` for every operation: its existence is not revealed. An update may move a prompt between scopes (to personal: the caller becomes the owner).
- **Duplicate** copies the whole current version (arguments, messages, features, the contract) under the next free name (`name-2`), in the caller's scope. The free name is looked for among every name of the account; a name held by a personal prompt the caller cannot see is found by the refused insert and the next name is tried, at most 20 times, then the copy is refused as a conflict.
- **Delete** removes the prompt and its versions, if it is still at `expected_version` or `force` is set. It is refused with `FAILED_PRECONDITION` while an agent version pins one of its versions (`agent_versions` keeps a `RESTRICT` key); the versions are immutable and go only with the prompt that is named in `robotelos.deleting_prompt` in that transaction, and the `RESTRICT` key still stops a pinned one, so a version a release was built from can never go.
- **Permissions in the database.** `prompts.manage` (owner, maintainer, developer) for insert, update and delete; reading is open to the account's members (`prompts.read`, every role). `account_isolation`, the catch-all `FOR ALL` policy, is dropped on both tables (permissive policies are OR-ed). pgTAP proves it per role, per command and per scope, with the migration applied twice and on the control chain alone.
- **Audit and outbox**: `prompt.create/update/duplicate/delete`, `prompt.created/updated/deleted`. Details hold names, scope, versions and whether the change made a version, never the content of a prompt.

## Wire

`api/proto/robotelos/controlplane/v1/prompts.proto`, 7 RPCs, the REST paths of the web UI: `GET/POST /api/v1/accounts/{account_id}/prompts`, `GET/PUT/DELETE .../prompts/{prompt_id}`, `GET .../prompts/{prompt_id}/versions`, `POST .../prompts/{prompt_id}:duplicate`.
`POST` takes `{spec}` and `PUT` takes `{spec, expectedVersion, force}`: every request is the request message (`body: "*"`). `DELETE` takes `expected_version` and `force` **in the query**, which the pages must now send.

## MCP and CLI

Seven tools (`list_prompts`, `get_prompt`, `list_prompt_versions`, `create_prompt`, `update_prompt`, `duplicate_prompt`, `delete_prompt`) and, in the CLI, `robotelos prompt list|show|versions|duplicate` plus `robotelos apply -f prompt.yaml` for create and update (`prompt create` and `prompt update` were removed in issue #184) and `robotelos delete prompt NAME` for delete (issue #220; `prompt delete` was removed with no alias and answers "unknown command" with a pointer to it). `delete` finds the prompt by its exact name (names are unique per account since issue #227, so `--scope` only narrows the search), reads it and sends the stored version as `expected_version`; a version that moved is refused and the message names the stored version (a unit test with a fake store proves that the CLI shows this refusal; the refusal itself is the service's lock above, not tested through `delete` on the real database). It asks `[y/N]` and reads the answer from standard input (a pipe too; an empty line or the end of the input deletes nothing and fails; `--yes` skips the question; a script whose input stays open and silent waits until Ctrl-C), and `--ignore-not-found` makes a missing name exit 0. Taken from the unit tests (`go test ./runtime/app/cli`) and the PostgreSQL integration tests (`go test -tags=integration ./runtime/app/cli -run 'Delete|Apply|Get|Archive'`) that passed for issue #220, not from a live cluster. Prompts have no credential, and a test walks the input schemas of the tools for anything that looks like one.

`apply -f` (2026-12-06, issue #184, MA-DECL-02): a file `apiVersion: robotelos.io/v1`, `kind: Prompt`, `metadata: {name, scope (team or personal, optional), generation (optional)}` and a `spec` with camelCase keys (`description`, `type`, `content`, `args`, `messages`, `features`, `outputMode`, `outputSchema`, `outputEnum`, `outputExamples`, `outputStrict`). The prompt is found by its exact name, matched in the CLI over `ListPrompts` (the list matches by substring). Since issue #227 a name is held at most once in the account, so a file never matches two prompts; a file whose name another prompt of the account holds (in the other scope, or another member's personal prompt) is refused by the server with its conflict text. A stored prompt is never moved between scopes. The file wins: everything the file leaves out takes the default of a new prompt. `metadata.generation`, when set, must equal the stored version, else nothing is written. The output is one line: `prompt/NAME created version N`, `prompt/NAME unchanged version N`, or `prompt/NAME changed: was version N (updated_at T), now version M`, followed by `warning:` lines of the contract check. This is verified by reading `runtime/app/cli/promptapply.go`, not by a test run for this document.

**Known gap until MA-DECL-22:** the CLI cannot rename a prompt. `apply` finds the prompt by name and never sends a new name, and `prompt update --name` is gone. The API still allows a rename (`PUT` with a new `name` in the spec); names become immutable in the TARGET of [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md), which removes the rename from the API as well.

## Decided by the owner (2026-11-18)

- **A rename is no version**, as for models; what a version holds makes a version (see Rules), the metadata of the prompt row does not, and the lock number does not move with it. Concurrent renames are last-write-wins.
- **`prompts` is excluded from the unit coverage gate** like `agents`, `deploy`, `models` and `secretintake`. **Settled (2026-11-19):** the gate now counts the integration tests, so no exclusion is needed or kept for this package.

## To confirm

1. **No archive.** The prototype had no archive state for prompts, so the API has none; delete is the only way to remove one, and it is refused while an agent version pins the prompt. If the owner wants prompts archivable like models, it is `is_active` plus two RPCs.
2. **`DELETE` needs a version (or `force`), like every change.** This is the owner's rule 2 applied to the one operation the old API left unlocked; the delete confirmation of the pages (and `--yes` of the CLI) stays.
3. **`prompts.read` is a new permission** for all five roles, next to `prompts.manage` (owner, maintainer, developer). Models did the same.
4. **`owner_user_id` is `ON DELETE RESTRICT`**: a user who owns personal prompts cannot be deleted until they are handed over or deleted. The alternative (`CASCADE`) would try to delete the versions, which the `RESTRICT` keys and the immutability guard refuse anyway.
5. **A name taken is `ABORTED`** (a `core.ErrConflict`, without `ErrorInfo`), as for models. `ALREADY_EXISTS` was the code of the old line.
6. **The team and personal pin rule belongs to step 6 (Agents).** A team agent may pin team prompts only; a personal agent may pin both. The database has the visibility already (a personal prompt is invisible to everyone else); the rule that a team agent does not pin one of the owner's personal prompts needs the agents' scope column and is not implemented here.

## Lists

`ListPrompts` and `ListPromptVersions` page and order by the convention of every list of the Control API
([multi-surface-operations.md](multi-surface-operations.md)): `page_size` (0 is 50, more than 100 is 100), an opaque
`page_token`, `order_by` and, in the response, `next_page_token` and `total_size`. The `page`, `page_count` and `total` of the
first version are gone. `order_by` takes name, updated_at, created_at, prompt_type and scope (default name); the versions
take version (default `version desc`). The filters `query`, `scope` and `prompt_type` are part of the token.

## Verification

`go test -tags=integration ./runtime/controlplane/{platformapi,agents} ./runtime/controlplane/internal/{prompts,server} ./runtime/cmd/robotelos ./runtime/internal/pgtap`, `go test ./...`, `make check`. pgTAP: `db/control/tests/prompts.test.sql` (87).

## The pages (done 2026-11-24)

The pages speak this API: create sends `{spec}`, update `{spec, expectedVersion}` (or `force`), delete names `expectedVersion` in the query.
The page number of the address is turned into the tokens to follow (`readPageByNumber` in `ui/lib/api-lock.ts`; a page past the end is the last
page); versions are read by token. Tests: `prompt-api.test.ts`. The live tests "saving prompt details creates a new prompt
version" and "prompt version compare page loads from query params" change the template to get version 2 (a rename keeps version 1);
they passed on 2026-11-24 in a live run of the affected specs (not the whole suite).

**`get prompt`** (2026-12-06, issue #219, MA-DECL-04 in part): `robotelos get prompt [NAME] [-o text|json|yaml|name] [--scope team|personal]` lists or reads prompts. `-o yaml` writes a file that `apply -f` reads back (`robotelos get prompt NAME -o yaml | robotelos apply -f -`): `spec` holds the keys apply reads, with names and never ids, and a `status` block (version, updatedAt) that apply ignores; there is no `metadata.generation`. Since issue #227 a name is held at most once per account, so a name resolves without `--scope`. Taken from unit tests and PostgreSQL integration tests run for this change (`go test ./runtime/app/cli`, `go test -tags=integration ./runtime/app/cli -run 'Get|Apply'`).
