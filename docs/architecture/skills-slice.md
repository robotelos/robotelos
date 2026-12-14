# Skills slice (on the control plane)

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Skills` (`skills.proto`), package `runtime/controlplane/internal/skills`, tables `skills`, `skill_versions`, `skill_version_tools`. The body was not re-checked claim by claim. Path pinned by `skills.proto`.

Third management slice of the web UI, built on the control plane's tables and on `core` (step 4 of
[web-slices-on-control-plane.md](web-slices-on-control-plane.md)), after [Models](models-slice.md) and [Prompts](prompts-slice.md). The first version (on the old
line) kept its own tables, its own `tenanttx` and an `expected_version` that was a plain integer, and its versions could also allow MCP tools; the tables and the
helper were left behind in the port because the control chain's `skills` and `skill_versions` already exist. The behaviour the owner decided on 2026-11-17 carries
over unchanged, and so does the contract of the REST paths the pages were written against. What changed:

| Before (old line) | Now |
|---|---|
| Tables `skills`, `skill_versions` in the engine chain, `ON DELETE CASCADE`, own RLS with a Go-only permission check | The control chain's tables, altered: composite keys, `RESTRICT`, immutable versions, per-command policies in `robotelos_app` |
| `tenanttx`, own error types, no audit, no outbox | `core.InTx`, `core.Actor`, `core.Err*`, `core.Audit`, `core.AppendOutbox` |
| `expected_version` an integer; delete took no version; every change of the spec stored a version | `expected_version` or `force` on update **and delete**; a stale version is `ABORTED` with `ErrorInfo VERSION_CONFLICT`; only a change of what a version holds stores a version |
| One parity table per resource | The one registry of authoring services (`controlplane/authoring`): a tool and a command per RPC, checked by tests |
| `skills.manage` checked in Go and in RLS | The same, and the two agree: Go checks first for a clear error, row level security decides |

## Data model

`skills(id, account_id, name 1..64, description, scope team/personal, owner_user_id, current_version_id, version, created_by, updated_by, ...)` and
`skill_versions(id, skill_id, account_id, version, content, modality text/voice/both, channels text[], examples text[], features jsonb, metadata jsonb, status, ...)`.

- **`content` is the instructions.** The control chain's compiler reads `skill_versions.content` and `metadata`; the column keeps its name and the API calls it `instructions`. `metadata` stays what the compiler reads: the web UI does not write it.
- `skills.version` is **the number of the current version**, kept by a trigger when a version is inserted, together with `current_version_id`. It is the one number a client locks on.
- **What makes a version** is what a version row holds: the instructions, the modality, the channels, the examples and the features. **What the skill row holds is metadata** and is saved without a version, exactly as the name of a model and the metadata of a prompt are: the **name, the description and the scope**. A change of metadata alone saves the row (`updated_at`, `updated_by`), writes an audit event (`skill.update`, `newVersion: false`) and an outbox event, and does not move `skills.version`.
- **Names** are unique among the team skills of an account and among the personal skills of one owner (partial unique indexes; A's `UNIQUE (account_id, name)` is dropped). Format: `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`, 1 to 64 characters, no `--`. The rules are `CHECK`s added `NOT VALID` (a row from before the migration does not stop it, every new row is checked).
- `owner_user_id` is `NOT NULL` exactly for a personal skill (`skills_scope_owner`), and `ON DELETE RESTRICT`.

## Rules

- **A new version only when what a version holds changed.** A save that states what is stored writes nothing, not even an audit or an outbox event, so a retry leaves no trace. A spec that leaves out what has a default (modality, channels, scope) states what the defaults store. Two specs that differ only in the order of the keys of the features are the same; the order of channels and of examples is a change (they are shown in the order they were written).
- **The lock.** An update or a delete names the version it was built on (`expected_version`, `Skill.version`) or sets `force`. The service locks the row **in a statement of its own, then reads it**. A paused update, a paused delete and a forced update are each tested against a writer that stored a version meanwhile; removing the lock makes four of those tests fail. **Because a rename is no version, two concurrent renames built on the same version are last-write-wins**, as for models and prompts.
- **Scope.** `team` or `personal`. A personal skill, and with it every one of its versions, is seen and changed by its owner only; **the database decides** (policies on `skills`, and on `skill_versions` through the visible skill). A personal skill of another member answers `NOT_FOUND` for every operation. An update that names no scope keeps the stored one; it may move a skill between scopes (to personal: the caller becomes the owner).
- **Names** are unique in the account, team and personal alike, as agent names are (issue #227: the index `skills_account_name_idx` replaces the per-scope partial indexes of `20261118350000`). A refused name answers ABORTED with the same text ("a skill with this name already exists") whoever holds it, so the refusal reveals that the name exists (owner decision). Migration `20261211090508` stops and lists any duplicates and renames nothing. A skill and a prompt may share a name.
- **Duplicate** copies the whole current version under the next free name (`name-2`), in the caller's scope. The free name is looked for among every name of the account; a name held by a personal skill the caller cannot see is found by the refused insert and the next name is tried, at most 20 times, then the copy is refused as a conflict.
- **Delete** removes the skill and its versions, if it is still at `expected_version` or `force` is set. It is refused with `FAILED_PRECONDITION` while an agent version pins one of its versions (`agent_version_skills` keeps a `RESTRICT` key); the versions go only with the skill that is named in `robotelos.deleting_skill` in that transaction.
- **Permissions in the database.** `skills.manage` (owner, maintainer, developer) for insert, update and delete; reading is open to the account's members (`skills.read`, every role). `account_isolation` is dropped on both tables (permissive policies are OR-ed). pgTAP proves it per role, per command and per scope, with the migration applied twice and on the control chain alone.
- **Audit and outbox**: `skill.create/update/duplicate/delete`, `skill.created/updated/deleted`. Details hold names, scope, versions and whether the change made a version, never the instructions.

## Wire

`api/proto/robotelos/controlplane/v1/skills.proto`, 7 RPCs, the REST paths of the web UI: `GET/POST /api/v1/accounts/{account_id}/skills`, `GET/PUT/DELETE .../skills/{skill_id}`, `GET .../skills/{skill_id}/versions`, `POST .../skills/{skill_id}:duplicate`.
`POST` takes `{spec}` and answers the skill; `PUT` takes `{spec, expectedVersion, force}`: every request is the request message (`body: "*"`). `DELETE` takes `expected_version` and `force` **in the query**, which the pages must now send.
The field numbers 9 (spec), 16 (skill) and 12 (version) carry `tool_ids`, added in step 5, see below.

## MCP and CLI

Seven tools (`list_skills`, `get_skill`, `list_skill_versions`, `create_skill`, `update_skill`, `duplicate_skill`, `delete_skill`) and four commands (`robotelos skill list|show|versions|duplicate`); `skill create` and `skill update` were removed, see `apply -f` below. Delete is `robotelos delete skill NAME [--scope S] [--yes] [--ignore-not-found]` (issue #220; `skill delete` was removed with no alias and answers "unknown command" with a pointer to it): it finds the skill by exact name, sends the stored version as `expected_version`, asks `[y/N]` and reads the answer from standard input (a pipe too; no answer deletes nothing and fails; `--yes` skips the question). A skill an agent version uses is refused by the server (`FAILED_PRECONDITION`), checked by a PostgreSQL integration test of `runtime/app/cli`. Skills have no credential, and a test walks the input schemas of the tools for anything that looks like one.

**`apply -f`** (2026-12-06, issue #189, MA-DECL-07): `robotelos apply -f skill.yaml` creates and updates a skill. `skill create` and `skill update` were removed and answer "unknown command" with a pointer to `apply -f`; `list`, `show`, `versions` and `duplicate` stay; delete is `robotelos delete skill NAME` (issue #220). Example:

```yaml
apiVersion: robotelos.io/v1
kind: Skill
metadata:
  name: deployment-diagnostics
spec:
  description: Diagnose a failed rollout
  instructions: |
    Read the rollout, then the release it points at, and say what failed.
  modality: text
  channels: [web]
  tools:
    - server: deployments
      tool: get_rollout
```

`metadata` takes `name`, an optional `scope` (`team` or `personal`) and an optional `generation`, which must equal the skill's version, else nothing is written. `spec` keys, camelCase: `description`, `instructions` (required), `modality`, `channels`, `examples`, `features`, `tools`. Any other key is refused before a request, so no tool id (`toolIds`) can be put in a file.

The file is the whole state: `UpdateSkill` replaces the whole spec, so an omitted `tools`, `examples` or `features` is cleared. Two fields have server defaults: omitted `channels` become `["web"]` and an omitted `modality` becomes `text`.

`tools` is a list of `{server: NAME, tool: NAME}`. Apply resolves each entry to the tool id by exact server name and exact tool name, so the file reads the same in every account. An entry the skill already allows is kept even if the tool was removed since or its server was archived, so an unchanged apply keeps working. A new entry whose server does not exist, or whose tool was never synced or is no longer offered by the server, is refused before any write; the message names the entry and points to `mcp-server sync-tools`. Apply of a skill does not sync tools.

Scope: with no `scope` in the file, a name found is that skill; found in none is created as a team skill. Since issue #227 a name is held at most once per account, so a file that names the other scope, or a name held by another member's personal skill, is refused by the server with its conflict text. Apply never moves a skill between scopes, never renames one, and never sends `force`. A personal skill is visible only to its owner, so a personal skill of another user is not found; creating one of its name is refused (issue #227).

The skill is found by its exact name, matched in the CLI over `ListSkills` (the list matches by substring). Output is one line: `skill/NAME created version N`, `skill/NAME unchanged version N`, or `skill/NAME changed: was version N (updated_at T), now version M`. It prints no instructions, examples or features; `-o json` prints the returned skill, content included, as `skill show -o json` does.

Notes. The API still allows a rename; the CLI cannot rename a skill until names become immutable (MA-DECL-22, TARGET of [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md)). This section comes from issue #189 and from reading its text, not from a test run for this document.

## The tools a skill version may use

The old line let a skill version allow MCP tools (`skill_version_tools`, `tool_ids`). That link was **left for step 5**, which brought the MCP server tables it points at, and is built there: see [mcp-servers-slice.md](mcp-servers-slice.md#the-tools-a-skill-version-may-use). A version allows tools (not tool versions), the set is part of what a version holds, and a tool must be offered by a server that is not archived. The tools of an **agent** are a different link (an agent version pins tool versions in `agent_version_tools`).

## To confirm

1. **`skills` is excluded from the unit coverage gate?** Its unit coverage is 7.8% (the service is tested against PostgreSQL, like `agents`, `deploy`, `models` and `prompts`). The exclusion is not in this change: it needs the owner's yes. The patch is a single line in `.testcoverage.yml`. **Settled (2026-11-19):** the gate now counts the integration tests, so no exclusion is needed or kept for this package.
2. **The new fields are in the release since step 5 (schema 3):** modality, channels, examples, features and the allowed tools of a skill, and the prompt output contract of step 3 (see [mcp-servers-slice.md](mcp-servers-slice.md#release-schema-3)).
3. **No archive.** The prototype had no archive state for skills, so the API has none; delete is the only way to remove one, and it is refused while an agent version pins the skill.
4. **`DELETE` needs a version (or `force`), like every change** (the owner's rule 2 applied to the one operation the old API left unlocked).
5. **`skills.read` is a new permission** for all five roles, next to `skills.manage` (owner, maintainer, developer).
6. **A name taken is `ABORTED`** (a `core.ErrConflict`, without `ErrorInfo`), as for models and prompts. `ALREADY_EXISTS` was the code of the old line.
7. **The team and personal pin rule belongs to step 6 (Agents).** A team agent may pin team skills only; a personal agent may pin both. The database has the visibility already; the rule that a team agent does not pin one of the owner's personal skills needs the agents' scope column.

## Lists

`ListSkills` and `ListSkillVersions` page and order by the convention of every list of the Control API
([multi-surface-operations.md](multi-surface-operations.md)): `page_size` (0 is 50, more than 100 is 100), an opaque
`page_token`, `order_by` and, in the response, `next_page_token` and `total_size`. The `page`, `page_count` and `total` of the
first version are gone. `order_by` takes name, updated_at, created_at and scope (default name); the versions take version
(default `version desc`). The filters `query` and `scope` are part of the token.

## Verification

`go test -tags=integration ./runtime/controlplane/platformapi ./runtime/controlplane/internal/{skills,server} ./runtime/cmd/robotelos ./runtime/internal/mcpapi ./runtime/internal/pgtap`, `go test ./...`, `make check`. pgTAP: `db/control/tests/skills.test.sql` (83).

## The pages (done 2026-11-24)

The pages speak this API: create sends `{spec}`, update `{spec, expectedVersion}` (or `force`), delete names `expectedVersion` in the query; the
list pages by token (page number of the address turned into tokens, clamped to the last page); versions are read by token. Tests:
`skill-api.test.ts`. The live tests "saving skill details creates a new skill version" and "skill version compare page loads from
query params" change an example to get version 2 (a rename keeps version 1); they passed on 2026-11-24 in a live run of the affected specs (not the whole suite); one run timed out at 30 s on a slow machine, so the two skill version tests (and the two matching prompt tests) now allow 90 s.

**`get skill`** (2026-12-06, issue #219, MA-DECL-04 in part): `robotelos get skill [NAME] [-o text|json|yaml|name] [--scope team|personal]` lists or reads skills. `-o yaml` writes a file that `apply -f` reads back (`robotelos get skill NAME -o yaml | robotelos apply -f -`): `spec` holds the keys apply reads, with names and never ids; each allowed tool is written as `{server, tool}` by reading the tool id, and a tool that cannot be read fails the command naming its id, and a `status` block (version, updatedAt) that apply ignores; there is no `metadata.generation`. Since issue #227 a name is held at most once per account, so a name resolves without `--scope`. Not run: a skill with tools against the real database. Taken from unit tests and PostgreSQL integration tests run for this change (`go test ./runtime/app/cli`, `go test -tags=integration ./runtime/app/cli -run 'Get|Apply'`).

Known limit of `get skill`: two stored tool ids that resolve to the same {server, tool} are written twice, and apply refuses the file as listing that tool twice (found in review, not fixed in issue #219).
