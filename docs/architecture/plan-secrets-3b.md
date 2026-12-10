# Slice 3b plan v3 (draft for plan check; not canonical)

Goal: a person revokes a secret version; every fleet that holds it stops opening it; the person sees the state per environment.
Issue: robotelos/robotelos#193 (3b). Based on PR #214 (3a: fleetsecrets.Store.Revoke, table fleet_secret_revocations, role robotelos_secret_revoker).

## Findings folded in (two checks, 16 findings)

Ref mapping (store keys `kind/id`, the control plane uses `secret://kind/id`), retry of a failed write, HTTP transport without request body and without Observe, table order, fleet_revisions bump by robotelos_app, import rules for fleet/, no account-readable status, requested_at in the digest, no integration step, fleet id on secret_versions, capability signal, old agents, structured observation names, unbounded list, one owner per shared file.

## Decisions

D1 Ref mapping: one function `fleetsecrets.StoreKey(secretRef)` (kind/id) used by intake, resolver and revoker; test intake Put, then revoke, then Open refuses.
D2 Carrier: Snapshot.secret_revocations (account_id, environment, secret_ref, version_id) with NO timestamp in the digest. Digest unchanged when empty (golden test). Capability: field `supports_secret_revocations` on GetSnapshotRequest, query parameter on the gateway (HTTP/SSE/WebSocket), server sends the list only to capable agents. Old client test on each transport.
D3 Control tables (insert-only, forced RLS by account, no UPDATE/DELETE grant): `secret_versions` (account, fleet_id, environment, secret_ref, version_id, recorded_at; written when the intake grant is issued, so intakegrants.Issue gets its production caller or the issuing route does) and `secret_revocations` (account, environment, secret_ref, version_id, requested_by, requested_at; unique on the four keys; idempotent). fleet_granted policy on both (pattern 20261117100001 lines 886-893) for the fleet read role. Both tables are created in step 0.
D4 Revision bump: robotelos_app cannot bump fleet_revisions. Use an outbox row consumed by the reconciler (reconcile.go bump path); no new grant on fleet_revisions.
D5 Fleet side: package `fleet/` may import only `api`; it gets a consumer interface `SecretRevoker`; `operator/app/fleetagent` wires the new public root package `secretrevoke` (single INSERT ... ON CONFLICT DO NOTHING via robotelos_secret_revoker, no KeyProvider; fleetsecrets.Store.Revoke delegates to it so there is one implementation). Which login holds the role: a dedicated login `robotelos_fleet_revoker` in the agent deployment (not the release writer); startup role check like intake_role.go. Forbidden-map entry.
D6 Apply and retry: the agent keeps a pending set; a revocation leaves it only when the write is confirmed; failed or ErrOutcomeUnknown writes are retried with backoff independent of ResyncEvery; after restart the cached revocations are re-applied and re-reported.
D7 Status: new account-readable table `secret_version_states` (account, environment, secret_ref, version_id, fleet_id, state REQUESTED|APPLIED|UNRESOLVED, updated_at) filled from fleet reports; states are PENDING (requested, not yet reported), REVOKED (confirmed by every fleet that holds the version), UNRESOLVED (agent without data DB or write failing). `get secret` shows these; a granted version never written shows as GRANTED, not ACTIVE. Observation: kind "secret" with structured fields (not the slash-containing ref as a name); reports travel over Observe AND the unary ReportStatus fallback (secret statuses added to ReportStatusRequest). Server validates reports against what was delivered to that fleet and account (foreign account, foreign fleet tests).
D8 Without ROBOTELOS_FLEET_DATA_DATABASE_URL: UNRESOLVED, never REVOKED.
D9 Route and CLI: POST .../secrets/{id}/versions/{v}:revoke (404 unknown or foreign version, permission, audit secret.revoke, no value), GET .../secrets/{id} (states). CLI `revoke secret`, `get secret` via the generated client only. Architecture tests: item 14, fleet imports, secretrevoke imports no store/KeyProvider.
D10 Limits: revocations list per fleet is bounded (cap, measured snapshot size recorded); entries older than the version retention are dropped only after every fleet reports APPLIED.
D11 Item 13 of #193 is amended in the issue: revocations table insert-only, revoker INSERT only.
D12 Propagation measured end to end in step J and written into design-secrets.md.

## Steps and owners

Step 0 (one session, first): proto + digest + capability + generated code; migrations for secret_versions, secret_revocations, secret_version_states, outbox, event/observation CHECKs, fleet_granted policies; server-side report validation; golden-digest and old-client tests; architecture tests; StoreKey. Owner of internal/architecture and design-secrets.md edits: step 0 (others add via follow-up commits only in step J).
Step A (control plane, after 0): grant recording, revoke route, audit, outbox bump, snapshot builder, get route, CLI.
Step B (fleet, after 0, parallel to A): secretrevoke package, Store delegating, agent pending set and apply, wiring in fleetagent, role check, deploy values, reports over both transports.
Step J (join, after A and B): end-to-end test through a real control plane and fleet agent; propagation measurement; design doc; Fable acceptance.
Out of scope: MCP and UI revoke (follow-up issue), engine resolver (slice 2).
Rollout order: agents first, then control plane.

## v4 amendments (round 3 findings; these override the text above)

- D1 (replaces): `StoreKey` lives in the new public package `secretrevoke`. `fleetsecrets` and `intake.SecretID` delegate to it. There is exactly one mapping. Test: intake Put, revoke by secret://kind/id, Open refuses.
- Step split (replaces the step list): 
  - 0a wire: proto (Snapshot.secret_revocations without timestamp, GetSnapshotRequest capability, separate `ReportSecrets` RPC with its own kind set, like ReportPools; unary fallback never touches release reports), gateway query parameter, golden digest, old-client tests on gRPC, WebSocket, SSE.
  - 0b control DB: migrations secret_versions (fleet policy `fleet_id = robotelos_fleet_id()`), secret_revocations (fleet_granted), secret_version_states, outbox, observation and event CHECKs; revocation, outbox and audit rows commit in ONE transaction; server-side report validation (foreign account, foreign fleet).
  - 0c fleet base: create `secretrevoke` (StoreKey, single INSERT ON CONFLICT DO NOTHING, no KeyProvider), `Store.Revoke` and `intake.SecretID` delegate to it, and ALL internal/architecture entries (components.yaml, forbidden map, secretrevoke import rules). B owns only the `operator mayImport secretrevoke` line.
  0a, 0b, 0c touch separate files and may run in parallel; A needs 0a and 0b, B needs 0a and 0c.
- D7 (adds): `secret_version_states` never regresses and never deletes on vanish. APPLIED is terminal per (fleet, version). Agent restart (new epoch, empty set) must not change a stored APPLIED.
- D10 (replaces): never truncate an unapplied entry and never refuse a revoke. An entry is dropped from snapshots only after every fleet holding the version is APPLIED and a named constant age (RevocationSnapshotRetention, default 30 days) has passed; the snapshot size is measured in J and recorded.
- D3 (adds): intakegrants.Issue records the version in its own transaction and gets its production caller from the issuing route in A.
- D9 (adds): the revoke route resolves the version by version id (no kind or environment in `{id}`); the response never shows more than state.
- D8 (adds): the revoker login uses a named variable `ROBOTELOS_FLEET_REVOKER_DATABASE_URL`; the release writer's variable is not reused.

## v5 amendments (round 4; override earlier text)

- D2 (fix): for a non-capable request the server strips `secret_revocations` FIRST and computes the digest over the stripped snapshot, so an old agent's Verify (items and pools only) always matches. Old-client tests use a NON-EMPTY revocation set and call Verify on gRPC, WebSocket and SSE.
- Step split (replaces v4 split): 
  - 0a wire: proto, generated code, digest, capability, gateway query parameter, golden digest and old-client tests. Owns api/ and fleet/ wire types only.
  - 0b control DB: migrations, pgTAP, and the report validation as a new file with its own local types (no generated wire types). Owns db/control and the validation file.
  - 0c fleet base: secretrevoke, StoreKey, Store.Revoke and intake.SecretID delegation, all internal/architecture entries.
  - 0d glue (after 0a and 0b): ReportSecrets handler in fleetsync/grpc.go, the kind "secret" stream mapping and applySet changes in observe.go, wiring 0b's validation to 0a's types. Owns fleetsync/grpc.go and observe.go.
  A needs 0a, 0b, 0d. B needs 0a, 0c, 0d (for the report endpoint). J needs A and B.
- One-transaction rule (revocation row, outbox row, audit row) is an acceptance criterion of step A, with a test that a failure of any one rolls back all three.
- D3: the version is recorded inside the existing transaction of intakegrants.Issue (intakegrants.go:109), before the grant is signed; a failed record means no grant.
- D8: the revoker URL has the `_FILE` form like the other agent secrets (operator/app/fleetagent/config.go).
- Event CHECK: secret events carry no account in fleet_events (CHECK at 20261118300000_fleet_events.sql:30); the account-scoped state lives only in secret_version_states, and 0b changes the CHECK additively or secret events carry fleet level data only. 0b states which in its migration header.

## v6 amendment (round 5; overrides v5 ownership text)

- 0a owns: api/ and fleet/ wire types, `fleetlink/` (auto.go, gateway.go: interface assertions, the capability query parameter), and the GetSnapshot / SnapshotToProto part of runtime/internal/controlplane/fleetsync/grpc.go (strip first, then digest), with the old-client tests.
- 0d (after 0a and 0b) owns only: the ReportSecrets handler, observe.go (kind "secret" mapping, validation wiring) and sequenced.go (applySet).

## v7 amendment (round 6; overrides earlier text)

- Reversal of v4/0b: the fleet role now has SELECT, INSERT and UPDATE(state) on secret_version_states (policy from migration 20261207100200; the state condition IN ('APPLIED','UNRESOLVED') only in WITH CHECK). The pgTAP assertion "a fleet has no access to the states" (db/control/tests/secret-revocations.test.sql:73) is updated accordingly. Step 0d owns the ReportSecrets handler, observe.go, sequenced.go, secretreports.go and these migration and test changes.
- Ids are canonicalized FIRST (canonicalID, secretreports.go:77) on the unary and the stream path; an id that is not a UUID is refused and logged, dropped before any query, and never reaches `= ANY($2::uuid[])`. A refusal never aborts the transaction; a malformed id must not stop the sequence from advancing.
- The state upsert is `... DO UPDATE SET state = EXCLUDED.state WHERE secret_version_states.state <> 'APPLIED' AND secret_version_states.state IS DISTINCT FROM EXCLUDED.state RETURNING ...`. A repeated whole-set report emits no event and leaves updated_at unchanged (tested).

## Step J (join) — written 2026-12-09 after A (#269) and B (#267) merged

Owner decisions for J (2026-12-09): Helm gets no intake role (README only; the intake Deployment is #181 scope); measured numbers are written into design-secrets.md with host, run count, median and maximum (a Linux run may be added later); the heartbeat before `writeSecrets` is its own issue with a failing test first, not part of J. Earlier decisions stay: retention is per fleet (an entry leaves a fleet's snapshot only when THIS fleet's state is APPLIED and `requested_at` is older than `RevocationSnapshotRetention`, 30 days); revoke needs the manage permission of the kind. The v4 text "every fleet" in D10 is replaced by "this fleet".

### Tasks (one worktree each; T2 and T3 may run in parallel with T1; they touch different files)

- T1 e2e, measurement and architecture test. Files: new `runtime/controlplane/internal/e2e/secret_revocation_test.go`; `runtime/controlplane/platformtest/stack/{stack,api}.go` (register the Secrets and IntakeGrants services, a non-default issuer so the issuer wiring at accounts.go ~398 is covered); `runtime/internal/controlplane/platformtest/datadb.go` (revoker and intake logins); `internal/architecture/secret_controlplane_test.go`; and a new `runtime/controlplane/internal/server/*_integration_test.go` for J7 (pattern of `models_integration_test.go`: `buildPlatform` with `tokenSigner` and `protocolJWTIssuer`, issue through `services.IntakeGrants`, verify `iss`; the stack builds `platformapi.Services` itself and never runs `buildPlatform`, so the stack cannot cover accounts.go:398). The test uses the real `fleet.GRPCControl` (the fake `fakes.Link` has no ReportSecrets or capability flag), `agent.Run` and the reconciler's Run with production defaults over gRPC, and drives `revoke secret` and `get secret` through the CLI (pattern of `cli_scenario_test.go`).
- T2 docs. Files: `docs/architecture/{plan-secrets-3b,design-secrets}.md`, `docs/adr/*`, `db/AGENTS.md`, `runtime/internal/fleetsecrets/doc.go`. Owns every ADR amendment text (0005, 0007, 0016 d14, 0032, 0036 d9), drafted for the owner to review in the PR. The `db/AGENTS.md` "delete exception" is dropped: 3b adds no DELETE (migration 20261207100000 line 32). T2 writes T1's measured numbers into design-secrets.md after T1 reports them (serial join).
- T3 config. Files: `deploy/gateway/README.md` (line ~159 states the true code default, `intakegrant.go:38`; add that Helm issues `robotelos-control`, `controlplane.yaml:92`), `scripts/k8s-install.sh` (creates writer keys only; add the revoker keys), `scripts/helm-check.sh`, `runtime/controlplane/internal/platformtest/k8s/*`. The kind part needs a kind host; without one, T3 files a follow-up and says so.

### Acceptance criteria for J

- J1 (items 1, 2, 3, 4, 6, 10, 11 of #193) One end-to-end test through a real control plane, a real fleet agent and PostgreSQL: grant, intake Put, revoke through the CLI, the agent applies, `get secret` shows REVOKED for that environment, Open refuses with no value, the other environment and a newer version stay usable, a second revoke succeeds and changes nothing, the row and ciphertext remain (item 9).
- J2 (item 12) The request, response, logs and audit record of the revoke hold no value (test with a known marker value).
- J3 (item 5, 7, 8) Foreign account is 404 and unchanged, no manage permission is refused with nothing written, unknown version id is refused. These are covered by step A tests; J adds one through the CLI path.
- J4 (item 11) Propagation is measured with production defaults over gRPC: record host, run count, median and maximum, and the snapshot size with N revocations; assert only a generous bound. Numbers go to design-secrets.md.
- J5 (item 13, amended) pgTAP (already merged in step 0b): the revoker role can only INSERT into `fleet_secret_revocations`; intake and engine cannot change state. The issue text of item 13 is edited by the owner's session: "insert-only revocations table, revoker INSERT only".
- J6 (item 14) Architecture test: the control plane does not read the fleet's secret table. The e2e package is the one named exception (it imports `fleetsecrets` to assert Open refuses). The test lists imports per package (`ImportPath => Deps`, including test imports), not a flat union, and names the exception in code. The exception names BOTH `fleetsecrets` and `secretrevoke` (line 22 also bans `secretrevoke`; a real agent needs a `fleet.SecretRevoker` and production uses `secretrevoke.NewRevoker`), for the e2e package TEST imports only. The `-deps` test (:52) stays unexcepted, so neither import goes into non-test files of `stack/` or `platformtest/`. `TestNoControlPlaneFileNamesTheFleetSecretTables` (:71) walks e2e test files too, so the "row and ciphertext remain" query is a `DataDB` helper in `runtime/internal/controlplane/platformtest/datadb.go`, with no second exception.
- J7 The issuer wiring test lives in `runtime/controlplane/internal/server` (not the stack): dropping `Grant:` at accounts.go ~398 must fail it.
- J8 Follow-up issues drafted for the owner before filing: MCP and UI revoke parity (must exist before #193 closes), slice 2 engine resolver, heartbeat before `writeSecrets`.

### Verification commands (J done)

`GOWORK=off go build ./...`, `GOWORK=off go vet ./...`, `GOWORK=off golangci-lint run` on changed packages, `make test-integration` (e2e needs Docker; on Windows set `DOCKER_HOST=npipe:////./pipe/docker_engine`), `make check` or CI for the full gate, `scripts/helm-check.sh` for T3. The e2e tests are part of `make check` (`coverage` runs `go test -tags=integration,devtools ./...`, Makefile:404, and the CI shards): the functional J1 test waits on a deadline only and stays in the gate; the J4 measurement runs are skipped unless `ROBOTELOS_LOAD=1` (like the load tests, `perf_test.go:164`), so no timing bound runs in the gate. T1 changes the shared test SDK and `internal/architecture`, so a local `make check` is required before reporting done. Polling uses a deadline, never fixed sleeps.

### Risks

Open PR #310 touches `deploy/gateway/README.md`, `cli_scenario_test.go`, `internal/architecture/components.yaml` and `Makefile`: expect rebase conflicts. `scripts/check.ps1` has no lint, coverage or generate-check; the full gate needs make or CI. Timing in the e2e test is the main flake risk: wait on observed state with a deadline.

### Owner decisions recorded (T2, 2026-12-09)

- **D10 (replaces v4 D10 wording):** "every fleet" is replaced by "this fleet". A revocation leaves a fleet's snapshot only when THIS fleet's state is APPLIED and `requested_at` is older than `RevocationSnapshotRetention` (30 days, `runtime/controlplane/fleetsync/fleetsync.go`, `readSecretRevocations`). An entry this fleet has not applied is never dropped; no revoke is refused for size.
- **Revoke permission:** the manage permission of the reference's kind, required with `core.Require` after the version is looked up in the account's transaction (`runtime/controlplane/internal/secrets/secrets.go`, `Revoke`). No new permission.
- **Revocation flow as built:** described in [design-secrets.md](design-secrets.md), section 4a: insert-only grow-only `secret_revocations`; the revoker role has INSERT only on the fleet's `fleet_secret_revocations`; the snapshot carries `secret_revocations` (the digest covers them only when non-empty; sent only with `supports_secret_revocations`); `ReportSecrets` and the `secret` observation kind; states GRANTED, PENDING, REVOKED, UNRESOLVED; the fleet agent's pending set with backoff.
- **No delete exception:** 3b adds no DELETE (migration `20261207100000`, header line 32); `db/AGENTS.md` records only the insert-only tables.
- **ADR amendments** (drafted for owner review, appended, not accepted): ADR 0005, ADR 0016 decision 14, ADR 0032. ADR 0007 and ADR 0036 decision 9 get none: 3b changes neither sign-in credentials nor party connections.
- **Measurement:** placeholder in design-secrets.md, "Revocation propagation (measured)", filled by the serial join from T1's numbers.

### Follow-up issue drafts (not filed; for the owner)

#### Draft 1. `secrets: MCP and UI can revoke a fleet secret version and show its state`

Labels: `enhancement`, `mcp`, `ui`, `control-plane`. Must exist before #193 closes.

**In plain words**

A person can revoke a leaked secret version and see its state from the command line, but not from an MCP client or the web interface. The parity rule says every capability works the same in CLI, MCP and UI. After this issue, an MCP client can revoke a version and read its state, and the web interface has a revoke button with a confirmation and shows the state per environment. Nobody ever sees a value.

**Detail**

- Exists (slice 3b, #193): `Secrets.RevokeSecretVersion` and `Secrets.GetSecret` (`api/proto/robotelos/controlplane/v1/secrets.proto`), CLI `revoke secret` and `get secret` (`runtime/app/cli/secretcmds.go`).
- Built in #332: MCP tools `get_secret` and `revoke_secret` (metadata only, no tool for the intake grant); the UI state table with a revoke button on the Model and MCP server detail pages, through `sdk/control-api-ts` (no own request).
- Parity rows: `docs/architecture/design-secrets.md`, section 5.
- Out of scope: value entry, delete, list of secrets.

**Acceptance**

1. Given a granted version V of secret S, When an MCP client calls `revoke_secret` for V, Then `get_secret` shows V as PENDING or REVOKED, the same as `robotelos get secret`.
2. Given V, When a person confirms the revoke button in the UI, Then the page shows the same state as the CLI (browser test against the real stack).
3. *(negative)* Given a member without the manage permission of the kind, When they revoke through MCP or UI, Then it is refused and nothing is written.
4. *(negative)* Given any revoke through MCP or UI, When the tool result, page, logs and audit entry are inspected, Then none holds a value.

Related: #193 (open).

#### Draft 2. `secrets: the engine resolves a fleet secret at call time and refuses a revoked version`

Labels: `enhancement`, `data-plane`. Blocked by an open owner decision.

**In plain words**

A fleet stores secret values and marks revoked versions, but no running agent uses a stored value yet, so a revocation stops nothing at call time. After this issue, the engine reads the current non-revoked version when it calls a model or an MCP server, uses it for that call and drops it. A revoked version fails closed.

**Detail**

- Design: `docs/architecture/design-secrets.md`, slice 2. **Open owner decision first:** released agents call models from the gateway data pool (`runtime/dataplane/gateway/datapool.go`), which would then hold the key. Option (a) an egress component in the engine trust zone adds the credential (recommended in the design); option (b) treat the gateway data pool as engine trust zone for model keys only, which changes ADR 0005 and the gateway invariant. Who answers: the owner.
- Exists: `fleetsecrets.Store.Open` refuses a revoked version; revocations reach the fleet's data database (slice 3b).
- Out of scope: credential rollout (slice 3c), cutover of the control plane's file store (slice 2b).

**Acceptance**

1. Given a stored version V, When a released agent calls the model, Then the call authenticates with V and no value appears in ledger, trace or conversation.
2. *(negative)* Given V revoked and applied in the fleet, When the agent calls, Then the call fails closed and reports `SecretUnresolved`.
3. An architecture test enforces the boundary chosen by the owner decision.
4. A benchmark records the unwrap cost per call (`docs/architecture/benchmarks.md`).

Related: #193 (open).

#### Draft 3. `fleet: the agent says it is alive before it writes pending secret revocations`

Labels: `bug`, `data-plane`. Copy labels from a related issue if `bug` is not used for this.

**In plain words**

The fleet agent writes pending secret revocations at the top of every loop pass, before it tells the control plane it is alive. When the fleet's data database is slow, one pass can take the whole write budget, so the control plane hears nothing for longer than needed and may show the fleet as not connected. After this issue, the agent sends its heartbeat before the revocation writes, so a slow database does not make a healthy fleet look gone.

**Detail**

- `fleet/agent.go`, `Run`: `a.writeSecrets(ctx)` runs first in the loop; `a.heartbeat()` runs only on the idle branch later. `RevokePassBudget` is bounded by `HeartbeatEvery` (`fleet/agent.go`, Options), so today one silent stretch is at most one heartbeat interval plus one pass.
- Behaviour change: write a failing test first (a revoker that blocks for the whole budget; assert a heartbeat is sent before the write starts), see it red, then change the order.
- Out of scope: the backoff and budget values.

**Acceptance**

1. Given a revoker that blocks until its budget ends, When the agent loop runs a pass with a due revocation, Then the control plane receives a heartbeat before the write starts (test fails on today's code).
2. *(negative)* Given no pending revocation, When the loop runs, Then the heartbeat count per interval is unchanged.

Related: #193 (open).

### Replacement text for item 13 of #193 (for the owner's session to edit)

> 13. A pgTAP test shows that the revocations are an insert-only table: the revoke writer (`robotelos_secret_revoker`) can only INSERT into `fleet_secret_revocations` (no SELECT, UPDATE or DELETE, and no access to `fleet_secret_versions`), and the intake role and the engine role can read only the revocations of their account and cannot change them. (Insert-only revocations table, revoker INSERT only; covered by `db/tests/data/fleet-secret-revocations.test.sql`.)
