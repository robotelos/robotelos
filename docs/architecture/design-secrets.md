# Design: secrets for all of Robotelos (cloud and edge)

> Status: TARGET | 2026-12-04, revocation section 2026-12-09 | Decided by the owner in chat on 2026-12-04 (decisions in section 2) and 2026-12-09 (section 4a); Built: slice 1 (`runtime/internal/fleetsecrets`), the revocation of slices 3a and 3b (section 4a); read against the code and ADRs 0005, 0013, 0016, 0032, 0036; no live OpenBao, KMS or provider check.

- **Version:** v3 of 2026-12-09 adds section 4a (revocation as built in slice 3b, with the owner's decisions of that day) and leaves the rest of v2 unchanged. v2 of 2026-12-04, decided by the owner in chat the same day. Slice 1 (the additive envelope store, section 6) is built in `runtime/internal/fleetsecrets` and `db/data/migrations/20261204100000_fleet_secret_versions.sql`, with unit and PostgreSQL integration tests and a pgTAP test; it is wired into nothing. Everything else is design only. v2 answers the first design review (the ciphertext lives in the fleet's data database; the control plane never holds a value).
- **Scope:** Tenant credentials (model provider keys, MCP server credentials), platform bootstrap secrets, federation, and what edge sites need.
- **Authority:** ADR 0013 decisions 1, 4, 5 (two databases, release carries references, pull distribution) and ADR 0016 decisions 11, 13, 14 (values never reconciled; entered only through the fleet's engine-side intake; rotation is local, revocation is an explicit state) stay in force. This design implements them; it amends ADR 0005 (storage), 0007 (stored credentials), 0032 (see section 4) and 0036 decision 9 (see section 9).
- **Evidence:** inventory of code and ADRs 0005, 0013, 0016, 0025, 0029, 0032, 0036 read 2026-12-04; web research of the same day; a design review by a second model. OpenBao, AWS KMS and edge tooling behaviour is from documentation, not from a running system.

## 1. Where we are

| Kind | Today | Gap |
|---|---|---|
| Tenant credentials | Sealed file per reference (`secretstore.File`, AES-GCM), development or test only; written by the intake and read by the control plane (MCP test call, `bindings.go:388`). | No production store, no KMS, no versions, no shred; the control plane holds the sealer, which ADR 0016 decision 13 excludes. |
| Model keys | `secret://models/<id>`; released agents refuse any provider but ollama. The process-wide Azure key runs without a `SecretRef` (`releaseagent/agent.go:131`). | A stored key never reaches an engine. |
| MCP credentials | `secret://mcp-bindings/<id>`; no engine path for auth headers. | See above. |
| Platform bootstrap | Env vars naming files, Helm-generated Kubernetes Secrets, `local-only-*` literals in dev defaults. | No secret manager, no rotation, dev defaults can reach production. |
| Edge | none | no enrollment, no revocation, no federation identity. |

## 2. Decisions (owner, 2026-12-04, following the recommendation)

1. **Values live in the fleet, and only the engine decrypts.** The ciphertext sits in the fleet's own data database. The intake runs in the engine's trust zone. Gateway, harnesses, control plane and fleet agent never hold a value or a key. The control plane keeps references and a `has_credential` status that the fleet reports.
2. **Deletion is immediate** in the default backend (Transit key delete). A cloud KMS with a waiting period is a documented exception (key disabled at once, destroyed after the period).
3. **An edge site is a fleet.** It holds its own ciphertext and its own KEK provider. A software key pair with one-time enrollment identifies it to the control plane; a TPM is a later option behind the same interface.
4. **Workload identity federation is supported** as a second credential kind (section 6a).
5. **Offline time follows least privilege and fail closed.** A site's cache of unwrapped material lasts 1 hour by default, 24 hours at most, set per site by an owner-role change with an audit record. There is no "unlimited" or "ignore expiry when offline" mode. At expiry the engine stops using the secret.
6. **Bring-your-own KMS key is supported by design, built later.** Default stays a platform-managed key per account in the fleet's key backend. A customer key is a further `KeyProvider` kind; revoking it makes versions unreadable once the cache expires. Before it ships: key-policy template, fail-closed alert when the key is unreachable, and a rule that the customer cannot block a delete. One slice after the ones below.

## 3. Model

A **Secret** is an account-owned object per fleet and environment (ADR 0016 decision 13: credentials are entered per environment). Configuration refers to it by `secret://<kind>/<id>`. A value is never part of a resource, release, log, audit record or API response.

```
account KEK  (one per account: the file provider derives it from one master key with HKDF; OpenBao Transit or KMS holds a key per account and fleet)
  └─ wraps DEK (random, one per secret version)
        └─ encrypts value (AES-256-GCM, AAD = label | format | account | environment | secret | version)
data database: fleet_secret_versions(account, environment, secret, version, state, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext, created_at)
```

- **Envelope format.** `format_version` (smallint, default 1, `CHECK = 1`) names the layout of the row and of the AAD. The AAD is a fixed label, the format byte, then each of account, environment, secret and version behind a four byte length, so a change of layout fails a pinned test vector. `Open` refuses any other format, including 0, with `ErrUnsupportedFormat` before it calls the key provider.
- **Per-account KEK, and what it does not give.** `Wrap(ctx, account, dek)` returns the wrapped key with the `kek_id` and `kek_version` of the key it used, and the store records those values per row. `Unwrap(ctx, account, kek_id, kek_version, wrapped)` refuses a key id that is not the account's. The file provider derives each account's KEK from one master key with HKDF-SHA256 (info `fleetsecrets-kek|<account>`), so a data key wrapped for account A does not unwrap for account B. Because every account key comes from the same master key, this cannot shred a single account: destroying one account's KEK needs a key per account in a key service (an OpenBao Transit key or a KMS key per account), which is the production path.
- **Provider errors.** A provider reports an authentication failure (the wrapped key does not open, a key id that is not the account's, a KMS invalid-ciphertext) as `ErrOpen`, and an outage or an unreadable key as `ErrProvider`. `Open` keeps the two apart, so a caller can retry an outage and never treats it as a bad secret. A cancelled context wins over both.
- **Primary key.** The key is (account, environment, secret, version); it would allow one version id under two secrets. The control plane allocates version ids globally unique (section 4), so this is accepted and not constrained again in the table.

```text
```

- **Isolation:** the existing engine policy `engine_read` is `USING (true)` (`db/data/migrations/20261118090000_release_store.sql`), which gives no tenant isolation. This table gets its own policy: the engine role sees rows only for the account set on its transaction, and the engine sets it from the authenticated run. A pgTAP test proves a foreign account reads nothing. The intake role (`robotelos_secret_intake`) may insert and the engine role may read; nobody else has a grant. Slice 1 grants no UPDATE; the rewrap comes with slice 4 and its own grant. Revocation is not a state change of a version row (slice 3a): it is its own insert-only table, see "Revocation" below.
- **Rotation of a value** adds a version inside the fleet and changes no release (ADR 0016 decision 14). **Rotation of a KEK** rewraps DEKs only.
- **Revocation** (slice 3a) is a grow-only set, not a state on the version row: the table `fleet_secret_revocations` (account, environment, secret, version, `revoked_at`; primary key on all four key columns) is insert-only, with no foreign key to the versions, so a revocation can land before its version. Nobody updates or deletes a row; a repeat is `ON CONFLICT DO NOTHING` and succeeds. The role `robotelos_secret_revoker` (NOLOGIN) has INSERT on it and no access to the versions; the engine and the intake roles may SELECT the rows of the account set on their transaction. `Store.Open` returns `ErrRevoked` and `Has` does not count a version that a revocation names, and both check it in the same query as their read, matching account, environment, secret and version, so a revocation in another account or environment never counts. `Put` refuses a version whose revocation is already committed (the intake answers 409, the same body as a version that exists); that check is best effort and the reads are the real guard. The revocation reaches a fleet by pull through fleetsync (slice 3b builds the delivery, the control plane route and the CLI), and the engine resolver (slice 2) checks the set on every resolve. Reporting `SecretUnresolved` or `Revoked` on the observation stream, per release and environment, and the measured propagation limit are also 3b. Slice 3b as built reports per revoked version, not per release; see section 4a.
- **`KeyProvider`** is the one seam. Slice 1 has `Wrap` and `Unwrap` only; `Rewrap`, `Rotate` and `Destroy` come with later slices. Implementations: file (development, built), OpenBao Transit and AWS KMS (not built, not verified).
- **Provider notes (both not built, not verified; no live OpenBao or KMS check has been made).**
  - *OpenBao Transit* through its HTTP API with `net/http`, not the Go client. The OpenBao repository's `LICENSE` file (read on 2026-12-04 at `github.com/openbao/openbao`, branch main) is the Mozilla Public License 2.0, and its `api` directory carries no licence file of its own, so the `github.com/openbao/openbao/api` module falls under that MPL-2.0 text. The same is to be verified for the HashiCorp Vault client, whose licence was not read. `scripts/dependency-licenses.ps1` allows only permissive licences and refuses MPL, so the OpenBao client cannot be added without a recorded decision, and the Vault client would need the same decision once its licence is read. The adapter would send `encrypt`, `decrypt` and `rewrap` requests with the account's key name and map a Transit authentication failure to `ErrOpen`, everything else to `ErrProvider`; it must pass `keyprovidertest.Run` against a running OpenBao before it counts as built.
  - *AWS KMS* through `github.com/aws/aws-sdk-go-v2/service/kms` (Apache-2.0, stated from the SDK's published licence, to be re-checked by `scripts/dependency-licenses.ps1` when the module is added). `InvalidCiphertextException` and an encryption-context mismatch map to `ErrOpen`; throttling, an unreachable endpoint and a disabled key map to `ErrProvider`. It must pass `keyprovidertest.Run` against a real or emulated KMS first.

## 4. Flows

**Write.** Authority is checked where the user's session lives, in the control plane, and the fleet's intake only checks a signed grant. The person or agent asks the control plane for an intake grant (session, account role and permission are checked there, and the audit record of who asked is written there). The control plane signs a **single-use, short-lived grant** that names account, environment, secret reference and the **version id it allocates** (so the same id means the same version in every fleet), and returns an intake link. The fleet's intake verifies the grant with the control plane's public key (JWKS), spends it (the spent grant id is stored in the data database), wraps a fresh DEK, encrypts, stores one row under that version id and answers `has_credential`. The intake imports nothing from the control database (`.golangci.yml:86-88`). The fleet reports the stored version on the observation stream. Nothing is returned or logged except the fact and the version id.

**Use.** A release carries the reference only (ADR 0013 decision 4). At call time the engine reads the current non-revoked version, unwraps the DEK, decrypts, makes the call and drops the plaintext. A cache of unwrapped DEKs lasts at most the site's expiry (decision 5) and is dropped on revoke.

> [Proposed ADR 0046](../adr/0046-effective-revisions-for-agent-delivery.md) would replace the progressive pin selection below with immutable effective revisions delivered through AgentRollout. [The implementation plan](dependency-aware-agent-delivery-plan.md) covers the exact-version resolver, readiness, revocation and migration. Section 4a records the shipped revocation path.

**Progressive credential rollout (ADR 0032, owner 2026-12-04).** A credential version can be rolled out in steps like a release: canary by share of runs, blue/green by switching a pointer, and fallback when the new version does not work.
- **Where the pin lives.** The release stays reference-only and its digest does not change (ADR 0013 decision 4). The rollout generation of an environment carries a **credential pin**: for each reference, a stable version and, during a rollout, a candidate version with its share. A version number is not a secret, so the pin travels in the snapshot by pull like any rollout field; the value stays in the fleet (ADR 0016 decision 13). This amends ADR 0016 decision 14: rotation inside a backend stays local, but a customer-supplied new value is a version that a rollout pins.
- **Version ids are global.** The control plane allocates the version id when it signs an intake grant, so a pin names the same version in every fleet. A fleet that does not hold the pinned id reports `SecretUnresolved` and blocks the rollout step for that fleet.
- **Canary.** The engine picks the candidate for the configured share of **new** runs and stores the choice with the run (or conversation) when it starts. Raising the share never moves a run that already has a choice; a hash alone is not enough because the share changes between generations. Steps and pauses reuse the rollout strategy of ADR 0018.
- **Blue/green.** Both versions stay readable; promotion switches the stable pointer in one generation; the previous version stays until the owner retires it.
- **Fallback.** The engine counts authentication failures of the candidate (HTTP 401 and 403, provider auth errors, MCP unauthorized) against the stable one. Above a threshold set in the rollout it stops using the candidate and reports `CredentialFallback`; the rollout reverts to the stable version, and nothing is retried as a new effect (an ambiguous result stays `UNKNOWN`). A manual revert is the same operation.
- **Retention rule.** A version that any generation still pins cannot be deleted or revoked-and-purged; revoking it is allowed and is the emergency stop (runs fail closed). Retiring the previous version is an explicit later step.
- **Honest limit.** Only authentication outcomes are measured. A credential that authenticates but has the wrong permissions is not detected by the fallback; the rollout needs a health probe per kind for that (MCP: a tool-list call).

**Delete.** Deleting a secret removes its rows after a persisted intent record (so a crash between steps resumes). Deleting an account destroys its KEK in the fleet backend after the same intent. Both are named exceptions to `db/AGENTS.md` lines 19-22.

**Shredding is bounded, not absolute.** Destroying a KEK makes every version unreadable once the backend and its backups no longer hold it. Backups of the key backend therefore get a short, documented retention, and a database backup restores only ciphertext. Until the key backend's backups expire, a restored key could still decrypt an old restored database; this window is stated in the runbook and the test restores a backup to measure it. Deleting one secret is revocation plus row removal, not cryptographic: older database backups stay readable until they expire.

**Availability.** If the key backend is unreachable, a cached DEK serves until the expiry, then the engine fails closed and reports `SecretUnresolved`; it never falls back to a stored plaintext. A benchmark of the delivery path measures the per-call unwrap cost with and without the DEK cache (`make bench-save`), and the cache size and lifetime are bounded.

**Bootstrap secrets** are not tenant secrets. A secret operator (External Secrets Operator or Kubernetes KMS v2) provides them as files re-read per use. Dev literals exist only in a dev values file; the production chart refuses a `local-only` value at start.

## 4a. Revocation (slice 3b, as built)

Built in issue robotelos/robotelos#193 (steps 0a to 0d, A and B; plan: [plan-secrets-3b.md](plan-secrets-3b.md)). Read against the code on 2026-12-09; the end-to-end test and the measurement of step J are in the section below.

**Owner decisions (2026-12-09).**
- **Retention per fleet.** A revocation leaves a fleet's snapshot only when both hold: *this* fleet's state for it is `APPLIED`, and its `requested_at` is older than `RevocationSnapshotRetention` (30 days, `runtime/controlplane/fleetsync/fleetsync.go`). An entry this fleet has not applied stays in its snapshot whatever its age, and no revoke is ever refused because the list is long. This replaces the text "every fleet" of plan decision D10 with "this fleet".
- **Permission.** Revoking needs the manage permission of the reference's kind, the same permission the intake grant needs. There is no new permission. The service resolves the version by its id inside the account's transaction first (an unknown, foreign or malformed id, or one of another secret, is not found and writes nothing), then calls `core.Require` with the kind's permission (`runtime/controlplane/internal/secrets/secrets.go`, `Revoke`). Reading the state needs the kind's read permission when the kind has one, else its manage permission.

**Control plane.**
- *Grant record.* `intakegrants.Issue` writes one `secret_versions` row (account, fleet, environment, reference, version id) in the transaction of the grant, before the grant is signed; a failed record means no grant. A trigger keeps one version id to one secret and one environment.
- *Revocation.* `POST /api/v1/accounts/{account_id}/secrets/{id}/versions/{version_id}:revoke` (`api/proto/robotelos/controlplane/v1/secrets.proto`) and the CLI `revoke secret`. The service inserts into `secret_revocations` with `ON CONFLICT DO NOTHING`; only a new row also writes the outbox event `secret.revoked` and the audit action `secret.revoke`, all three in one transaction as `robotelos_app`. A repeat succeeds and writes nothing more. The response, the outbox row and the audit entry carry the reference, the version id and the environment only.
- *Tables* (`db/control/migrations/20261207100000_secret_revocation_records.sql`). `secret_versions` and `secret_revocations` are insert-only: no role has UPDATE or DELETE on them; rows go only with their account or fleet (`ON DELETE CASCADE`). `secret_revocations` is a grow-only set keyed by account, environment and version id; `requested_by` must be the session's user, and a trigger refuses a revocation of a version the account never recorded. `secret_version_states` holds one state per fleet that holds the version (`REQUESTED`, `APPLIED`, `UNRESOLVED`); it is never deleted, states only move forward and `APPLIED` is terminal (guard trigger, extended by `20261207100200_secret_fleet_state_writes.sql`). The fleet role writes `APPLIED` or `UNRESOLVED` for its own fleet only (INSERT and UPDATE of `state`); no production code writes `REQUESTED` today, so a revoked version that a fleet has not reported has no state row.
- *Bump.* `robotelos_app` has no grant on `fleet_revisions`. The reconciler reads the `secret.revoked` outbox row and advances the revision of every fleet that holds a grant record for the version (`runtime/controlplane/internal/reconcile/reconcile.go`).
- *State shown* (`get secret`, `GetSecret`). Per version and environment, derived from the grant records, the revocations and the fleets' reports: `GRANTED` (no revocation), `REVOKED` (every fleet holding the version reported `APPLIED`), `UNRESOLVED` (a fleet reported `UNRESOLVED` and not every fleet applied), `PENDING` (anything else, including no report yet). No state ever shows a value.

**Delivery.**
- The snapshot carries `secret_revocations` (account, environment, reference, version id; no time), read as the fleet role for the versions this fleet holds, in a stable order. The digest covers them only when the list is not empty, so a fleet without revocations keeps the digest of items and pools.
- An agent asks for them with `GetSnapshotRequest.supports_secret_revocations` (over HTTP the query parameter `supports_secret_revocations=true`). For a request without it the control plane removes the list first and then computes the digest, so an older agent verifies the snapshot unchanged.

**Fleet agent** (`fleet/secrets.go`, `fleet/agent.go`).
- The agent keeps a grow-only set of the revocations it took from an accepted or cached snapshot. An entry is pending until a write is confirmed, then applied for good; an entry that leaves the snapshot (retention) is kept. Revocations are taken and written before the releases of the same snapshot are applied, also on restore from the cache.
- A write goes through the consumer interface `fleet.SecretRevoker`; production wires `secretrevoke.NewRevoker`, one `INSERT ... ON CONFLICT DO NOTHING` into the data database's `fleet_secret_revocations` as a login that is a member of `robotelos_secret_revoker` only (`ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE`). `secretrevoke.StoreKey` is the one mapping from `secret://kind/id` to the store key `kind/id`; `fleetsecrets.Store.Revoke` and the intake delegate to it.
- A failed write, or one whose outcome is unknown, stays pending and is retried on its own backoff (1 s to 30 s) in the agent loop, whether or not the control plane is reachable. One pass over the due writes is bounded by `RevokePassBudget` (at most `HeartbeatEvery`).
- Without a revoker every revocation is reported `UNRESOLVED`, never `APPLIED`.
- Reports: `APPLIED` after a confirmed write, `UNRESOLVED` otherwise, one entry per version id. They travel on the observation stream (kind `secret`, named by the version id) or, without a stream, as the whole set in the unary `ReportSecrets` call. The control plane accepts an entry only for a version granted to that very fleet in that account, environment and reference, and refuses the others entry by entry (`runtime/controlplane/fleetsync/secretreports.go`). `fleet_events` gets fleet-level events `secret.revoked` and `secret.unresolved` without an account.

**Surfaces (issue #332).** MCP `get_secret` and `revoke_secret` and the UI state table with a revoke button are built in #332; no MCP tool exists for `IssueSecretIntakeGrant` (a tool must not hand a grant token to a model), and the parity tests assert exactly that. A person without the manage permission is refused by the server; the UI keeps the button visible because it exposes no permissions, and shows the refusal.

**Not in 3b.** The engine resolver that checks the set on every resolve (slice 2), dropping a DEK cache on revoke, stopping a call that already holds a value, and any delete. A version's row and ciphertext stay after a revocation.

## Revocation propagation (measured)

Measured by the end-to-end test of step J (`runtime/controlplane/internal/e2e`, run with `ROBOTELOS_LOAD=1`): a real control plane, a real fleet agent (`agent.Run`) and the reconciler (`Run`, 2 s) over gRPC with production defaults, a real PostgreSQL. The functional test of the same flow runs in the normal gate and waits on a deadline only.

| Field | Value |
|---|---|
| Host | windows/amd64, 20 CPUs, container engine Docker Desktop (host name PC-Robert), 2026-12-09 |
| Run count | 10 |
| Median, from the response of the revoke call to `REVOKED` in `get secret` (the call itself is not in the time) | 53 ms |
| Maximum | 80 ms |
| Bound asserted by the test | 1 minute (generous on purpose; the number is evidence, not a promise) |

Snapshot size (the serialized snapshot, one secret revocation per entry, no timestamp):

| Revocations N | Bytes |
|---|---|
| 0 | 149 |
| 1 | 287 |
| 10 | 1531 |
| 100 | 13951 |
| 1000 | 138152 |

About 138 bytes per revocation. Reading the numbers: they come from one Windows host with a local database and no network between the parts, so they show the control path, not a WAN. An offline site keeps its cache up to its expiry (design decision 5), which bounds the real worst case, not this number. A Linux run is not done yet; add its row here when it exists.

## 5. Parity (CLI, MCP, UI)

| Capability | CLI | MCP | UI | API |
|---|---|---|---|---|
| Set or rotate a value | `put secret`, value from stdin or `--credential-file`; the existing `--credential-env` (`modelcmds.go:484`) is removed because env vars leak | not offered: a value must not pass through a model; the tool returns a one-time intake link | form or link flow | intake `PUT` (exists) |
| Versions and their state per environment (GRANTED, PENDING, REVOKED, UNRESOLVED); never a value | `get secret` | `get_secret` (read only, scope `mcp:read`) | state table on the Model and MCP server detail pages | `GET …/secrets/{id}` |
| List | `get secrets` | `list_secrets` | list | `GET` |
| Revoke a version | `revoke secret` | `revoke_secret` (destructive, scope `mcp:write`; the Control API checks the manage permission of the kind and writes the audit record) | button with confirmation on the same pages | `POST …:revoke` |
| Delete | `delete secret` | `delete_secret` | button with confirmation | `DELETE` |
| Federation config on a model or binding | `apply` / `set` on the resource | resource tools | resource form | resource API |
| Site: enroll, set cache expiry, revoke | `enroll site`, `set site`, `revoke site` | `enroll_site`, `set_site`, `revoke_site` | sites page | site API |
| Read a value | never | never | never | never |

The MCP row on value entry is a deliberate difference; the single-use link is the parity route.

## 6. Slices (each test first)

1. **Additive envelope store (nothing removed, nothing wired).** A neutral package `runtime/internal/fleetsecrets` (not under `controlplane` or `dataplane`, so both may import it): `KeyProvider` (`Wrap`, `Unwrap` per account, file provider only; `Store.Open` also reads a version and fails closed on a revoked one), `Put`, `Has`, AAD binding. A migration in `db/data/migrations` for `fleet_secret_versions` with its own account policy and a NOLOGIN role for the intake (insert only; spent-grant ids come with slice 1b) and the existing engine role (select only). No HTTP, no grant verification, no change to the control plane, the file store or any existing flow. Tests: round trip; AAD binding (account, environment, secret, version); tampered ciphertext fails; a second Put of one version id is refused; no value in errors or logs; pgTAP: a foreign account reads nothing and `robotelos_app` reads nothing. Destroy, rewrap, OpenBao and delete are not in slice 1.
1b. **Signed intake grants and the fleet intake**, in two pull requests (owner 2026-12-06: values go straight to the fleet's own intake, ADR 0016 decision 13; the sealed relay stays "Not chosen").
   - *1b-1, grant (PR 138, open).* The control plane signs single-use grants and allocates version ids; `intakegrant.Verify` and the key fetcher exist. Each grant allocates a **new** version id, so a failed write is not retried with the same grant: the person asks again and gets a new version.
   - *1b-2, fleet intake.* A role of the data plane in the engine's trust zone verifies the grant with the control plane's keys, writes through `fleetsecrets` under the role `robotelos_secret_intake`, and reports the version on the observation stream. **Single use:** the insert under the granted version id is the spend, so a second submission of one grant fails with `ErrVersionExists`; the first valid submitter wins, so a grant is a bearer token for at most its lifetime (10 minutes) and travels only over TLS. The intake checks the grant's expiry and audience itself. Open before this part: how a person reaches a fleet's intake (ingress, TLS and CORS for the UI origin, NetworkPolicy), and which JWKS URL a data plane uses. Tests: expired, wrong-fleet, wrong-account and wrong-environment grants fail; a second submission of one grant is refused; no value in errors or logs; the intake imports nothing from the control database (architecture test).
     *Status 2026-12-10:* the role is built (PR 183). Exposure, step 1 of issue 181: the chart `robotelos-data` renders it with `intake.enabled` (off by default, **development only** until a production key provider exists, needs `releaseStore.dev`): Deployment, ClusterIP Service, Ingress with TLS on `/v1/intake`, a login `robotelos_fleet_intake` made by the fleet agent's init container, a network rule that admits only the ingress controller, and the JWKS path to the control plane Service on 8090 (`intakeNamespace` of `robotelos-control`), which serves only a fleet in the control plane's cluster. TLS ends at the ingress controller; the hop to the pod is cleartext. Rendering and lint are checked by `scripts/helm-check.sh` (render, lint, schema); the chart ran once on a local kind cluster on 2026-12-11 (issue 181 comments, below), and no reviewer has accepted that run; the login's creation by the init container's command, with the intake password from the environment and not in an argument, was checked once against a local PostgreSQL container (2026-12-11). The chart's ingress defaults are Traefik's (class `traefik`, the Ingress bound to the `websecure` entry point with TLS, the network rule for `app.kubernetes.io/name: traefik` in `traefik`; ingress-nginx is archived upstream), from one run on a local kind cluster on 2026-12-11 (issue 181 comments): pod start, a stored value, replay, refused grants, the network rule and no value or grant in the logs, with Traefik reached by `kubectl port-forward`. No reviewer has accepted that run. Not shown: header logging by the controller with access logs on, a Linux run, the 8090 rule, the login over pgx beyond the intake's own use. Traefik needs `rbac.namespaced=false` for the required `ingressClassName`, so its ClusterRole reads every Secret unless narrowed by hand, and even then it reads every Secret in `robotelos-data` (`deploy/helm/README.md`, "The intake behind Traefik on kind"). CORS, rate limits, egress rules for the intake pod and `scripts/k8s-install.sh` are later steps.
   The control plane's file store stays for fleets that have no intake until slice 2b.
2. **Engine resolver.** The engine resolves a reference at call time; MCP auth headers reach the engine path; the MCP test call becomes an engine operation with a route from the control plane. **Open owner decision before this slice:** released agents call models in the gateway data pool (`gateway/datapool.go:219`), which would hold the key. Options: (a) an egress component in the engine trust zone adds the credential to the model call (recommended; ADR 0016 mentions an egress proxy); (b) treat the gateway data pool as engine trust zone for model keys only, which changes ADR 0005 and the invariant that the gateway never holds credentials. The slice starts with this decision. Tests: architecture test for the chosen boundary; revoked version fails closed; no value in ledger, trace or conversation; benchmark of the unwrap cost.
2b. **Cutover.** `SyncTools`, `CheckHealth`, the test call, `Has` and `Delete` (`mcpservers.go:615,799,860`, `models.go:139,479`) move to the fleet path; the control plane drops the file store and its sealer. Only then is `Get` removed.
3. **Revoke and status.** 3a (built): the insert-only revocation set, the revoker role and `Store.Revoke` in the fleet, `Has`, `Open` and `Put` checks, the intake role check, tests; it does not need the engine resolver. 3b: delivery by pull through fleetsync (a grow-only set), the control plane route, CLI, MCP and UI parity rows, `SecretUnresolved` and `Revoked` on the observation stream, the measured propagation limit. The engine resolver (slice 2) checks the revocation set on every resolve. 3b is built as section 4a describes, except the MCP and UI rows, which are a follow-up issue; the measured limit is in "Revocation propagation (measured)".
3c. **Progressive credential rollout.** Credential pin in the rollout generation (stable and candidate version, share), canary by run hash, blue/green switch, fallback on authentication failures, retention rule, parity rows (`rollout` with a credential step in CLI, MCP and UI). Tests: a run keeps one version; share is honoured; fallback fires at the threshold and reverts the pin; nothing is retried as a new effect; a pinned version cannot be purged; revoke of the candidate fails closed. Needs 2 and 3b and the rollout work of #62.
4. **Delete and shred.** Delete with intent record, account KEK destroy, restore-from-backup shred test, documented backup retention.
5. **Edge enrollment and revocation.** Site key pair, one-time token, per-site expiry setting with audit, revoke ends pulls and sessions. Tests: expiry fails closed; revoke window measured; replay of an old enrollment token refused.
6. **Bootstrap.** Secret operator wiring, startup refusal of `local-only` values outside development, rotation runbook, OIDC client secret from a file.
7. **Federation** (section 6a). Needs 2.

Slice 1 is first. 1b follows; 2 needs 1b and the owner decision; 2b needs 2; 3a needs 1b and not the engine; 3b needs 3a; 4 needs 1b; 5 and 7 need 2; 3c needs 2 and 3b; 6 is independent. A rewrap needs an update grant that slice 1 does not give; the rewrap job and its role arrive with slice 4.

## 6a. Workload identity federation

A model or MCP connection may use **federation** instead of a stored key: no value exists. The resource holds a federation config (issuer, audience, provider-side rule, scopes), and the engine exchanges a short-lived identity token for a short-lived provider access token at call time.

- **Identity token:** a pod's service account token cannot name an account when the engine pool is shared by tenants, so it is not used for a tenant call. The fleet runs an OIDC issuer with a published JWKS, and the engine mints a **short-lived token per run** from the authenticated run: subject account, environment and agent, built from the release and never from a tenant-controlled string. The provider trusts the fleet issuer and its mapping or condition requires the account claim of that customer's provider-side setup (one provider-side identity per tenant), so one tenant cannot exchange for another's access. A pod-level token is allowed only for a pool dedicated to one account.
- **Exchange:** the engine calls the provider's token endpoint, caches the access token until shortly before expiry (about an hour by default for Anthropic) and never persists it.
- **Resource:** `credential: { kind: federation | secret }` on Model and MCP binding, never both. The compile guard in `releases/compile.go` accepts a federation config and still refuses secret-looking values.
- **Support (documentation read 2026-12-04, no live check):**
  - **Anthropic:** OIDC token exchange; Kubernetes and SPIFFE are listed.
  - **OpenAI:** OIDC JWT, SPIFFE JWT-SVID or X.509 client certificate is exchanged for a short-lived access token of a mapped service account (Kubernetes, AWS, Azure, Google Cloud, SPIFFE and others listed). The provider is set up in the organization with an issuer URL, an audience and a claim mapping (CEL); one enabled mapping must match. Verification keys are cached 600 seconds, so rotation publishes old and new keys together. The page names no exchange endpoint, token lifetime or limit and defers to the API reference; the API path is not labelled beta, the Codex path is.
  - **Google Cloud (Vertex AI, Gemini):** RFC 8693 exchange at `sts.googleapis.com` against a workload identity pool and OIDC provider (RS256 or ES256 token, audience set on the provider, attribute mapping and condition in CEL). The supported-services page lists Gemini with no known limitations; it does not confirm that Vertex AI model endpoints accept the federated token for inference, so that needs a live check. The federated token's lifetime is not stated on the pages read.
  - **Common shape:** every provider needs the issuer's JWKS to be reachable or uploaded, an audience, and a claim mapping that names the tenant. The `FederationProvider` interface therefore takes issuer, audience, claim template and scopes, and each provider adapter owns its exchange call. Adapters are added one per provider after a live check; the first is the one the owner names for the first customer.
  - MCP servers need an endpoint of their own, so most stay on stored credentials.
- **Edge:** a site signs in with its own identity, so no secret is delivered; the access-token lifetime bounds its offline time, and the provider must trust the site's issuer.
- **Risks:** the issuer and JWKS become a trust anchor and need rotation; clock skew on edge sites breaks the exchange.

## 7. Edge

Because values live in the fleet (decision 1), nothing secret travels from the control plane to a site. A site receives releases with references only, over the existing pull by its fleet agent. The control plane learns `has_credential` and `SecretUnresolved` from the observation stream.

- A site's identity to the control plane is its key pair, made at enrollment with a one-time token. Revoking it ends its pulls and its sessions. Values and keys already in the site's memory live until the site's expiry (decision 5); the UI and CLI show this window when a site is revoked.
- Values at a site are entered through that site's own intake, or the site uses federation. A site behind NAT that a person cannot reach is the open question 6 of ADR 0016: the sealed relay under its "Not chosen" returns only for that case. A review on 2026-12-06 found what such a design must settle first: a fleet-held intake key with rotation and an enrollment key to pin (slice 5), single use of a grant in the queue, a queue lifetime that matches the grant, and an honest statement that a browser only protects against passive exposure.
- A site may use its own OpenBao; the `KeyProvider` seam allows it.
- There is no sealed delivery and no site-key sealing in this version. If an owner later wants the control plane to hold values for sites, that is a new decision, a change to ADR 0016 decision 13, and needs signed releases with a rollback guard.

## 8. Risks and what is not verified

- OpenBao namespaces with per-tenant sealing need manual unseal today; this design uses a Transit key per account and does not depend on them.
- One KMS key per tenant costs per key; the figure found is a third-party estimate. Check it against the real tenant count before choosing AWS KMS as the default.
- Transit behaviour equals Vault Transit only as far as the documentation says; slice 1 does not use OpenBao: it has only the file provider, so no OpenBao or KMS behaviour is verified. The first Transit adapter needs an integration test against a running OpenBao.
- AAD appears in plaintext in KMS audit logs: no secret material goes into it.
- Environment variables leak through logs and dumps: secrets are files or memory only.
- Windows and Linux are judged the same; the file `KeyProvider` is development-only and refuses a production environment.

## 9. Documentation to change when accepted

New ADR for decisions 1-6 and the envelope model; note in `db/AGENTS.md` for the delete exception; amend ADR 0005 (storage, delivery), 0007 (stored credentials), 0036 decision 9 (a control-plane broker must not hold stored credentials; party refresh tokens need their own key service in the control database), 0032 and 0016 decision 14 (credential pin in the rollout); update `models-slice.md` and `mcp-servers-slice.md` where they say rotation makes no version or hard-delete credentials.

ADR 0016 decision 14 and ADR 0032 decision 1 are amended by the credential pin in section 4 (owner, 2026-12-04: progressive rollout of credentials).

Status on 2026-12-09 (slice 3b): the `db/AGENTS.md` note for the delete exception belongs to slice 4 (delete and shred); slice 3b adds no DELETE and needs no exception, so `db/AGENTS.md` records only the insert-only revocation tables. Amendments that state what slice 3b changed are appended, drafted for owner review, to ADR 0005, ADR 0016 (decision 14) and ADR 0032. ADR 0007 and ADR 0036 decision 9 get no 3b amendment: slice 3b changes neither sign-in credentials nor party connections; their amendments named above wait for the slices that change them.

## 10. Sources

OpenBao namespaces and sealable namespaces; HashiCorp Transit API; AWS KMS key deletion and encryption context; External Secrets Operator security best practices; Sealed Secrets README; Kubernetes KMS provider; Vault Agent caching; Akeyless gateway caching; Doppler fallbacks; Teleport bound keypair; SPIRE server docs; Anthropic workload identity federation; LiteLLM encryption FAQ; Portkey virtual keys. URLs are in the research report of 2026-12-04 (session scratchpad).
