# Personas and Mock Users slice

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: services `Personas` and `MockUsers` (`test_fixtures.proto`), package `runtime/internal/controlplane/testfixtures`, tables `personas`, `mock_users`. The body was not re-checked claim by claim.

This slice adds Go Control API resources and the migrated `tests/personas` and
`tests/mock_users` pages. It follows the existing `core.InTx`, account-scoped
authorization, audit/outbox, cursor paging, and `expected_version` conventions.
The source fields are taken from the earlier version checkout;
these are test fixtures, not Prompts (including `prompt_type=personality`).

## Plan and acceptance criteria

1. **Confirm the source contract and Go resource conventions.** Keep Persona's
   language, tone, knowledge level, emotional state, behavior modifiers and
   voice fields; keep Mock User's name, description, user ID, actor kind,
   linked-auth-user ID and scope. Team and personal
   scope follow the existing authoring resources. Secrets and credentials are
   not part of either resource.
2. **Add durable schema and services.** Add control-chain tables with account
   ownership, scope/owner constraints, uniqueness, version locks, explicit RLS
   policies, and pgTAP coverage. Services validate input, implement list/get/
   create/update/duplicate/delete with optimistic locking, and record audit and
   outbox entries. Resource versions are lock counters; test fixtures do not
   need immutable content history or agent-release pins.
3. **Expose the Control API.** Add versioned protobuf CRUD and duplicate RPCs,
   REST gateway paths, server registration, standard status mapping, and add
   the services to the authoring-surface parity registry. Generated code must
   come from `make generate`.
4. **Build the pages and Playwright coverage.** Copy UI files from the
   source checkout, adapt their server actions to the new APIs, expose both pages
   under Tests navigation, and migrate the existing persona and mock-user
   Playwright flows to the Go API. Preserve the source layout and left nav.

## Verification

- Focused Go unit tests for validation, scope, duplicates and stale versions.
- `make test-integration` for migration reruns, RLS isolation, CRUD and API
  behavior against PostgreSQL.
- `make generate-check` and `make build` for protobuf and Go wiring.
- Focused migrated Playwright suites for Personas and Mock Users against the
  live local stack.
- Read-only reviewer pass over the complete diff, followed by fixes and
  affected checks.

## Status (2026-11-22)

Implemented the Go persistence/service/API slice, registered it in the REST,
gRPC, CLI and MCP surfaces, and copied/adapted both pages and their
Playwright coverage. The source checkout remains the UI source; no page was
regenerated. Tests navigation is nested under Resources → Test data.

Passed: fixture unit tests, fixture PostgreSQL integration tests, the full
control pgTAP suite (including all 21 test-fixtures assertions), Control API
integration tests, MCP/CLI/authoring package tests, and Buf lint. The first
read-only reviews found and led to fixes for private fixture audit visibility,
linked-principal uniqueness leakage, production MCP tool registration,
edit-form API errors, and missing REST pagination coverage. The final review
found no remaining actionable issues. The copied browser suites could not start: local
Next compilation reports that the installed Radix Dialog package imports a
focus-scope export absent from the installed focus-scope package; Playwright
global setup then times out before reaching the migrated cases. `pnpm
typecheck` could not run because the package manager aborted its automatic
node_modules refresh without a TTY. Running the installed TypeScript compiler
directly reports only the pre-existing missing React resolution errors under
`apps/web/src/components/`; it reports none in the migrated pages.

`scripts/check.ps1 -Target check` builds, but its full test step fails in two
unrelated Windows filesystem tests: `fleet.TestFileCacheRoundTripsAndReplacesAtomically`
cannot sync a temporary directory, and `reportstore.TestTheFileStoreLeavesNoTemporaryFilesAndWritesOwnerOnly`
observes a mode mismatch. Repository-wide `go vet ./...` and
`golangci-lint run ./...` pass. The focused Go service, REST pagination, pgTAP
and fixture integration tests passed earlier. A final fixture integration
rerun could not start its test container because Docker reported that rootless
Docker is unsupported on Windows.

## Decisions / limits

- Reuse the earlier version table fields where they match the Go account identity model;
  adapt Supabase `auth.users` references to Robotelos's account/principal schema.
- Keep `linked_auth_user_id` nullable and reference Robotelos principals; reject
  links to principals that are not members of the account. The Go control/data
  schemas do not yet contain the earlier version `parties` table, so this slice does not
  invent an unverified `party_id` relationship or migrate test-party
  provisioning. Customer-kind Mock Users still retain their `user_id` test
  identity.
- The first slice does not add Test Suites, test runs, customer/party
  provisioning, or any credentials. It only stores and manages the two fixture
  resources used by the migrated pages.
